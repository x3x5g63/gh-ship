package gitworktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/x3x5g63/gh-ship/internal/github"
)

// Strategy determines how local conflict resolution integrates BaseRef into HeadRef.
type Strategy string

const (
	StrategyMerge  Strategy = "merge"
	StrategyRebase Strategy = "rebase"
)

// ErrMoreConflicts indicates a multi-commit rebase hit a subsequent commit's conflict.
var ErrMoreConflicts = errors.New("rebase paused on another commit with conflicts")

// StartOptions configures preparing an isolated worktree for conflict resolution.
type StartOptions struct {
	RepoDir             string
	RepoSlug            string
	PRNumber            int
	HeadRef             string
	HeadSHA             string
	BaseRef             string
	HeadRepo            string
	IsCrossRepo         bool
	MaintainerCanModify bool
	Strategy            Strategy
}

// Session holds the state of an active conflict resolution worktree.
type Session struct {
	RepoSlug            string
	PRNumber            int
	RepoRoot            string
	WorktreeDir         string
	RemoteName          string
	RemoteURL           string
	PushTarget          string
	HeadRef             string
	HeadSHA             string
	BaseRef             string
	HeadRepo            string
	IsCrossRepo         bool
	MaintainerCanModify bool
	Strategy            Strategy
	Files               []ConflictFile
	Notice              string
	Demo                bool
}

// RemainingCount returns how many conflicted files are still unresolved.
func (s *Session) RemainingCount() int {
	n := 0
	for _, f := range s.Files {
		if !f.Resolved {
			n++
		}
	}
	return n
}

// AllResolved reports whether every tracked conflict file has been resolved and staged.
func (s *Session) AllResolved() bool {
	return s != nil && s.RemainingCount() == 0
}

// Manager abstracts isolated worktree conflict preparation, resolution, and push/cleanup.
type Manager interface {
	Prepare(ctx context.Context, opts StartOptions) (*Session, error)
	Reload(ctx context.Context, s *Session) error
	ResolveFile(ctx context.Context, s *Session, filePath string, blockIdx int, choice Choice) error
	MarkResolved(ctx context.Context, s *Session, filePath string) error
	CommitAndPush(ctx context.Context, s *Session) (string, error)
	AbortAndCleanup(ctx context.Context, s *Session) error
}

// GitManager implements Manager using real isolated git worktrees.
type GitManager struct{}

// NewGitManager creates a Manager backed by the local git binary.
func NewGitManager() *GitManager {
	return &GitManager{}
}

