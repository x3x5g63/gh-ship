package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime/debug"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/x3x5g63/gh-ship/internal/app"
	"github.com/x3x5g63/gh-ship/internal/github"
	"github.com/x3x5g63/gh-ship/internal/state"
	"github.com/x3x5g63/gh-ship/internal/tui"
)

// version can be overridden at build time via -ldflags="-X main.version=v1.0.0".
var version = "dev"

func resolveVersion() string {
	if version != "" && version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

func main() {
	var (
		demo        bool
		sha         string
		prNum       int
		runs        bool
		buildsAlias bool
		noNotify    bool
		showVersion bool
	)
	flag.BoolVar(&demo, "demo", false, "run with simulated offline acme/storefront PRs and builds")
	flag.StringVar(&sha, "sha", "", "open on the run of a specific commit SHA (defaults to runs view)")
	flag.IntVar(&prNum, "pr", 0, "open on a specific pull request number in prs view")
	flag.BoolVar(&runs, "runs", false, "start in commit runs view instead of prs view")
	flag.BoolVar(&buildsAlias, "builds", false, "alias for --runs")
	flag.BoolVar(&noNotify, "no-notify", false, "disable desktop notifications when builds finish")
	flag.BoolVar(&showVersion, "version", false, "print gh-ship version and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: gh-ship [owner/repo] [--pr <num>] [--sha <sha>] [--runs] [--demo] [--no-notify] [--version]\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if showVersion {
		fmt.Printf("gh-ship %s\n", resolveVersion())
		return
	}

	var repo string
	for _, arg := range flag.Args() {
		if repo == "" {
			repo = arg
		}
	}

	var client app.APIClient
	if demo {
		if repo == "" {
			repo = "acme/storefront"
		}
		client = github.NewDemoClient(time.Now())
	} else {
		if repo == "" {
			repo = state.DetectCurrentRepo(context.Background(), "")
		}
		if repo == "" {
			repo = state.RememberedRepo()
		}
		httpClient, err := github.NewHTTPClient("")
		if err != nil {
			fmt.Fprintf(os.Stderr, "gh-ship: %v\n", err)
			os.Exit(1)
		}
		client = httpClient
	}

	view := app.ViewMode("")
	if runs || buildsAlias {
		view = app.ViewRuns
	}

	ctrl := app.NewController(client, app.Options{
		Repo:     repo,
		SHA:      sha,
		PR:       prNum,
		View:     view,
		Demo:     demo,
		NoNotify: noNotify,
		Remember: func(r string) {
			_ = state.RememberRepo(r)
		},
		OnFinished: func(b github.Build) {
			state.Notify(context.Background(), b)
		},
	})

	prog := tea.NewProgram(
		tui.NewModel(ctrl),
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(),
	)
	if _, err := prog.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "gh-ship: %v\n", err)
		os.Exit(1)
	}
}
