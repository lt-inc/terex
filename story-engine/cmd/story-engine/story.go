package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"

	"terex/story-engine/internal/commons"
	"terex/story-engine/internal/engine"
	"terex/story-engine/internal/llm"
	"terex/story-engine/internal/pipeline"
	"terex/story-engine/internal/produce"
	"terex/story-engine/internal/store"
	"terex/story-engine/internal/wiki"
)

// storyCmd runs the whole pipeline for one article on this machine: Wikipedia → LLM script →
// fact-check → pictures → narration → mp4. Nothing is published; state lives under -work.
func storyCmd(args []string) {
	fs := flag.NewFlagSet("story", flag.ExitOnError)
	topic := fs.String("topic", "", "Wikipedia article title")
	lang := fs.String("lang", "ru", "Wikipedia and voice language")
	voice := fs.String("voice", "aidar", "terex-tts voice")
	work := fs.String("work", "work", "working directory (state, cache, result)")
	ttsURL := fs.String("tts", envOr("TTS_URL", "http://localhost:8000"), "terex-tts base URL")
	fonts := fs.String("fonts", envOr("STORY_FONTS", "assets/fonts"), "caption fonts directory")
	extra := fs.String("extra", "", "extra instructions for the writer")
	fs.Parse(args)
	if *topic == "" {
		fs.Usage()
		os.Exit(2)
	}
	key := os.Getenv("OPENROUTER_API_KEY")
	writer := envOr("STORY_MODEL_WRITER", os.Getenv("OPENROUTER_MODEL"))
	if key == "" || writer == "" {
		fatal(fmt.Errorf("set OPENROUTER_API_KEY and STORY_MODEL_WRITER (or OPENROUTER_MODEL)"))
	}
	models := engine.Models{Writer: writer, Checker: envOr("STORY_MODEL_CHECKER", writer), FactCheck: true, Vision: os.Getenv("STORY_MODEL_VISION")}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	client := llm.New(os.Getenv("OPENROUTER_BASE_URL"), key)
	client.ReasoningEffort = envOr("STORY_REASONING_EFFORT", "medium")
	cm := commons.New(filepath.Join(*work, "images"))
	e := engine.New(&engine.Engine{
		Store: store.Dir{Root: filepath.Join(*work, "state")}, LLM: client,
		Wiki:   func(l string) engine.Wikipedia { return wiki.New(l) },
		Picker: &pipeline.Picker{Commons: cm, LLM: client, VisionModel: models.Vision},
		Render: produce.Renderer{Cfg: produce.Config{
			Work: *work, TTSURL: *ttsURL, Fonts: *fonts, FontFamily: "Montserrat ExtraBold",
			Encoder: "libx264", FFmpeg: "ffmpeg", Seed: 7, Concurrency: 2, Commons: cm,
		}},
		Models:  models,
		Flows:   []engine.Flow{{ID: "local", Name: "local", Language: *lang, Voice: *voice, Extra: *extra}},
		WorkDir: filepath.Join(*work, "stories"),
	})
	st, err := e.Enqueue(ctx, "local", *topic)
	if err != nil {
		fatal(err)
	}
	// Keep the finished video next to the state instead of deleting the scratch directory.
	e.KeepOutput = filepath.Join(*work, "out")
	e.Process(ctx, st)
	got, _ := e.Get(st.ID)
	slog.Info("story finished", "status", got.Status, "stage", got.Stage, "cost_usd", fmt.Sprintf("%.4f", got.CostUSD), "seconds", got.Seconds)
	if got.Status != engine.StatusRendered && got.Status != engine.StatusSubmitted {
		fatal(fmt.Errorf("%s: %s", got.Status, got.Error))
	}
	fmt.Printf("\nvideo:   %s\ncredits: %s\ncost:    $%.4f\n", filepath.Join(*work, "out", got.ID+".mp4"), filepath.Join(*work, "out", got.ID+".credits.txt"), got.CostUSD)
	for _, d := range got.Dropped {
		fmt.Println("dropped:", d)
	}
}