// Prepare creates a temporary detached worktree and runs merge or rebase against origin/<base>.
func (m *GitManager) Prepare(ctx context.Context, opts StartOptions) (*Session, error) {
	if opts.PRNumber <= 0 || opts.HeadRef == "" || opts.BaseRef == "" {
		return nil, fmt.Errorf("missing PR head/base metadata")
	}
	strat := opts.Strategy
	if strat == "" {
		strat = StrategyMerge
	}

	dir := opts.RepoDir
	if dir == "" {
		dir = "."
	}
	repoRoot, err := runGit(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("not inside a local git checkout for %s: %w", opts.RepoSlug, err)
	}
	repoRoot = strings.TrimSpace(repoRoot)

	remoteName, remoteURL, err := resolveMatchingRemote(ctx, repoRoot, opts.RepoSlug)
	if err != nil {
		return nil, err
	}

	// Fetch target base branch and PR head commit without altering local branches.
	if _, err := runGit(ctx, repoRoot, "fetch", "--no-tags", remoteName, opts.BaseRef); err != nil {
		return nil, fmt.Errorf("fetch base %s/%s: %w", remoteName, opts.BaseRef, err)
	}
	baseOIDOut, err := runGit(ctx, repoRoot, "rev-parse", "FETCH_HEAD")
	if err != nil {
		return nil, err
	}
	baseOID := strings.TrimSpace(baseOIDOut)

	headOID, err := fetchPRHeadOID(ctx, repoRoot, remoteName, opts.PRNumber, opts.HeadRef, opts.IsCrossRepo)
	if err != nil {
		return nil, err
	}

	wtDir, err := os.MkdirTemp("", fmt.Sprintf("gh-ship-pr-%d-", opts.PRNumber))
	if err != nil {
		return nil, fmt.Errorf("create temp worktree dir: %w", err)
	}
	// Remove empty temp dir so git worktree add creates it cleanly.
	_ = os.Remove(wtDir)

	cleanupOnErr := func() {
		_, _ = runGit(context.Background(), repoRoot, "worktree", "remove", "--force", wtDir)
		_ = os.RemoveAll(wtDir)
		_, _ = runGit(context.Background(), repoRoot, "worktree", "prune")
	}

	if _, err := runGit(ctx, repoRoot, "worktree", "add", "--detach", wtDir, headOID); err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("create isolated worktree: %w", err)
	}

	pushTarget := remoteName
	notice := ""
	if opts.IsCrossRepo {
		if opts.HeadRepo != "" {
			pushTarget = deriveForkPushURL(remoteURL, opts.HeadRepo)
		}
		if !opts.MaintainerCanModify {
			notice = "cross-repo fork PR has maintainer_can_modify=false — push will require fork push access"
		} else {
			notice = fmt.Sprintf("cross-repo fork PR — push targets %s (%s)", opts.HeadRepo, opts.HeadRef)
		}
	}

	sess := &Session{
		RepoSlug:            opts.RepoSlug,
		PRNumber:            opts.PRNumber,
		RepoRoot:            repoRoot,
		WorktreeDir:         wtDir,
		RemoteName:          remoteName,
		RemoteURL:           remoteURL,
		PushTarget:          pushTarget,
		HeadRef:             opts.HeadRef,
		HeadSHA:             headOID,
		BaseRef:             opts.BaseRef,
		HeadRepo:            opts.HeadRepo,
		IsCrossRepo:         opts.IsCrossRepo,
		MaintainerCanModify: opts.MaintainerCanModify,
		Strategy:            strat,
		Notice:              notice,
	}

	// Start merge or rebase in the detached worktree.
	var opErr error
	if strat == StrategyRebase {
		_, opErr = runGitEnv(ctx, wtDir, []string{"GIT_EDITOR=true"}, "rebase", baseOID)
	} else {
		_, opErr = runGitEnv(ctx, wtDir, []string{"GIT_EDITOR=true"}, "merge", "--no-edit", baseOID)
	}

	if err := m.scanSessionFiles(ctx, sess); err != nil {
		cleanupOnErr()
		return nil, err
	}
	if opErr != nil && len(sess.Files) == 0 {
		cleanupOnErr()
		return nil, fmt.Errorf("git %s failed without conflict markers: %w", strat, opErr)
	}
	if opErr == nil && len(sess.Files) == 0 {
		sess.Notice = fmt.Sprintf("no conflicts detected when integrating %s (%s cleanly applied)", opts.BaseRef, strat)
	}
	return sess, nil
}

// Reload refreshes conflict files and marker blocks from the worktree on disk.
func (m *GitManager) Reload(ctx context.Context, s *Session) error {
	if s == nil {
		return fmt.Errorf("no active conflict session")
	}
	return m.scanSessionFiles(ctx, s)
}

func (m *GitManager) scanSessionFiles(ctx context.Context, s *Session) error {
	statusOut, err := runGit(ctx, s.WorktreeDir, "status", "--porcelain")
	if err != nil {
		return fmt.Errorf("git status in worktree: %w", err)
	}

	prevPaths := make(map[string]ConflictFile, len(s.Files))
	for _, f := range s.Files {
		prevPaths[f.Path] = f
	}

	seen := make(map[string]bool)
	var files []ConflictFile
	for _, rawLine := range strings.Split(strings.TrimRight(statusOut, "\r\n"), "\n") {
		if len(rawLine) < 4 {
			continue
		}
		code := rawLine[:2]
		path := strings.TrimSpace(rawLine[3:])
		if idx := strings.Index(path, " -> "); idx >= 0 {
			path = path[idx+4:]
		}
		unmerged := isUnmergedCode(code)
		_, trackedPreviously := prevPaths[path]
		if !unmerged && !trackedPreviously {
			continue
		}
		seen[path] = true
		cf, err := buildConflictFile(s.WorktreeDir, path, code, unmerged)
		if err != nil {
			return err
		}
		files = append(files, cf)
	}
	// Preserve previously conflicted files that were resolved and staged without deletion.
	for _, prev := range s.Files {
		if !seen[prev.Path] {
			cf, err := buildConflictFile(s.WorktreeDir, prev.Path, "M ", false)
			if err == nil {
				files = append(files, cf)
			}
		}
	}
	s.Files = files
	return nil
}

func buildConflictFile(wtDir, relPath, code string, unmerged bool) (ConflictFile, error) {
	absPath := filepath.Join(wtDir, relPath)
	raw, err := os.ReadFile(absPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ConflictFile{
				Path:       relPath,
				StatusCode: code,
				Resolved:   !unmerged,
				Preview:    "(deleted in working tree)",
			}, nil
		}
		return ConflictFile{}, fmt.Errorf("read %s: %w", relPath, err)
	}
	if bytes.IndexByte(raw, 0) >= 0 {
		return ConflictFile{
			Path:       relPath,
			StatusCode: code,
			Binary:     true,
			Resolved:   !unmerged,
			Preview:    "(binary file)",
		}, nil
	}
	content := string(raw)
	blocks, parseErr := ParseConflicts(content)
	if parseErr != nil {
		return ConflictFile{
			Path:       relPath,
			StatusCode: code,
			Resolved:   false,
			Preview:    content,
		}, nil
	}
	resolved := !unmerged && len(blocks) == 0 && !HasConflictMarkers(content)
	return ConflictFile{
		Path:       relPath,
		StatusCode: code,
		Resolved:   resolved,
		Blocks:     blocks,
		Preview:    content,
	}, nil
}

