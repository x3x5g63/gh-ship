package state

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/aymanbagabas/go-osc52/v2"
	"github.com/x3x5g63/gh-ship/internal/github"
)

func stateFilePath() (string, error) {
	if xdg := os.Getenv("XDG_STATE_HOME"); xdg != "" {
		return filepath.Join(xdg, "gh-ship", "repository"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "gh-ship", "repository"), nil
}

// RememberedRepo returns the last successfully opened repository, or empty string.
func RememberedRepo() string {
	p, err := stateFilePath()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// RememberRepo persists the last successfully watched repository.
func RememberRepo(repo string) error {
	if repo == "" {
		return nil
	}
	p, err := stateFilePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(repo+"\n"), 0o644)
}

// DetectCurrentRepo inspects git remotes in dir (or cwd if empty) for a GitHub owner/repo.
func DetectCurrentRepo(ctx context.Context, dir string) string {
	tctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	cmd := exec.CommandContext(tctx, "git", "remote", "get-url", "origin")
	if dir != "" {
		cmd.Dir = dir
	}
	if out, err := cmd.Output(); err == nil {
		if repo := github.RepoFromRemote(string(out)); repo != "" {
			return repo
		}
	}

	cmdAll := exec.CommandContext(tctx, "git", "remote", "-v")
	if dir != "" {
		cmdAll.Dir = dir
	}
	out, err := cmdAll.Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			if repo := github.RepoFromRemote(fields[1]); repo != "" {
				return repo
			}
		}
	}
	return ""
}

// CopyClipboard writes text to the OS clipboard if available and emits an OSC 52 sequence.
func CopyClipboard(ctx context.Context, text string) error {
	if text == "" {
		return nil
	}
	nativeErr := copyNative(ctx, text)
	// Also write OSC 52 to stderr so SSH / tmux sessions receive the copy sequence.
	_, oscErr := osc52.New(text).WriteTo(os.Stderr)
	if nativeErr == nil {
		return nil
	}
	return oscErr
}

func copyNative(ctx context.Context, text string) error {
	tctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	type clipCmd struct {
		bin  string
		args []string
	}
	var candidates []clipCmd
	switch runtime.GOOS {
	case "darwin":
		candidates = []clipCmd{{bin: "pbcopy"}}
	default:
		candidates = []clipCmd{
			{bin: "wl-copy"},
			{bin: "xclip", args: []string{"-selection", "clipboard"}},
			{bin: "xsel", args: []string{"--clipboard", "--input"}},
		}
	}
	for _, c := range candidates {
		path, err := exec.LookPath(c.bin)
		if err != nil {
			continue
		}
		cmd := exec.CommandContext(tctx, path, c.args...)
		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err == nil {
			return nil
		}
	}
	return fmt.Errorf("no native clipboard utility available")
}

// OpenURL opens a web URL in the user's default browser.
func OpenURL(ctx context.Context, url string) error {
	if url == "" {
		return nil
	}
	var bin string
	switch runtime.GOOS {
	case "darwin":
		bin = "open"
	default:
		bin = "xdg-open"
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return err
	}
	cmd := exec.Command(path, url)
	return cmd.Start()
}

// Notify dispatches a cross-platform desktop notification when an active build completes.
func Notify(ctx context.Context, build github.Build) {
	verb := map[string]string{
		"success":   "passed",
		"failure":   "failed",
		"cancelled": "was cancelled",
		"neutral":   "finished",
	}[build.State]
	if verb == "" {
		verb = "finished"
	}
	took := fmt.Sprintf("%ds", build.Seconds)
	if build.Seconds >= 60 {
		took = fmt.Sprintf("%dm %ds", build.Seconds/60, build.Seconds%60)
	}
	summary := fmt.Sprintf("Build %s", verb)
	body := fmt.Sprintf("%s\n%s · %s", build.Title, build.Branch, took)

	tctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	switch runtime.GOOS {
	case "darwin":
		script := fmt.Sprintf("display notification %q with title %q", body, "gh-ship · "+summary)
		_ = exec.CommandContext(tctx, "osascript", "-e", script).Start()
	default:
		args := []string{"--app-name=gh-ship"}
		if build.State == "failure" {
			args = append(args, "--urgency=critical")
		}
		args = append(args, summary, body)
		_ = exec.CommandContext(tctx, "notify-send", args...).Start()
	}
}
