// story-engine makes educational shorts from Wikipedia articles: it writes and fact-checks a
// script with an LLM, finds freely licensed pictures, narrates with terex-tts, renders the video
// and hands it to terex for approval and publishing.
//
//	story-engine serve                         run the service (flows, API, worker)
//	story-engine story -topic "Статья"         run the whole pipeline locally for one article
//	story-engine render -script s.json         render a ready script (no LLM)
//	story-engine search -q "query" | -cat Cat  list Commons candidates to pin in a script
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
	"terex/story-engine/internal/produce"
	"terex/story-engine/internal/script"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})))
	switch os.Args[1] {
	case "serve":
		serveCmd()
	case "render":
		renderCmd(os.Args[2:])
	case "search":
		searchCmd(os.Args[2:])
	case "story":
		storyCmd(os.Args[2:])
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage:\n  story-engine serve\n  story-engine story -topic \"Article title\" [flags]\n  story-engine render -script script.json -out video.mp4 [flags]\n  story-engine search -q \"query\" | -cat Category [-n 12]")
	os.Exit(2)
}

func renderCmd(args []string) {
	fs := flag.NewFlagSet("render", flag.ExitOnError)
	scriptPath := fs.String("script", "", "script JSON")
	outPath := fs.String("out", "story.mp4", "output mp4")
	work := fs.String("work", "work", "working and cache directory")
	ttsURL := fs.String("tts", envOr("TTS_URL", "http://localhost:8000"), "terex-tts base URL")
	fonts := fs.String("fonts", envOr("STORY_FONTS", "assets/fonts"), "directory with caption fonts")
	family := fs.String("font-family", "Montserrat ExtraBold", "font family name inside the TTF")
	encoder := fs.String("encoder", "libx264", "libx264 or h264_nvenc")
	ffmpeg := fs.String("ffmpeg", "ffmpeg", "ffmpeg binary")
	stage := fs.String("stage", "all", "resolve (only pick pictures) or all")
	seed := fs.Int("seed", 7, "voice seed")
	fs.Parse(args)
	if *scriptPath == "" {
		fs.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	sc, err := script.Load(*scriptPath)
	if err != nil {
		fatal(err)
	}
	cfg := produce.Config{Work: *work, TTSURL: *ttsURL, Fonts: *fonts, FontFamily: *family, Encoder: *encoder, FFmpeg: *ffmpeg, Seed: *seed}
	if _, err := produce.Run(ctx, cfg, sc, *outPath, *stage); err != nil {
		fatal(err)
	}
}

// searchCmd lists usable Commons candidates so a human can pin the right picture in a script.
func searchCmd(args []string) {
	fs := flag.NewFlagSet("search", flag.ExitOnError)
	q := fs.String("q", "", "search query")
	cat := fs.String("cat", "", "list a Commons category instead of searching")
	n := fs.Int("n", 12, "how many candidates")
	work := fs.String("work", "work", "cache directory")
	dl := fs.Bool("download", false, "download thumbnails into <work>/images and print paths")
	minW := fs.Int("min-width", 900, "minimum original width")
	fs.Parse(args)
	if *q == "" && *cat == "" {
		fs.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	c := commons.New(filepath.Join(*work, "images"))
	var imgs []commons.Image
	var err error
	if *cat != "" {
		imgs, err = c.Category(ctx, *cat, *minW)
	} else {
		imgs, err = c.Search(ctx, *q, *minW)
	}
	if err != nil {
		fatal(err)
	}
	for i, img := range imgs {
		if i >= *n {
			break
		}
		path := ""
		if *dl {
			if d, err := c.Download(ctx, img); err == nil {
				path = "  " + d.Path
			}
		}
		fmt.Printf("%2d. %s | %s | %dx%d%s\n", i+1, img.Title, img.License, img.Width, img.Height, path)
	}
}

func fatal(err error) {
	slog.Error("failed", "err", err)
	os.Exit(1)
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