// ResolveFile applies Choice (Ours/Theirs/Both) to blockIdx (or all blocks if <0) and stages if clear.
func (m *GitManager) ResolveFile(ctx context.Context, s *Session, filePath string, blockIdx int, choice Choice) error {
	if s == nil {
		return fmt.Errorf("no active conflict session")
	}
	absPath := filepath.Join(s.WorktreeDir, filePath)
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return err
	}
	updated, err := ResolveConflictBlock(string(raw), blockIdx, choice)
	if err != nil {
		return err
	}
	if err := os.WriteFile(absPath, []byte(updated), 0o644); err != nil {
		return err
	}
	if !HasConflictMarkers(updated) {
		if _, err := runGit(ctx, s.WorktreeDir, "add", "--", filePath); err != nil {
			return fmt.Errorf("git add %s: %w", filePath, err)
		}
	}
	return m.scanSessionFiles(ctx, s)
}

// MarkResolved verifies no conflict markers remain in filePath and runs git add.
func (m *GitManager) MarkResolved(ctx context.Context, s *Session, filePath string) error {
	if s == nil {
		return fmt.Errorf("no active conflict session")
	}
	absPath := filepath.Join(s.WorktreeDir, filePath)
	raw, err := os.ReadFile(absPath)
	if err == nil && HasConflictMarkers(string(raw)) {
		return fmt.Errorf("%s still contains conflict markers", filePath)
	}
	if errors.Is(err, os.ErrNotExist) {
		if _, err := runGit(ctx, s.WorktreeDir, "rm", "--", filePath); err != nil {
			return fmt.Errorf("git rm %s: %w", filePath, err)
		}
	} else if _, err := runGit(ctx, s.WorktreeDir, "add", "--", filePath); err != nil {
		return fmt.Errorf("git add %s: %w", filePath, err)
	}
	return m.scanSessionFiles(ctx, s)
}

// CommitAndPush finishes the merge/rebase commit, pushes to the PR head branch, and removes the worktree.
func (m *GitManager) CommitAndPush(ctx context.Context, s *Session) (string, error) {
	if s == nil {
		return "", fmt.Errorf("no active conflict session")
	}
	if err := m.scanSessionFiles(ctx, s); err != nil {
		return "", err
	}
	if rem := s.RemainingCount(); rem > 0 {
		return "", fmt.Errorf("%d conflicted file(s) still unresolved", rem)
	}

	if s.Strategy == StrategyRebase {
		for rebaseInProgress(ctx, s.WorktreeDir) {
			if _, err := runGitEnv(ctx, s.WorktreeDir, []string{"GIT_EDITOR=true"}, "rebase", "--continue"); err != nil {
				_ = m.scanSessionFiles(ctx, s)
				if s.RemainingCount() > 0 {
					return "", ErrMoreConflicts
				}
				return "", fmt.Errorf("git rebase --continue: %w", err)
			}
		}
	} else if mergeInProgress(ctx, s.WorktreeDir) {
		if _, err := runGitEnv(ctx, s.WorktreeDir, []string{"GIT_EDITOR=true"}, "commit", "--no-edit"); err != nil {
			return "", fmt.Errorf("git commit merge: %w", err)
		}
	}

	refspec := fmt.Sprintf("HEAD:refs/heads/%s", s.HeadRef)
	var pushOut string
	var err error
	if s.Strategy == StrategyRebase {
		lease := "--force-with-lease"
		if s.HeadSHA != "" {
			lease = fmt.Sprintf("--force-with-lease=refs/heads/%s:%s", s.HeadRef, s.HeadSHA)
		}
		pushOut, err = runGit(ctx, s.WorktreeDir, "push", lease, s.PushTarget, refspec)
	} else {
		pushOut, err = runGit(ctx, s.WorktreeDir, "push", s.PushTarget, refspec)
	}
	if err != nil {
		return "", fmt.Errorf("git push failed: %w", err)
	}
	_ = m.removeWorktree(ctx, s)
	msg := fmt.Sprintf("pushed %s resolution for #%d (%s)", s.Strategy, s.PRNumber, s.HeadRef)
	if trimmed := strings.TrimSpace(pushOut); trimmed != "" {
		return msg + ": " + trimmed, nil
	}
	return msg, nil
}

