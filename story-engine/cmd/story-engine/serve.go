package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"terex/proto/llmctl"
	"terex/proto/workflow"
	"terex/story-engine/internal/commons"
	"terex/story-engine/internal/engine"
	"terex/story-engine/internal/llm"
	"terex/story-engine/internal/llmcontrol"
	"terex/story-engine/internal/pipeline"
	"terex/story-engine/internal/produce"
	"terex/story-engine/internal/server"
	"terex/story-engine/internal/store"
	"terex/story-engine/internal/terex"
	"terex/story-engine/internal/wiki"
)

func serveCmd() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx); err != nil {
		fatal(err)
	}
}

func mustEnv(k string) string {
	v := os.Getenv(k)
	if v == "" {
		fatal(errors.New(k + " is required"))
	}
	return v
}

func serve(ctx context.Context) error {
	flows, err := loadFlows(envOr("STORY_FLOWS_FILE", "/etc/story/flows.json"))
	if err != nil {
		return err
	}

	s3, err := store.NewS3(mustEnv("S3_ENDPOINT"), mustEnv("S3_ACCESS_KEY"), mustEnv("S3_SECRET_KEY"), envOr("STORY_BUCKET", "story"), os.Getenv("S3_USE_SSL") == "true")
	if err != nil {
		return err
	}
	if err := s3.EnsureBucket(ctx); err != nil {
		return err
	}
	if pub := os.Getenv("S3_PUBLIC_ENDPOINT"); pub != "" {
		if err := s3.WithPublic(pub, mustEnv("S3_ACCESS_KEY"), mustEnv("S3_SECRET_KEY"), os.Getenv("S3_PUBLIC_USE_SSL") != "false"); err != nil {
			return err
		}
	}

	// The env gives the defaults of the AI tab's "stories" scope; the panel's choice overrides them.
	writer := envOr("STORY_MODEL_WRITER", os.Getenv("OPENROUTER_MODEL"))
	client := llm.New(os.Getenv("OPENROUTER_BASE_URL"), os.Getenv("OPENROUTER_API_KEY"))
	client.ReasoningEffort = envOr("STORY_REASONING_EFFORT", "medium")
	client.AnthropicKey = os.Getenv("ANTHROPIC_API_KEY")
	client.Defaults = llmctl.Settings{
		Provider:        envOr("STORY_LLM_PROVIDER", envOr("LLM_PROVIDER", llmctl.ProviderOpenRouter)),
		OpenRouterModel: writer,
		AnthropicModel:  envOr("ANTHROPIC_MODEL", "claude-opus-5-5"),
	}
	if client.APIKey == "" && client.AnthropicKey == "" {
		return errors.New("OPENROUTER_API_KEY or ANTHROPIC_API_KEY is required")
	}
	if addr := os.Getenv("MAIN_COORDINATOR_ADDR"); addr != "" {
		conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			return err
		}
		defer conn.Close()
		ctl := llmcontrol.New(workflow.NewLLMControlClient(conn), llmctl.ScopeStories)
		client.Settings, client.Record = ctl.Settings, ctl.Record
		go ctl.Run(ctx)
	} else {
		slog.Warn("MAIN_COORDINATOR_ADDR is empty: the AI tab cannot switch the model and does not see the usage")
	}
	// A checker equal to the writer is not a pinned model: both follow the panel.
	checker := os.Getenv("STORY_MODEL_CHECKER")
	if checker == writer {
		checker = ""
	}
	models := engine.Models{Checker: checker, FactCheck: os.Getenv("STORY_FACT_CHECK") != "off", Vision: os.Getenv("STORY_MODEL_VISION")}

	work := envOr("STORY_WORK_DIR", "/work")
	cm := commons.New(filepath.Join(work, "images"))
	renderer := produce.Renderer{Cfg: produce.Config{
		Work: work, TTSURL: envOr("TTS_URL", "http://terex-tts.admin.svc:8000"), Fonts: envOr("STORY_FONTS", "/opt/story/fonts"),
		FontFamily: "Montserrat ExtraBold", Encoder: envOr("STORY_ENCODER", "libx264"), FFmpeg: "ffmpeg", Seed: 7, Commons: cm,
		Concurrency: intEnv("STORY_CONCURRENCY", 1),
	}, CacheMaxBytes: int64(intEnv("STORY_CACHE_MAX_MB", 1024)) << 20}
	// A restart (or a crash mid-render) can leave scratch behind; start within the limit.
	renderer.Cleanup(ctx)
	e := engine.New(&engine.Engine{
		Store: s3, LLM: client,
		Wiki:   func(lang string) engine.Wikipedia { return wiki.New(lang) },
		Picker: &pipeline.Picker{Commons: cm, LLM: client, VisionModel: models.Vision},
		Render: renderer,
		Models: models, Flows: flows, WorkDir: filepath.Join(work, "stories"),
	})
	if u := os.Getenv("TEREX_URL"); u != "" {
		e.Terex = terex.New(u)
	}
	if err := e.LoadFlows(ctx); err != nil {
		return err
	}
	if err := e.Load(ctx); err != nil {
		return err
	}

	wake := make(chan struct{}, 1)
	kick := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	tick := durEnv("STORY_TICK", 5*time.Minute)
	go func() {
		t := time.NewTicker(tick)
		defer t.Stop()
		kick()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				e.Tick(ctx)
				kick()
			case <-wake:
				e.RunQueued(ctx)
			}
		}
	}()

	srv := &http.Server{
		Addr: envOr("HTTP_ADDR", ":8080"), ReadHeaderTimeout: 10 * time.Second,
		Handler: (&server.Server{Engine: e, LLM: client, Token: os.Getenv("STORY_SERVICE_TOKEN"), Kick: kick}).Handler(),
	}
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		srv.Shutdown(shut)
	}()
	cur := client.Current(ctx)
	slog.Info("story-engine started", "addr", srv.Addr, "flows", len(e.ListFlows()), "terex", e.Terex != nil, "provider", cur.Provider, "model", cur.Model(), "checker", models.Checker, "vision", models.Vision != "")
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func loadFlows(path string) ([]engine.Flow, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		slog.Warn("no flows file, running without flows", "path", path)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var flows []engine.Flow
	if err := json.Unmarshal(b, &flows); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for i := range flows {
		f := &flows[i]
		if f.ID == "" || seen[f.ID] || strings.ContainsAny(f.ID, " /") {
			return nil, errors.New("flows: every flow needs a unique id without spaces or slashes")
		}
		seen[f.ID] = true
		if f.Language == "" {
			f.Language = "ru"
		}
	}
	return flows, nil
}

func durEnv(k string, d time.Duration) time.Duration {
	if v := os.Getenv(k); v != "" {
		if x, err := time.ParseDuration(v); err == nil {
			return x
		}
		if n, err := strconv.Atoi(v); err == nil {
			return time.Duration(n) * time.Second
		}
	}
	return d
}

func intEnv(k string, d int) int {
	if n, err := strconv.Atoi(os.Getenv(k)); err == nil && n > 0 {
		return n
	}
	return d
}
