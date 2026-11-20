package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	RabbitURL               string
	GRPCAddr                string
	S3Endpoint              string
	S3PublicEndpoint        string // endpoint embedded into presigned URLs (browser-reachable)
	S3AccessKey             string
	S3SecretKey             string
	S3UseSSL                bool
	S3PublicUseSSL          bool
	StateDir                string
	TmpDir                  string
	AssemblyTmpDir          string
	AssemblyBudgetBytes     int64
	MediaScratchBudgetBytes int64
	MediaMinFreeBytes       int64
	FFmpegThreads           int
	MediaVerifyWait         time.Duration
	TwitchRenderFastPath    bool
	AssemblyLocalReuse      bool
	WhisperBin              string
	WhisperModel            string
	LLMProvider             string // openrouter (default) or anthropic
	OpenRouterKey           string
	OpenRouterModel         string
	AnthropicKey            string
	AnthropicModel          string
	WorkersPerModule        int
	UseNVENC                bool
	ClipMinSec              float64  // highlights: hard lower bound for a clip (the LLM picks the length itself)
	ClipMaxSec              float64  // highlights: hard upper bound
	MaxClips                int      // highlights: max clips per video
	YamnetCmd               string   // YAMNet script command; empty disables audio-event hints
	PromptTags              []string // which hints the LLM sees
	LLMEffort               string   // reasoning effort for either provider.
	LLMTimeout              time.Duration
	LLMChunkChars           int
	CoordinatorAddr         string
	PublisherWorkers        int
	RenderRevisionWorkers   int
	GoogleClientID          string
	GoogleClientSecret      string
	GoogleRedirectURL       string
	YtdlpCookiesFile        string // yt-dlp --cookies source (Netscape cookies.txt); empty = no cookies
	YtdlpProxy              string // yt-dlp --proxy (may hold credentials); empty = the process environment
	YtdlpJSRuntime          string // yt-dlp --js-runtimes value (node, deno, ...); empty = yt-dlp default
	TelegramBotToken        string // Bot API token of the publishing bot; empty = Telegram publishing off
	TelegramAPIURL          string // Bot API base URL; a local Bot API server lifts the 50 MB upload limit
	TelegramMaxUploadMB     int
}

func Load() Config {
	return Config{
		RabbitURL:               env("RABBITMQ_URL", "amqp://guest:guest@rabbitmq:5672/"),
		GRPCAddr:                env("GRPC_ADDR", ":9090"),
		S3Endpoint:              env("S3_ENDPOINT", "minio:9000"),
		S3PublicEndpoint:        env("S3_PUBLIC_ENDPOINT", "localhost:9000"),
		S3AccessKey:             env("S3_ACCESS_KEY", "minioadmin"),
		S3SecretKey:             env("S3_SECRET_KEY", "minioadmin"),
		S3UseSSL:                env("S3_USE_SSL", "false") == "true",
		S3PublicUseSSL:          env("S3_PUBLIC_USE_SSL", env("S3_USE_SSL", "false")) == "true",
		StateDir:                env("STATE_DIR", "/data/state"),
		TmpDir:                  env("TMP_DIR", "/tmp/terex"),
		AssemblyTmpDir:          env("ASSEMBLY_TMP_DIR", "/tmp/terex-assembly"),
		AssemblyBudgetBytes:     envInt64("ASSEMBLY_BUDGET_BYTES", 8<<30),
		MediaScratchBudgetBytes: envInt64("MEDIA_SCRATCH_BUDGET_BYTES", 10<<30),
		MediaMinFreeBytes:       envInt64("MEDIA_MIN_FREE_BYTES", 2<<30),
		FFmpegThreads:           max(1, envInt("FFMPEG_THREADS", 2)),
		MediaVerifyWait:         envDuration("MEDIA_VERIFY_WAIT", 10*time.Second),
		TwitchRenderFastPath:    env("TWITCH_RENDER_FAST_PATH", "false") == "true",
		YtdlpCookiesFile:        env("YTDLP_COOKIES_FILE", ""),
		YtdlpProxy:              env("YTDLP_PROXY", ""),
		YtdlpJSRuntime:          env("YTDLP_JS_RUNTIME", ""),
		AssemblyLocalReuse:      env("ASSEMBLY_LOCAL_REUSE", "false") == "true",
		WhisperBin:              env("WHISPER_BIN", "whisper"),
		WhisperModel:            env("WHISPER_MODEL", "base"),
		LLMProvider:             strings.ToLower(strings.TrimSpace(env("LLM_PROVIDER", "openrouter"))),
		OpenRouterKey:           os.Getenv("OPENROUTER_API_KEY"),
		OpenRouterModel:         env("OPENROUTER_MODEL", "openrouter/free"),
		AnthropicKey:            os.Getenv("ANTHROPIC_API_KEY"),
		AnthropicModel:          env("ANTHROPIC_MODEL", "claude-opus-5-5"),
		WorkersPerModule:        envInt("WORKERS_PER_MODULE", 1),
		UseNVENC:                env("USE_NVENC", "false") == "true",
		ClipMinSec:              envFloat("CLIP_MIN_SEC", 15),
		ClipMaxSec:              envFloat("CLIP_MAX_SEC", 180),
		MaxClips:                envInt("MAX_CLIPS", 12),
		YamnetCmd:               env("YAMNET_CMD", "python3 /opt/terex/yamnet.py"),
		PromptTags:              splitCSV(env("PROMPT_TAGS", "energy:high,energy:spike,laugh,shout,gasp,music,fast,pause_before")),
		LLMEffort:               env("LLM_REASONING_EFFORT", "medium"),
		LLMTimeout:              envDuration("LLM_TIMEOUT", 240*time.Second),
		LLMChunkChars:           envInt("LLM_CHUNK_CHARS", 80000),
		CoordinatorAddr:         env("MAIN_COORDINATOR_ADDR", "main-be:9091"),
		PublisherWorkers:        max(1, envInt("PUBLISHER_WORKERS", 2)),
		RenderRevisionWorkers:   max(1, envInt("RENDER_REVISION_WORKERS", 1)),
		GoogleClientID:          os.Getenv("GOOGLE_CLIENT_ID"),
		GoogleClientSecret:      os.Getenv("GOOGLE_CLIENT_SECRET"),
		GoogleRedirectURL:       os.Getenv("GOOGLE_REDIRECT_URL"),
		TelegramBotToken:        os.Getenv("TELEGRAM_BOT_TOKEN"),
		TelegramAPIURL:          env("TELEGRAM_API_URL", "https://api.telegram.org"),
		TelegramMaxUploadMB:     envInt("TELEGRAM_MAX_UPLOAD_MB", 50),
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envDuration(k string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(os.Getenv(k)); err == nil {
		return d
	}
	return def
}

func envFloat(k string, def float64) float64 {
	if v, err := strconv.ParseFloat(os.Getenv(k), 64); err == nil {
		return v
	}
	return def
}

func splitCSV(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func envInt(k string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return v
	}
	return def
}

func envInt64(k string, def int64) int64 {
	if v, err := strconv.ParseInt(os.Getenv(k), 10, 64); err == nil && v > 0 {
		return v
	}
	return def
}