// AbortAndCleanup aborts any in-progress operation and removes the isolated worktree.
func (m *GitManager) AbortAndCleanup(ctx context.Context, s *Session) error {
	if s == nil {
		return nil
	}
	if s.WorktreeDir != "" {
		_, _ = runGit(ctx, s.WorktreeDir, "merge", "--abort")
		_, _ = runGit(ctx, s.WorktreeDir, "rebase", "--abort")
	}
	return m.removeWorktree(ctx, s)
}

func (m *GitManager) removeWorktree(ctx context.Context, s *Session) error {
	if s == nil || s.WorktreeDir == "" {
		return nil
	}
	if s.RepoRoot != "" {
		_, _ = runGit(ctx, s.RepoRoot, "worktree", "remove", "--force", s.WorktreeDir)
		_, _ = runGit(ctx, s.RepoRoot, "worktree", "prune")
	}
	return os.RemoveAll(s.WorktreeDir)
}

func fetchPRHeadOID(ctx context.Context, repoRoot, remote string, prNum int, headRef string, crossRepo bool) (string, error) {
	prRef := fmt.Sprintf("refs/pull/%d/head", prNum)
	if _, err := runGit(ctx, repoRoot, "fetch", "--no-tags", remote, prRef); err == nil {
		oid, err := runGit(ctx, repoRoot, "rev-parse", "FETCH_HEAD")
		if err == nil {
			return strings.TrimSpace(oid), nil
		}
	}
	if crossRepo {
		return "", fmt.Errorf("failed to fetch cross-repo PR ref %s from %s", prRef, remote)
	}
	if _, err := runGit(ctx, repoRoot, "fetch", "--no-tags", remote, headRef); err != nil {
		return "", fmt.Errorf("fetch head %s/%s: %w", remote, headRef, err)
	}
	oid, err := runGit(ctx, repoRoot, "rev-parse", "FETCH_HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(oid), nil
}

func resolveMatchingRemote(ctx context.Context, repoRoot, expectedSlug string) (name, rawURL string, err error) {
	out, err := runGit(ctx, repoRoot, "remote", "-v")
	if err != nil {
		return "", "", fmt.Errorf("list git remotes: %w", err)
	}
	var originURL string
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		rName, rURL := fields[0], fields[1]
		if rName == "origin" && originURL == "" {
			originURL = rURL
		}
		if expectedSlug != "" && strings.EqualFold(github.RepoFromRemote(rURL), expectedSlug) {
			return rName, rURL, nil
		}
	}
	if expectedSlug == "" && originURL != "" {
		return "origin", originURL, nil
	}
	if originURL != "" {
		return "", "", fmt.Errorf("local repo (%s) does not match %s; run gh-ship inside a clone of %s", github.RepoFromRemote(originURL), expectedSlug, expectedSlug)
	}
	return "", "", fmt.Errorf("no git remote found for %s", expectedSlug)
}

func deriveForkPushURL(originURL, headRepo string) string {
	if strings.HasPrefix(originURL, "git@") {
		return fmt.Sprintf("git@github.com:%s.git", headRepo)
	}
	if strings.HasPrefix(originURL, "ssh://") {
		return fmt.Sprintf("ssh://git@github.com/%s.git", headRepo)
	}
	return fmt.Sprintf("https://github.com/%s.git", headRepo)
}

func isUnmergedCode(code string) bool {
	if strings.Contains(code, "U") {
		return true
	}
	return code == "AA" || code == "DD"
}

func mergeInProgress(ctx context.Context, wtDir string) bool {
	_, err := runGit(ctx, wtDir, "rev-parse", "-q", "--verify", "MERGE_HEAD")
	return err == nil
}

func rebaseInProgress(ctx context.Context, wtDir string) bool {
	gitDir, err := runGit(ctx, wtDir, "rev-parse", "--git-dir")
	if err != nil {
		return false
	}
	gd := strings.TrimSpace(gitDir)
	if !filepath.IsAbs(gd) {
		gd = filepath.Join(wtDir, gd)
	}
	if _, err := os.Stat(filepath.Join(gd, "rebase-merge")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(gd, "rebase-apply")); err == nil {
		return true
	}
	return false
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	return runGitEnv(ctx, dir, nil, args...)
}

func runGitEnv(ctx context.Context, dir string, extraEnv []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(errBuf.String())
		if detail == "" {
			detail = strings.TrimSpace(out.String())
		}
		if detail != "" {
			return out.String(), fmt.Errorf("%w: %s", err, detail)
		}
		return out.String(), err
	}
	return out.String(), nil
}
