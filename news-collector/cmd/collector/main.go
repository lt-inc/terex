package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"terex/news-collector/internal/repository/discovery"
	"terex/news-collector/internal/repository/extract"
	"terex/news-collector/internal/repository/feed"
	"terex/news-collector/internal/repository/images"
	"terex/news-collector/internal/repository/llm"
	"terex/news-collector/internal/repository/postgres"
	"terex/news-collector/internal/repository/safehttp"
	"terex/news-collector/internal/repository/telegram"
	"terex/news-collector/internal/repository/userbot"
	"terex/news-collector/internal/service"
	transport "terex/news-collector/internal/transport/http"
	"terex/proto/telemetry"

	"github.com/prometheus/client_golang/prometheus"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func fatal(log *slog.Logger, msg string, args ...any) {
	log.Error(msg, args...)
	os.Exit(1)
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	shutdown, err := telemetry.Setup(ctx, "terex-news-collector")
	if err != nil {
		slog.Error("telemetry initialization failed")
		os.Exit(1)
	}
	defer func() {
		flush, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = shutdown(flush)
	}()
	log := slog.Default().With("service", "news-collector")

	dsn, token := os.Getenv("DATABASE_URL"), os.Getenv("NEWS_SERVICE_TOKEN")
	if dsn == "" || token == "" {
		fatal(log, "DATABASE_URL and NEWS_SERVICE_TOKEN are required")
	}
	sealer, err := service.NewSealer(os.Getenv("NEWS_SECRET_KEY"))
	if err != nil {
		fatal(log, err.Error())
	}
	cfg := service.DefaultConfig()
	if raw := os.Getenv("NEWS_TICK_INTERVAL"); raw != "" {
		if cfg.TickInterval, err = time.ParseDuration(raw); err != nil || cfg.TickInterval < 10*time.Second {
			fatal(log, "NEWS_TICK_INTERVAL must be a duration of at least 10s")
		}
	}
	for name, dst := range map[string]*float64{"NEWS_CLUSTER_THRESHOLD": &cfg.ClusterThreshold, "NEWS_COVERED_THRESHOLD": &cfg.CoveredThreshold} {
		if raw := os.Getenv(name); raw != "" {
			v, err := strconv.ParseFloat(raw, 64)
			if err != nil || v <= 0 || v >= 1 {
				fatal(log, name+" must be a number between 0 and 1")
			}
			*dst = v
		}
	}

	initCtx, end := context.WithTimeout(ctx, 60*time.Second)
	store, err := postgres.New(initCtx, dsn)
	if err != nil {
		fatal(log, "database unavailable")
	}
	defer store.Close()
	if err = store.Migrate(initCtx); err != nil {
		fatal(log, "migration failed", "err", err)
	}
	end()

	// `news-collector seed-ads < templates.json` imports advert templates and exits.
	if len(os.Args) > 1 && os.Args[1] == "seed-ads" {
		var seeds []service.AdSeed
		if err = json.NewDecoder(io.LimitReader(os.Stdin, 64<<20)).Decode(&seeds); err != nil {
			fatal(log, "seed-ads: stdin must be a JSON array of templates", "err", err)
		}
		created, skipped, err := service.New(cfg, store, nil, nil, nil, nil, sealer, log).SeedAdTemplates(ctx, seeds)
		if err != nil {
			fatal(log, "seed-ads failed", "created", created, "skipped", skipped, "err", err)
		}
		log.Info("ad templates imported", "created", created, "skipped", skipped)
		return
	}

	// Feed and article URLs are operator-supplied: the safe client refuses non-public addresses.
	web := safehttp.New(30*time.Second, false)
	chat := llm.New(os.Getenv("OPENROUTER_API_KEY"), env("OPENROUTER_MODEL", "openrouter/free"), env("NEWS_EMBEDDING_MODEL", "openai/text-embedding-3-small")).WithLogger(log)
	// Both keys are loaded so the panel can switch providers at runtime; LLM_PROVIDER is the default.
	chat.AnthropicKey, chat.AnthropicModel = os.Getenv("ANTHROPIC_API_KEY"), env("ANTHROPIC_MODEL", llm.DefaultAnthropicModel)
	switch provider := strings.ToLower(strings.TrimSpace(env("LLM_PROVIDER", llm.ProviderOpenRouter))); provider {
	case llm.ProviderOpenRouter:
	case llm.ProviderAnthropic:
		chat.Provider = llm.ProviderAnthropic
	default:
		fatal(log, "invalid LLM_PROVIDER: want openrouter or anthropic", "llm_provider", provider)
	}
	svc := service.New(cfg, store,
		&feed.Client{HTTP: web},
		&extract.Client{HTTP: web},
		chat,
		telegram.New(os.Getenv("TELEGRAM_API_BASE")),
		sealer, log).
		WithDefaultBot(os.Getenv("TELEGRAM_BOT_TOKEN")).
		WithImages([]images.Searcher{
			images.NewPixabay(os.Getenv("PIXABAY_API_KEY"), os.Getenv("PIXABAY_API_BASE")),
			images.NewPexels(os.Getenv("PEXELS_API_KEY"), os.Getenv("PEXELS_API_BASE")),
		}, &images.Checker{HTTP: web})
	svc.WithSite(service.SiteConfig{BaseURL: os.Getenv("SITE_BASE_URL"), IndexNowKey: os.Getenv("INDEXNOW_KEY"), HTTP: web})
	prometheus.MustRegister(svc.MetricsCollector())
	go svc.Run(ctx)
	go svc.RunAdTracker(ctx)
	go svc.RunChannelStats(ctx)
	sources, err := discovery.ParseCatalogSources(os.Getenv("NEWS_CHAT_CATALOG_SOURCES"))
	if err != nil {
		log.Warn("chat catalog configuration rejected", "err", err)
	}
	sourceURLs, placementAuthorities := []string{}, []string{}
	for _, source := range sources {
		sourceURLs = append(sourceURLs, source.URL)
		if source.PlacementAuthority {
			placementAuthorities = append(placementAuthorities, source.URL)
		}
	}
	searchProvider := strings.ToLower(strings.TrimSpace(os.Getenv("NEWS_CHAT_SEARCH_PROVIDER")))
	githubDiscovery, _ := strconv.ParseBool(os.Getenv("NEWS_CHAT_CATALOG_GITHUB_DISCOVERY"))
	githubDiscovery = githubDiscovery && searchProvider == "catalog"
	catalogCtx, catalogDone := context.WithTimeout(ctx, 10*time.Second)
	err = store.KeepCatalogSources(catalogCtx, sourceURLs, placementAuthorities, githubDiscovery)
	catalogDone()
	if err != nil {
		fatal(log, "could not reconcile chat catalog sources", "err", err)
	}
	switch searchProvider {
	case "chatcrawler":
		svc.WithChatSearch(discovery.NewChatCrawler())
		go svc.RunChatSearch(ctx)
	case "catalog":
		if len(sources) > 0 || githubDiscovery {
			svc.WithCatalogSearch()
			go svc.RunChatSearch(ctx)
		}
		if githubDiscovery {
			go svc.RunGitHubChatCatalog(ctx, web)
		}
	case "", "off":
	default:
		log.Warn("chat search disabled: unknown provider")
	}
	go svc.RunChatCatalog(ctx, web, sources)

	// The userbot (a Telegram user account) posts adverts into chats. Without API id/hash and the secret key
	// (the session is stored encrypted) it stays off and the panel says so.
	apiID, _ := strconv.Atoi(os.Getenv("USERBOT_API_ID"))
	if apiID != 0 && os.Getenv("USERBOT_API_HASH") != "" {
		campaignDelivery, _ := strconv.ParseBool(os.Getenv("NEWS_CHAT_CAMPAIGN_SEND_ENABLED"))
		svc.WithCampaignDelivery(campaignDelivery && len(placementAuthorities) > 0)
		if sealer == nil {
			fatal(log, "USERBOT_API_ID needs NEWS_SECRET_KEY: the account session is stored encrypted")
		}
		slots, err := strconv.Atoi(env("USERBOT_SLOTS", "3"))
		if err != nil || slots < 1 {
			fatal(log, "USERBOT_SLOTS must be a positive initial slot count")
		}
		cfg := userbot.Config{APIID: apiID, APIHash: os.Getenv("USERBOT_API_HASH"), Proxy: os.Getenv("USERBOT_PROXY")}
		if err := svc.StartUserbotPool(ctx, cfg, slots); err != nil {
			fatal(log, "initialize userbot slots", "err", err)
		}
		go svc.RunBroadcast(ctx)
	}

	started := time.Now()
	server := &http.Server{
		Addr:              env("HTTP_ADDR", ":8080"),
		Handler:           transport.Handler(&transport.API{Svc: svc, Token: token, SiteToken: os.Getenv("NEWS_SITE_TOKEN"), MembershipToken: os.Getenv("NEWS_MEMBERSHIP_TOKEN"), Log: log, Started: started}),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 6 * time.Minute, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10,
	}
	go func() {
		<-ctx.Done()
		stop, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		_ = server.Shutdown(stop)
	}()
	log.Info("news collector started", "http", server.Addr, "llm_provider", chat.Provider, "llm_ready", chat.Ready(), "stock_photos", os.Getenv("PIXABAY_API_KEY") != "" || os.Getenv("PEXELS_API_KEY") != "", "secret_key_ready", sealer != nil, "shared_bot_ready", os.Getenv("TELEGRAM_BOT_TOKEN") != "", "tick", cfg.TickInterval.String())
	if err = server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fatal(log, "http server failed")
	}
}
