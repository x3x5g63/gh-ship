package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/x3x5g63/gh-ship/internal/app"
	"github.com/x3x5g63/gh-ship/internal/github"
	"github.com/x3x5g63/gh-ship/internal/state"
	"github.com/x3x5g63/gh-ship/internal/tui"
)

func main() {
	var (
		demo     bool
		sha      string
		noNotify bool
	)
	flag.BoolVar(&demo, "demo", false, "run with simulated offline acme/storefront builds")
	flag.StringVar(&sha, "sha", "", "open on the build of a specific commit SHA")
	flag.BoolVar(&noNotify, "no-notify", false, "disable desktop notifications when builds finish")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: gh-ship [owner/repo] [--sha <sha>] [--demo] [--no-notify]\n")
		flag.PrintDefaults()
	}
	flag.Parse()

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

	ctrl := app.NewController(client, app.Options{
		Repo:     repo,
		SHA:      sha,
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
