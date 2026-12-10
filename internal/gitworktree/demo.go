package gitworktree

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// DemoManager simulates an isolated worktree conflict session on disk for --demo and unit tests.
type DemoManager struct{}

// NewDemoManager creates a DemoManager that writes conflict fixtures to temporary directories.
func NewDemoManager() *DemoManager {
	return &DemoManager{}
}

// Prepare creates a temporary directory populated with realistic conflict marker files.
func (m *DemoManager) Prepare(_ context.Context, opts StartOptions) (*Session, error) {
	if opts.PRNumber <= 0 {
		return nil, fmt.Errorf("missing PR number")
	}
	strat := opts.Strategy
	if strat == "" {
		strat = StrategyMerge
	}
	wtDir, err := os.MkdirTemp("", fmt.Sprintf("gh-ship-demo-pr-%d-", opts.PRNumber))
	if err != nil {
		return nil, err
	}

	headLabel := opts.HeadRef
	if headLabel == "" {
		headLabel = fmt.Sprintf("pr-%d", opts.PRNumber)
	}
	baseLabel := "origin/" + opts.BaseRef
	if opts.BaseRef == "" {
		baseLabel = "origin/main"
	}

	fixtures := []struct {
		rel     string
		content string
	}{
		{
			rel: "app/models/order_total.rb",
			content: fmt.Sprintf(`class OrderTotal
  def initialize(order)
    @order = order
  end

  def subtotal_cents
<<<<<<< %s
    @order.line_items.sum { |item| item.unit_price_cents * item.quantity }
=======
    @order.line_items.sum(&:total_cents) - @order.discount_cents
>>>>>>> %s
  end
end
`, headLabel, baseLabel),
		},
		{
			rel: "config/checkout.yml",
			content: fmt.Sprintf(`defaults:
  currency: USD
<<<<<<< %s
  round_half_up: true
=======
  rounding_mode: half_even
>>>>>>> %s
`, headLabel, baseLabel),
		},
	}

	for _, fx := range fixtures {
		full := filepath.Join(wtDir, fx.rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			_ = os.RemoveAll(wtDir)
			return nil, err
		}
		if err := os.WriteFile(full, []byte(fx.content), 0o644); err != nil {
			_ = os.RemoveAll(wtDir)
			return nil, err
		}
	}

	notice := "demo mode: simulated isolated worktree (real git remote untouched)"
	if opts.IsCrossRepo && !opts.MaintainerCanModify {
		notice = "cross-repo fork PR has maintainer_can_modify=false — demo push simulated"
	}

	sess := &Session{
		RepoSlug:            opts.RepoSlug,
		PRNumber:            opts.PRNumber,
		WorktreeDir:         wtDir,
		RemoteName:          "origin",
		PushTarget:          "origin",
		HeadRef:             opts.HeadRef,
		HeadSHA:             opts.HeadSHA,
		BaseRef:             opts.BaseRef,
		HeadRepo:            opts.HeadRepo,
		IsCrossRepo:         opts.IsCrossRepo,
		MaintainerCanModify: opts.MaintainerCanModify,
		Strategy:            strat,
		Notice:              notice,
		Demo:                true,
	}
	for _, fx := range fixtures {
		sess.Files = append(sess.Files, ConflictFile{Path: fx.rel, StatusCode: "UU"})
	}
	_ = m.Reload(context.Background(), sess)
	return sess, nil
}

// Reload re-reads every tracked conflict file in the demo worktree.
func (m *DemoManager) Reload(_ context.Context, s *Session) error {
	if s == nil {
		return fmt.Errorf("no active conflict session")
	}
	for i := range s.Files {
		f := &s.Files[i]
		raw, err := os.ReadFile(filepath.Join(s.WorktreeDir, f.Path))
		if err != nil {
			f.Resolved = true
			f.Blocks = nil
			f.Preview = "(deleted)"
			continue
		}
		content := string(raw)
		blocks, _ := ParseConflicts(content)
		f.Blocks = blocks
		f.Preview = content
		f.Resolved = !HasConflictMarkers(content) && len(blocks) == 0 && slices.Contains([]string{"", "M ", "UU"}, f.StatusCode)
		if f.Resolved {
			f.StatusCode = "M "
		} else {
			f.StatusCode = "UU"
		}
	}
	return nil
}

// ResolveFile applies Choice to blockIdx (or all blocks if <0) in the demo temp directory.
func (m *DemoManager) ResolveFile(_ context.Context, s *Session, filePath string, blockIdx int, choice Choice) error {
	if s == nil {
		return fmt.Errorf("no active conflict session")
	}
	full := filepath.Join(s.WorktreeDir, filePath)
	raw, err := os.ReadFile(full)
	if err != nil {
		return err
	}
	updated, err := ResolveConflictBlock(string(raw), blockIdx, choice)
	if err != nil {
		return err
	}
	if err := os.WriteFile(full, []byte(updated), 0o644); err != nil {
		return err
	}
	return m.Reload(context.Background(), s)
}

// MarkResolved checks that conflict markers have been removed from filePath.
func (m *DemoManager) MarkResolved(_ context.Context, s *Session, filePath string) error {
	if s == nil {
		return fmt.Errorf("no active conflict session")
	}
	raw, err := os.ReadFile(filepath.Join(s.WorktreeDir, filePath))
	if err == nil && HasConflictMarkers(string(raw)) {
		return fmt.Errorf("%s still contains conflict markers", filePath)
	}
	return m.Reload(context.Background(), s)
}

// CommitAndPush validates resolution, removes the temporary demo worktree, and returns a status toast.
func (m *DemoManager) CommitAndPush(_ context.Context, s *Session) (string, error) {
	if s == nil {
		return "", fmt.Errorf("no active conflict session")
	}
	_ = m.Reload(context.Background(), s)
	if rem := s.RemainingCount(); rem > 0 {
		return "", fmt.Errorf("%d conflicted file(s) still unresolved", rem)
	}
	_ = os.RemoveAll(s.WorktreeDir)
	return fmt.Sprintf("pushed %s resolution for #%d (%s)", s.Strategy, s.PRNumber, s.HeadRef), nil
}

// AbortAndCleanup removes the temporary demo directory.
func (m *DemoManager) AbortAndCleanup(_ context.Context, s *Session) error {
	if s == nil || s.WorktreeDir == "" {
		return nil
	}
	return os.RemoveAll(s.WorktreeDir)
}
