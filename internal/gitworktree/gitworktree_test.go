package gitworktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseAndResolveConflicts(t *testing.T) {
	sample := strings.Join([]string{
		"header",
		"<<<<<<< feat",
		"ours line 1",
		"||||||| base",
		"base line",
		"=======",
		"theirs line 1",
		">>>>>>> origin/main",
		"middle",
		"<<<<<<< feat",
		"ours 2",
		"=======",
		"theirs 2",
		">>>>>>> origin/main",
		"footer",
	}, "\n") + "\n"

	blocks, err := ParseConflicts(sample)
	if err != nil {
		t.Fatalf("ParseConflicts error: %v", err)
	}
	if len(blocks) != 2 {
		t.Fatalf("len(blocks) = %d, want 2", len(blocks))
	}
	if blocks[0].OursLabel != "feat" || blocks[0].BaseLabel != "base" || blocks[0].TheirsLabel != "origin/main" {
		t.Fatalf("unexpected block 0 labels: %+v", blocks[0])
	}

	tests := []struct {
		name     string
		blockIdx int
		choice   Choice
		wantSub  string
		wantLeft bool
	}{
		{"resolve first ours", 0, ChoiceOurs, "header\nours line 1\nmiddle", true},
		{"resolve second theirs", 1, ChoiceTheirs, "middle\ntheirs 2\nfooter\n", true},
		{"resolve all both", -1, ChoiceBoth, "ours line 1\ntheirs line 1\nmiddle\nours 2\ntheirs 2\nfooter\n", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveConflictBlock(sample, tc.blockIdx, tc.choice)
			if err != nil {
				t.Fatalf("ResolveConflictBlock error: %v", err)
			}
			if !strings.Contains(got, tc.wantSub) {
				t.Fatalf("got:\n%s\nwant substring:\n%s", got, tc.wantSub)
			}
			if HasConflictMarkers(got) != tc.wantLeft {
				t.Fatalf("HasConflictMarkers=%v, want %v:\n%s", HasConflictMarkers(got), tc.wantLeft, got)
			}
		})
	}

	if _, err := ParseConflicts("<<<<<<< feat\nunclosed\n"); err == nil {
		t.Fatal("expected error for unterminated conflict block")
	}
}

