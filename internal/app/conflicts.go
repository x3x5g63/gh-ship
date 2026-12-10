package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/x3x5g63/gh-ship/internal/gitworktree"
)

type conflictPreparedMsg struct {
	repo string
	sess *gitworktree.Session
	err  error
}

type conflictUpdatedMsg struct {
	toast string
	err   error
}

type conflictPushedMsg struct {
	prNum int
	toast string
	err   error
}

type conflictAbortedMsg struct {
	toast string
}

type demoConflictResolver interface {
	MarkPRMergeable(num int)
}

// StartConflictResolution prepares an isolated worktree and applies merge or rebase onto PR prNum.
func (c *Controller) StartConflictResolution(prNum int, strategy gitworktree.Strategy) tea.Cmd {
	if c.Repo == "" || prNum <= 0 || c.ConflictBusy {
		return nil
	}
	p, ok := c.SelectedPRPipeline()
	if !ok || p.PR.Number != prNum {
		for _, cand := range c.PRPipelines {
			if cand.PR.Number == prNum {
				p = cand
				ok = true
				break
			}
		}
	}
	if !ok {
		return nil
	}
	c.ConflictBusy = true
	c.ConflictError = ""
	repo := c.Repo
	wt := c.worktree
	opts := gitworktree.StartOptions{
		RepoDir:             c.opts.RepoDir,
		RepoSlug:            repo,
		PRNumber:            p.PR.Number,
		HeadRef:             p.PR.HeadRef,
		HeadSHA:             p.PR.HeadSHA,
		BaseRef:             p.PR.BaseRef,
		HeadRepo:            p.PR.HeadRepo,
		IsCrossRepo:         p.PR.IsCrossRepo,
		MaintainerCanModify: p.PR.MaintainerCanModify,
		Strategy:            strategy,
	}
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		sess, err := wt.Prepare(ctx, opts)
		return conflictPreparedMsg{repo: repo, sess: sess, err: err}
	}
}

// ReloadConflictSession re-reads conflict files from the active worktree (e.g. after external $EDITOR).
func (c *Controller) ReloadConflictSession() tea.Cmd {
	if c.ConflictSession == nil || c.ConflictBusy {
		return nil
	}
	c.ConflictBusy = true
	c.ConflictError = ""
	sess := c.ConflictSession
	wt := c.worktree
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := wt.Reload(ctx, sess)
		return conflictUpdatedMsg{err: err}
	}
}

// ResolveConflictChoice applies Ours/Theirs/Both to a conflict block (or all blocks if blockIdx < 0) in filePath.
func (c *Controller) ResolveConflictChoice(filePath string, blockIdx int, choice gitworktree.Choice) tea.Cmd {
	if c.ConflictSession == nil || c.ConflictBusy {
		return nil
	}
	c.ConflictBusy = true
	c.ConflictError = ""
	sess := c.ConflictSession
	wt := c.worktree
	toast := fmt.Sprintf("applied %s on %s", choice, filePath)
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := wt.ResolveFile(ctx, sess, filePath, blockIdx, choice)
		return conflictUpdatedMsg{toast: toast, err: err}
	}
}

// MarkConflictFileResolved checks conflict markers are gone and stages filePath in the worktree.
func (c *Controller) MarkConflictFileResolved(filePath string) tea.Cmd {
	if c.ConflictSession == nil || c.ConflictBusy {
		return nil
	}
	c.ConflictBusy = true
	c.ConflictError = ""
	sess := c.ConflictSession
	wt := c.worktree
	toast := "staged " + filePath
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := wt.MarkResolved(ctx, sess, filePath)
		return conflictUpdatedMsg{toast: toast, err: err}
	}
}

// CommitAndPushConflictResolution finishes merge/rebase and pushes the updated branch.
func (c *Controller) CommitAndPushConflictResolution() tea.Cmd {
	if c.ConflictSession == nil || c.ConflictBusy {
		return nil
	}
	c.ConflictBusy = true
	c.ConflictError = ""
	sess := c.ConflictSession
	wt := c.worktree
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		msg, err := wt.CommitAndPush(ctx, sess)
		if errors.Is(err, gitworktree.ErrMoreConflicts) {
			return conflictPushedMsg{
				prNum: sess.PRNumber,
				err:   fmt.Errorf("rebase paused on another commit with conflicts — resolve remaining files"),
			}
		}
		return conflictPushedMsg{prNum: sess.PRNumber, toast: msg, err: err}
	}
}

// AbortConflictResolution aborts and removes the active worktree asynchronously.
func (c *Controller) AbortConflictResolution() tea.Cmd {
	if c.ConflictSession == nil {
		return nil
	}
	c.ConflictBusy = true
	sess := c.ConflictSession
	wt := c.worktree
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = wt.AbortAndCleanup(ctx, sess)
		return conflictAbortedMsg{toast: "aborted conflict resolution and removed worktree"}
	}
}

// CleanupConflictSession synchronously removes any lingering temporary worktree (used on quit/repo switch).
func (c *Controller) CleanupConflictSession() {
	if c.ConflictSession != nil {
		_ = c.worktree.AbortAndCleanup(context.Background(), c.ConflictSession)
		c.ConflictSession = nil
		c.ConflictError = ""
		c.ConflictBusy = false
	}
}

func (c *Controller) markPRMergeableLocally(prNum int) {
	if res, ok := c.client.(demoConflictResolver); ok {
		res.MarkPRMergeable(prNum)
	}
	for i := range c.AllPRs {
		if c.AllPRs[i].Number == prNum {
			c.AllPRs[i].Mergeable = "MERGEABLE"
			break
		}
	}
	c.rebuild()
}