func TestGitManagerMergeRebaseAndCleanup(t *testing.T) {
	ctx := t.Context()
	tmp := t.TempDir()
	remoteDir := filepath.Join(tmp, "remote.git")
	localDir := filepath.Join(tmp, "local")

	if _, err := runGit(ctx, tmp, "init", "--bare", remoteDir); err != nil {
		t.Fatalf("git init --bare: %v", err)
	}
	if _, err := runGit(ctx, tmp, "clone", remoteDir, localDir); err != nil {
		t.Fatalf("git clone: %v", err)
	}
	for _, kv := range [][]string{
		{"user.name", "Tester"},
		{"user.email", "tester@example.com"},
		{"remote.origin.url", "https://github.com/acme/storefront.git"},
	} {
		// Keep actual remoteDir for push/fetch via insteadOf or test remote without matching slug;
		// instead let's test using acme/storefront as an additional remote or expectedSlug="" / local origin.
		if kv[0] == "remote.origin.url" {
			continue
		}
		if _, err := runGit(ctx, localDir, "config", kv[0], kv[1]); err != nil {
			t.Fatalf("git config %s: %v", kv[0], err)
		}
	}

	// Create initial commit on main.
	appFile := filepath.Join(localDir, "app.txt")
	if err := os.WriteFile(appFile, []byte("line 1\nbase\nline 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, localDir, "checkout", "-B", "main"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, localDir, "add", "app.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, localDir, "commit", "-m", "init main"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, localDir, "push", "-u", "origin", "main"); err != nil {
		t.Fatal(err)
	}

	// Create conflicting feature branch and push it.
	if _, err := runGit(ctx, localDir, "checkout", "-b", "feat/conflict"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(appFile, []byte("line 1\nfeature change\nline 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, localDir, "commit", "-am", "feat edit"); err != nil {
		t.Fatal(err)
	}
	headSHAOut, err := runGit(ctx, localDir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	headSHA := strings.TrimSpace(headSHAOut)
	if _, err := runGit(ctx, localDir, "push", "-u", "origin", "feat/conflict"); err != nil {
		t.Fatal(err)
	}

	// Advance main with a conflicting edit so local checkout stays untouched on main.
	if _, err := runGit(ctx, localDir, "checkout", "main"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(appFile, []byte("line 1\nmain change\nline 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, localDir, "commit", "-am", "main edit"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, localDir, "push", "origin", "main"); err != nil {
		t.Fatal(err)
	}

	mgr := NewGitManager()

	// Test Rebase prepare + AbortAndCleanup leaves worktree cleaned up and remote unchanged.
	rebaseSess, err := mgr.Prepare(ctx, StartOptions{
		RepoDir:  localDir,
		PRNumber: 99,
		HeadRef:  "feat/conflict",
		HeadSHA:  headSHA,
		BaseRef:  "main",
		Strategy: StrategyRebase,
	})
	if err != nil {
		t.Fatalf("Prepare rebase error: %v", err)
	}
	if rebaseSess.RemainingCount() != 1 || rebaseSess.Files[0].Path != "app.txt" {
		t.Fatalf("expected conflict on app.txt, got %+v", rebaseSess.Files)
	}
	wtRebaseDir := rebaseSess.WorktreeDir
	if err := mgr.AbortAndCleanup(ctx, rebaseSess); err != nil {
		t.Fatalf("AbortAndCleanup error: %v", err)
	}
	if _, err := os.Stat(wtRebaseDir); !os.IsNotExist(err) {
		t.Fatalf("expected aborted worktree dir removed: %s", wtRebaseDir)
	}

	// Test Merge prepare -> ChoiceBoth -> CommitAndPush -> verify remote updated & worktree cleaned.
	mergeSess, err := mgr.Prepare(ctx, StartOptions{
		RepoDir:  localDir,
		PRNumber: 99,
		HeadRef:  "feat/conflict",
		HeadSHA:  headSHA,
		BaseRef:  "main",
		Strategy: StrategyMerge,
	})
	if err != nil {
		t.Fatalf("Prepare merge error: %v", err)
	}
	if mergeSess.RemainingCount() != 1 || len(mergeSess.Files[0].Blocks) != 1 {
		t.Fatalf("expected 1 conflict block, got %+v", mergeSess.Files)
	}
	if err := mgr.ResolveFile(ctx, mergeSess, "app.txt", 0, ChoiceBoth); err != nil {
		t.Fatalf("ResolveFile ChoiceBoth error: %v", err)
	}
	if !mergeSess.AllResolved() {
		t.Fatalf("expected all files resolved after ChoiceBoth, got %+v", mergeSess.Files)
	}
	wtMergeDir := mergeSess.WorktreeDir
	pushMsg, err := mgr.CommitAndPush(ctx, mergeSess)
	if err != nil {
		t.Fatalf("CommitAndPush error: %v", err)
	}
	if !strings.Contains(pushMsg, "pushed merge resolution") {
		t.Fatalf("unexpected push message: %q", pushMsg)
	}
	if _, err := os.Stat(wtMergeDir); !os.IsNotExist(err) {
		t.Fatalf("expected worktree cleaned up after push: %s", wtMergeDir)
	}

	// Verify bare remote's feat/conflict contains both changes now.
	remoteBlob, err := runGit(ctx, remoteDir, "show", "feat/conflict:app.txt")
	if err != nil {
		t.Fatalf("git show remote feat/conflict:app.txt error: %v", err)
	}
	if !strings.Contains(remoteBlob, "feature change") || !strings.Contains(remoteBlob, "main change") || HasConflictMarkers(remoteBlob) {
		t.Fatalf("unexpected remote app.txt content:\n%s", remoteBlob)
	}

	// Ensure local main checkout was never polluted.
	localMainBytes, err := os.ReadFile(appFile)
	if err != nil || strings.Contains(string(localMainBytes), "feature change") {
		t.Fatalf("local checkout was polluted: %q err=%v", string(localMainBytes), err)
	}
}

func TestDemoManagerConflictFlow(t *testing.T) {
	ctx := t.Context()
	mgr := NewDemoManager()
	sess, err := mgr.Prepare(ctx, StartOptions{
		RepoSlug:            "acme/storefront",
		PRNumber:            13,
		HeadRef:             "order-totals",
		BaseRef:             "main",
		IsCrossRepo:         true,
		MaintainerCanModify: false,
		Strategy:            StrategyMerge,
	})
	if err != nil {
		t.Fatalf("DemoManager.Prepare error: %v", err)
	}
	if sess.RemainingCount() != 2 || !strings.Contains(sess.Notice, "maintainer_can_modify=false") {
		t.Fatalf("unexpected demo session: rem=%d notice=%q", sess.RemainingCount(), sess.Notice)
	}
	if _, err := mgr.CommitAndPush(ctx, sess); err == nil {
		t.Fatal("expected CommitAndPush to fail while files remain unresolved")
	}
	for _, f := range sess.Files {
		if err := mgr.ResolveFile(ctx, sess, f.Path, 0, ChoiceOurs); err != nil {
			t.Fatalf("ResolveFile %s error: %v", f.Path, err)
		}
	}
	wtDir := sess.WorktreeDir
	msg, err := mgr.CommitAndPush(ctx, sess)
	if err != nil || !strings.Contains(msg, "pushed merge resolution") {
		t.Fatalf("CommitAndPush unexpected: msg=%q err=%v", msg, err)
	}
	if _, err := os.Stat(wtDir); !os.IsNotExist(err) {
		t.Fatalf("expected demo temp dir removed: %s", wtDir)
	}
}
