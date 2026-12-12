package app

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/x3x5g63/gh-ship/internal/github"
)

func (c *Controller) applyPullRequests(prs []github.PullRequest) {
	c.AllPRs = prs
	c.LastUpdated = time.Now()
	c.rebuild()
}

func (c *Controller) allMergedRuns() []github.Run {
	runs := slices.Clone(c.listRuns)
	seen := make(map[int64]struct{}, len(runs))
	for _, r := range runs {
		seen[r.ID] = struct{}{}
	}
	for _, r := range c.extraRuns {
		if _, ok := seen[r.ID]; !ok {
			seen[r.ID] = struct{}{}
			runs = append(runs, r)
		}
	}
	for _, list := range c.prExtraRuns {
		for _, r := range list {
			if _, ok := seen[r.ID]; !ok {
				seen[r.ID] = struct{}{}
				runs = append(runs, r)
			}
		}
	}
	return runs
}

func (c *Controller) rebuildPRs(runs []github.Run) {
	pipelines := github.AssemblePRPipelines(c.AllPRs, runs, time.Now(), PostMergeGrace)
	c.AllPRPipelines = pipelines

	// Auto-handoff when selected PR transitions from open -> merged.
	for _, p := range c.AllPRPipelines {
		num := p.PR.Number
		if wasMerged, seen := c.prevPRMerged[num]; seen && !wasMerged && p.PR.Merged {
			if num == c.SelectedPR && c.View == ViewPRs {
				c.PRStage = github.StagePostMerge
				c.prStagePinned = false
				c.clearJob()
			}
		}
		c.prevPRMerged[num] = p.PR.Merged
	}
}

func prIsActive(p github.PRPipeline) bool {
	if p.WaitingPostMerge {
		return true
	}
	if p.HasChecks && github.IsActive(p.Checks.State) {
		return true
	}
	if p.HasPostMerge && github.IsActive(p.PostMerge.State) {
		return true
	}
	return false
}

func (c *Controller) filterPRs() {
	c.PRPipelines = c.PRPipelines[:0]
	for _, p := range c.AllPRPipelines {
		if c.PROpenOnly {
			activePost := p.PR.Merged && ((p.HasPostMerge && github.IsActive(p.PostMerge.State)) || p.WaitingPostMerge)
			if p.PR.State == "closed" && !activePost {
				continue
			}
		}
		if c.PRMineOnly && c.CurrentUser != "" && p.PR.Author != c.CurrentUser {
			continue
		}
		if c.PRRunningOnly && !prIsActive(p) && p.PR.Number != c.SelectedPR {
			continue
		}
		c.PRPipelines = append(c.PRPipelines, p)
	}

	sel := c.SelectedPR
	if c.wantPR > 0 {
		for _, p := range c.PRPipelines {
			if p.PR.Number == c.wantPR {
				sel = p.PR.Number
				c.wantPR = 0
				break
			}
		}
	}

	found := false
	for _, p := range c.PRPipelines {
		if p.PR.Number == sel {
			found = true
			break
		}
	}
	if !found {
		if len(c.PRPipelines) > 0 {
			sel = c.PRPipelines[0].PR.Number
		} else {
			sel = 0
		}
	}
	if sel != c.SelectedPR {
		c.SelectedPR = sel
		c.prStagePinned = false
		c.pickDefaultPRStage()
		c.clearJob()
	} else if !c.prStagePinned {
		c.pickDefaultPRStage()
	}
}

func (c *Controller) pickDefaultPRStage() {
	p, ok := c.SelectedPRPipeline()
	if !ok {
		c.PRStage = github.StageChecks
		return
	}
	if p.PR.Merged && (p.HasPostMerge || p.WaitingPostMerge) {
		c.PRStage = github.StagePostMerge
		return
	}
	c.PRStage = github.StageChecks
}

// SelectedPRIndex returns the index of SelectedPR in PRPipelines, or -1 if absent.
func (c *Controller) SelectedPRIndex() int {
	for i, p := range c.PRPipelines {
		if p.PR.Number == c.SelectedPR {
			return i
		}
	}
	return -1
}

// SelectedPRPipeline returns the currently selected PRPipeline.
func (c *Controller) SelectedPRPipeline() (github.PRPipeline, bool) {
	idx := c.SelectedPRIndex()
	if idx < 0 {
		return github.PRPipeline{}, false
	}
	return c.PRPipelines[idx], true
}

// PRActiveCount returns how many PRs currently have active checks or post-merge tracking.
func (c *Controller) PRActiveCount() int {
	n := 0
	for _, p := range c.AllPRPipelines {
		if prIsActive(p) {
			n++
		}
	}
	return n
}

// HasWaitingPostMerge reports whether any PR is inside the post-merge dispatch grace window.
func (c *Controller) HasWaitingPostMerge() bool {
	for _, p := range c.AllPRPipelines {
		if p.WaitingPostMerge {
			return true
		}
	}
	return false
}

func shaMatches(full, candidate string) bool {
	if full == "" || candidate == "" {
		return false
	}
	if strings.EqualFold(full, candidate) {
		return true
	}
	return len(candidate) >= 7 && strings.HasPrefix(strings.ToLower(full), strings.ToLower(candidate))
}

// LinkedPRForBuild returns the PR pipeline and stage matching build's commit SHA, if any.
func (c *Controller) LinkedPRForBuild(build github.Build) (github.PRPipeline, string, bool) {
	if !build.IsBuild {
		return github.PRPipeline{}, "", false
	}
	sha := build.FullSHA
	if sha == "" {
		sha = build.SHA
	}
	if sha == "" {
		return github.PRPipeline{}, "", false
	}
	for _, p := range c.AllPRPipelines {
		if p.PR.MergeCommitSHA != "" && shaMatches(p.PR.MergeCommitSHA, sha) &&
			(build.Event == "push" || !shaMatches(p.PR.HeadSHA, sha)) {
			return p, github.StagePostMerge, true
		}
	}
	for _, p := range c.AllPRPipelines {
		if shaMatches(p.PR.HeadSHA, sha) {
			return p, github.StageChecks, true
		}
	}
	return github.PRPipeline{}, "", false
}

// JumpToRunsForCommit switches to ViewRuns and focuses the build for the given commit SHA.
func (c *Controller) JumpToRunsForCommit(targetSHA string) tea.Cmd {
	c.View = ViewRuns
	if targetSHA != "" {
		matchedKey := ""
		var matchedBuild github.Build
		for _, b := range c.AllBuilds {
			if shaMatches(b.FullSHA, targetSHA) {
				matchedKey = b.Key
				matchedBuild = b
				break
			}
		}
		if matchedKey != "" {
			if c.BranchFilter != "" && matchedBuild.Branch != c.BranchFilter {
				c.BranchFilter = ""
			}
			if c.RunningOnly && !github.IsActive(matchedBuild.State) {
				c.RunningOnly = false
			}
			if !c.ShowSkipped && matchedBuild.State == "skipped" {
				c.ShowSkipped = true
			}
			c.SelectedKey = matchedKey
			c.wantCommit = ""
		} else {
			c.wantCommit = strings.ToLower(targetSHA)
			c.commitFetched = ""
			c.BranchFilter = ""
			c.RunningOnly = false
		}
	}
	c.filterBuilds()
	c.clearJob()
	c.rebuildJobs()
	return tea.Batch(c.fetchCommit(), c.fetchJobs())
}

// JumpToRunsForPRStage switches to ViewRuns and focuses the commit run for the selected PR stage.
func (c *Controller) JumpToRunsForPRStage(stage string) tea.Cmd {
	if stage != github.StageChecks && stage != github.StagePostMerge {
		stage = c.PRStage
	}
	var targetSHA string
	if p, ok := c.SelectedPRPipeline(); ok {
		if stage == github.StagePostMerge && p.PR.MergeCommitSHA != "" {
			targetSHA = p.PR.MergeCommitSHA
		} else if p.PR.HeadSHA != "" {
			targetSHA = p.PR.HeadSHA
		}
	}
	return c.JumpToRunsForCommit(targetSHA)
}

// JumpToPRFromRun switches to ViewPRs and focuses the PR linked to the selected run, if any.
func (c *Controller) JumpToPRFromRun() tea.Cmd {
	b, hasBuild := c.SelectedBuild()
	c.View = ViewPRs
	if hasBuild {
		if p, stage, linked := c.LinkedPRForBuild(b); linked {
			if c.PROpenOnly {
				activePost := p.PR.Merged && ((p.HasPostMerge && github.IsActive(p.PostMerge.State)) || p.WaitingPostMerge)
				if p.PR.State == "closed" && !activePost {
					c.PROpenOnly = false
				}
			}
			if c.PRMineOnly && c.CurrentUser != "" && p.PR.Author != c.CurrentUser {
				c.PRMineOnly = false
			}
			if c.PRRunningOnly && !prIsActive(p) {
				c.PRRunningOnly = false
			}
			c.SelectedPR = p.PR.Number
			c.PRStage = stage
			c.prStagePinned = true
		}
	}
	c.filterPRs()
	c.clearJob()
	return tea.Batch(c.fetchPRMissingRuns(), c.fetchSelectedPRFiles())
}

// ToggleView switches between ViewPRs and ViewRuns, preserving PR/Run context when linked.
func (c *Controller) ToggleView() tea.Cmd {
	if c.View == ViewPRs {
		return c.JumpToRunsForPRStage("")
	}
	return c.JumpToPRFromRun()
}

// SelectPR selects a pull request by number and loads its stage runs and changed files.
func (c *Controller) SelectPR(number int) tea.Cmd {
	if number == c.SelectedPR {
		return nil
	}
	found := false
	for _, p := range c.AllPRPipelines {
		if p.PR.Number == number {
			found = true
			break
		}
	}
	if !found {
		return nil
	}
	c.SelectedPR = number
	c.prStagePinned = false
	c.pickDefaultPRStage()
	c.clearJob()
	return tea.Batch(c.fetchPRMissingRuns(), c.fetchSelectedPRFiles())
}

// MovePR moves the selected PR by delta.
func (c *Controller) MovePR(delta int) tea.Cmd {
	if len(c.PRPipelines) == 0 {
		return nil
	}
	idx := clampInt(c.SelectedPRIndex()+delta, 0, len(c.PRPipelines)-1)
	return c.SelectPR(c.PRPipelines[idx].PR.Number)
}

// SelectPRStage switches the active PR stage between PR Checks and Post-Merge.
func (c *Controller) SelectPRStage(stage string) tea.Cmd {
	if stage != github.StageChecks && stage != github.StagePostMerge {
		return nil
	}
	c.prStagePinned = true
	if c.PRStage == stage {
		return nil
	}
	c.PRStage = stage
	c.clearJob()
	return c.fetchPRMissingRuns()
}

// TogglePRStage flips between PR Checks and Post-Merge stages.
func (c *Controller) TogglePRStage() tea.Cmd {
	if c.PRStage == github.StageChecks {
		return c.SelectPRStage(github.StagePostMerge)
	}
	return c.SelectPRStage(github.StageChecks)
}

// TogglePROpen toggles filtering to open (or actively deploying) PRs.
func (c *Controller) TogglePROpen() tea.Cmd {
	c.PROpenOnly = !c.PROpenOnly
	c.filterPRs()
	return tea.Batch(c.fetchPRMissingRuns(), c.fetchSelectedPRFiles())
}

// TogglePRMine toggles filtering to PRs authored by the authenticated user.
func (c *Controller) TogglePRMine() tea.Cmd {
	c.PRMineOnly = !c.PRMineOnly
	var cmd tea.Cmd
	if c.PRMineOnly && !c.userFetched {
		cmd = c.fetchCurrentUser()
	}
	c.filterPRs()
	return tea.Batch(cmd, c.fetchPRMissingRuns(), c.fetchSelectedPRFiles())
}

// TogglePRRunning toggles filtering to active PRs only.
func (c *Controller) TogglePRRunning() tea.Cmd {
	c.PRRunningOnly = !c.PRRunningOnly
	if c.PRRunningOnly {
		if p, ok := c.SelectedPRPipeline(); !ok || !prIsActive(p) {
			c.SelectedPR = 0
		}
	}
	c.filterPRs()
	return tea.Batch(c.fetchPRMissingRuns(), c.fetchSelectedPRFiles())
}

func (c *Controller) fetchPullRequests() tea.Cmd {
	if c.fetchingPRs || c.Repo == "" {
		return nil
	}
	c.fetchingPRs = true
	repo := c.Repo
	owner, name, hasSlash := strings.Cut(repo, "/")
	restPath := fmt.Sprintf("repos/%s/pulls?state=all&sort=updated&direction=desc&per_page=30", repo)
	etag, cachedBody := c.cachedFor(restPath)
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if hasSlash {
			gqlResp, gqlErr := c.client.GraphQL(ctx, github.PRListGraphQLQuery, map[string]any{
				"owner": owner,
				"name":  name,
			})
			if gqlErr == nil {
				if prs, policy, parseErr := github.ParsePRListGraphQL(gqlResp.Body); parseErr == nil {
					return prsMsg{repo: repo, prs: prs, policy: policy, hasPolicy: true}
				}
			}
		}

		resp, err := c.client.Get(ctx, restPath, etag)
		if err != nil {
			return prsMsg{repo: repo, path: restPath, err: err}
		}
		body := resp.Body
		if resp.NotModified {
			body = cachedBody
		}
		prs, parseErr := github.ParsePullRequests(body)
		if parseErr != nil {
			return prsMsg{repo: repo, path: restPath, err: parseErr}
		}
		return prsMsg{repo: repo, path: restPath, resp: resp, prs: prs}
	}
}

// ConsumeToast returns and clears any pending one-shot status toast emitted by controller mutations.
func (c *Controller) ConsumeToast() string {
	msg := c.pendingToast
	c.pendingToast = ""
	return msg
}

// PRFiles returns cached changed files for prNum if matching its current head SHA.
func (c *Controller) PRFiles(prNum int) ([]github.PRFile, bool) {
	cached, ok := c.prFiles[prNum]
	if !ok {
		return nil, false
	}
	for _, p := range c.AllPRs {
		if p.Number == prNum && p.HeadSHA != "" && cached.headSHA != p.HeadSHA {
			return nil, false
		}
	}
	return cached.files, true
}

// PRComments returns cached inline diff comments for prNum.
func (c *Controller) PRComments(prNum int) []github.PRComment {
	return c.prComments[prNum]
}

// PRDetail returns cached PR detail (timeline, commits, sidebar metadata, viewed files) for prNum.
func (c *Controller) PRDetail(prNum int) (github.PRDetail, bool) {
	cached, ok := c.prDetails[prNum]
	if !ok || cached.detail.Number != prNum {
		return github.PRDetail{}, false
	}
	return cached.detail, true
}

func (c *Controller) prDetailMeta(prNum int) (updatedAt, headSHA string) {
	for _, p := range c.AllPRs {
		if p.Number == prNum {
			return p.UpdatedAt, p.HeadSHA
		}
	}
	return "", ""
}

func (c *Controller) prDetailIsFresh(prNum int) bool {
	cached, ok := c.prDetails[prNum]
	if !ok {
		return false
	}
	updatedAt, headSHA := c.prDetailMeta(prNum)
	return cached.updatedAt == updatedAt && cached.headSHA == headSHA
}

// FetchPRDetail loads full PR timeline, commits, and sidebar metadata unless fresh in cache.
func (c *Controller) FetchPRDetail(prNum int) tea.Cmd {
	if c.Repo == "" || prNum <= 0 {
		return nil
	}
	if c.prDetailIsFresh(prNum) {
		return nil
	}
	owner, name, hasSlash := strings.Cut(c.Repo, "/")
	if !hasSlash {
		return nil
	}
	updatedAt, headSHA := c.prDetailMeta(prNum)
	loadKey := fmt.Sprintf("%d@%s@%s", prNum, updatedAt, headSHA)
	if c.PRDetailLoading && c.prDetailLoadingKey == loadKey {
		return nil
	}
	c.PRDetailLoading = true
	c.prDetailLoadingKey = loadKey
	c.PRDetailError = ""
	repo := c.Repo
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		resp, err := c.client.GraphQL(ctx, github.PRDetailGraphQLQuery, map[string]any{
			"owner":  owner,
			"name":   name,
			"number": prNum,
		})
		if err != nil {
			return prDetailMsg{repo: repo, prNum: prNum, updatedAt: updatedAt, headSHA: headSHA, err: err}
		}
		detail, parseErr := github.ParsePRDetailGraphQL(resp.Body)
		if parseErr != nil {
			return prDetailMsg{repo: repo, prNum: prNum, updatedAt: updatedAt, headSHA: headSHA, err: parseErr}
		}
		return prDetailMsg{repo: repo, prNum: prNum, updatedAt: updatedAt, headSHA: headSHA, detail: detail}
	}
}

func (c *Controller) fetchSelectedPRFiles() tea.Cmd {
	if c.View != ViewPRs || c.SelectedPR <= 0 {
		return nil
	}
	return tea.Batch(c.FetchPRFiles(c.SelectedPR), c.FetchPRDetail(c.SelectedPR))
}

// FetchPRFiles loads changed files and inline comments for prNum unless already cached.
func (c *Controller) FetchPRFiles(prNum int) tea.Cmd {
	if c.Repo == "" || prNum <= 0 {
		return nil
	}
	var cmds []tea.Cmd
	if c.prComments[prNum] == nil {
		cmds = append(cmds, c.fetchPRComments(prNum))
	}
	if _, ok := c.PRFiles(prNum); ok {
		return tea.Batch(cmds...)
	}
	headSHA := ""
	for _, p := range c.AllPRs {
		if p.Number == prNum {
			headSHA = p.HeadSHA
			break
		}
	}
	loadKey := fmt.Sprintf("%d@%s", prNum, headSHA)
	if c.PRFilesLoading && c.prFilesLoadingKey == loadKey {
		return tea.Batch(cmds...)
	}
	c.PRFilesLoading = true
	c.prFilesLoadingKey = loadKey
	c.PRFilesError = ""
	repo := c.Repo
	path := fmt.Sprintf("repos/%s/pulls/%d/files?per_page=100", repo, prNum)
	c.inFlight++
	cmds = append(cmds, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		resp, err := c.client.Get(ctx, path, "")
		if err != nil {
			return prFilesMsg{repo: repo, prNum: prNum, headSHA: headSHA, err: err}
		}
		files, parseErr := github.ParsePRFiles(resp.Body)
		if parseErr != nil {
			return prFilesMsg{repo: repo, prNum: prNum, headSHA: headSHA, err: parseErr}
		}
		return prFilesMsg{repo: repo, prNum: prNum, headSHA: headSHA, files: files}
	})
	return tea.Batch(cmds...)
}

func (c *Controller) fetchPRComments(prNum int) tea.Cmd {
	if c.Repo == "" || prNum <= 0 {
		return nil
	}
	repo := c.Repo
	path := fmt.Sprintf("repos/%s/pulls/%d/comments?per_page=100", repo, prNum)
	owner, name, _ := strings.Cut(repo, "/")
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		var restComments []github.PRComment
		if resp, err := c.client.Get(ctx, path, ""); err == nil {
			if parsed, parseErr := github.ParsePRComments(resp.Body); parseErr == nil {
				restComments = parsed
			}
		}

		var threadComments []github.PRComment
		if owner != "" && name != "" {
			if gqlResp, err := c.client.GraphQL(ctx, github.PRReviewThreadsGraphQLQuery, map[string]any{
				"owner":  owner,
				"name":   name,
				"number": prNum,
			}); err == nil {
				if parsed, parseErr := github.ParsePRReviewThreads(gqlResp.Body); parseErr == nil {
					threadComments = parsed
				}
			}
		}
		merged := github.MergeCommentThreads(restComments, threadComments)
		return prCommentsMsg{repo: repo, prNum: prNum, comments: merged}
	}
}

// ToggleResolveReviewThread marks a GraphQL PR review thread resolved or unresolved.
func (c *Controller) ToggleResolveReviewThread(prNum int, threadID string, resolve bool) tea.Cmd {
	if c.Repo == "" || prNum <= 0 || threadID == "" || c.PRMutating {
		return nil
	}
	c.PRMutating = true
	repo := c.Repo
	query := github.ResolveReviewThreadMutation
	toast := "resolved comment thread"
	if !resolve {
		query = github.UnresolveReviewThreadMutation
		toast = "reopened comment thread"
	}
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, err := c.client.GraphQL(ctx, query, map[string]any{"threadId": threadID})
		return prThreadToggledMsg{
			repo:     repo,
			prNum:    prNum,
			threadID: threadID,
			resolved: resolve,
			toast:    toast,
			err:      err,
		}
	}
}

func commentAPIPayload(c github.PRComment) map[string]any {
	side := c.Side
	if side == "" {
		side = "RIGHT"
	}
	item := map[string]any{
		"path": c.Path,
		"side": side,
		"line": c.Line,
		"body": c.Body,
	}
	if c.StartLine > 0 && c.StartLine != c.Line {
		startSide := c.StartSide
		if startSide == "" {
			startSide = side
		}
		item["start_line"] = c.StartLine
		item["start_side"] = startSide
	}
	return item
}

// SubmitReview posts an APPROVE, REQUEST_CHANGES, or COMMENT review (with optional inline comments) on prNum.
func (c *Controller) SubmitReview(prNum int, event, body string, inline []github.PRComment) tea.Cmd {
	if c.Repo == "" || prNum <= 0 || c.PRMutating {
		return nil
	}
	c.PRMutating = true
	repo := c.Repo
	path := fmt.Sprintf("repos/%s/pulls/%d/reviews", repo, prNum)
	payload := map[string]any{"event": event}
	if strings.TrimSpace(body) != "" {
		payload["body"] = strings.TrimSpace(body)
	}
	if len(inline) > 0 {
		items := make([]map[string]any, 0, len(inline))
		for _, ic := range inline {
			items = append(items, commentAPIPayload(ic))
		}
		payload["comments"] = items
	}
	toast := fmt.Sprintf("submitted %s on PR #%d", strings.ToLower(strings.ReplaceAll(event, "_", " ")), prNum)
	if len(inline) > 0 {
		toast += fmt.Sprintf(" (%d inline)", len(inline))
	}
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, err := c.client.Post(ctx, path, payload)
		return prMutationMsg{
			repo:            repo,
			prNum:           prNum,
			toast:           toast,
			clearDrafts:     true,
			refreshComments: len(inline) > 0,
			refreshDetail:   true,
			err:             err,
		}
	}
}

// PostInlineComment immediately posts a single-line or multi-line inline diff comment on prNum.
func (c *Controller) PostInlineComment(prNum int, commitID string, comment github.PRComment) tea.Cmd {
	if c.Repo == "" || prNum <= 0 || c.PRMutating || strings.TrimSpace(comment.Body) == "" {
		return nil
	}
	c.PRMutating = true
	repo := c.Repo
	path := fmt.Sprintf("repos/%s/pulls/%d/comments", repo, prNum)
	payload := commentAPIPayload(comment)
	if commitID != "" {
		payload["commit_id"] = commitID
	}
	toast := fmt.Sprintf("commented on %s:%d", comment.Path, comment.Line)
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, err := c.client.Post(ctx, path, payload)
		return prMutationMsg{
			repo:            repo,
			prNum:           prNum,
			toast:           toast,
			refreshComments: true,
			refreshDetail:   true,
			err:             err,
		}
	}
}

// PostConversationComment posts a top-level PR Conversation comment via the GitHub Issues Comments API.
func (c *Controller) PostConversationComment(prNum int, body string) tea.Cmd {
	if c.Repo == "" || prNum <= 0 || c.PRMutating || strings.TrimSpace(body) == "" {
		return nil
	}
	c.PRMutating = true
	repo := c.Repo
	path := fmt.Sprintf("repos/%s/issues/%d/comments", repo, prNum)
	payload := map[string]any{"body": strings.TrimSpace(body)}
	toast := fmt.Sprintf("posted comment on PR #%d", prNum)
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, err := c.client.Post(ctx, path, payload)
		return prMutationMsg{
			repo:          repo,
			prNum:         prNum,
			toast:         toast,
			refreshDetail: true,
			err:           err,
		}
	}
}

func (c *Controller) resolvePRNodeID(ctx context.Context, owner, name string, prNum int, cached string) (string, error) {
	if cached != "" {
		return cached, nil
	}
	detResp, err := c.client.GraphQL(ctx, github.PRDetailGraphQLQuery, map[string]any{
		"owner":  owner,
		"name":   name,
		"number": prNum,
	})
	if err != nil {
		return "", err
	}
	parsed, err := github.ParsePRDetailGraphQL(detResp.Body)
	if err != nil {
		return "", err
	}
	if parsed.NodeID == "" {
		return "", fmt.Errorf("missing GraphQL node id for PR #%d", prNum)
	}
	return parsed.NodeID, nil
}

// ToggleDraftState converts an open PR between Draft and Ready for Review via GraphQL.
func (c *Controller) ToggleDraftState(prNum int, toDraft bool) tea.Cmd {
	if c.Repo == "" || prNum <= 0 || c.PRMutating {
		return nil
	}
	owner, name, hasSlash := strings.Cut(c.Repo, "/")
	if !hasSlash {
		return nil
	}
	nodeID := ""
	if d, ok := c.PRDetail(prNum); ok {
		nodeID = d.NodeID
	}
	c.PRMutating = true
	repo := c.Repo
	query := github.MarkPullRequestReadyForReviewMutation
	toast := fmt.Sprintf("marked PR #%d ready for review", prNum)
	if toDraft {
		query = github.ConvertPullRequestToDraftMutation
		toast = fmt.Sprintf("converted PR #%d to draft", prNum)
	}
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		id, idErr := c.resolvePRNodeID(ctx, owner, name, prNum, nodeID)
		if idErr != nil {
			return prMutationMsg{repo: repo, prNum: prNum, err: idErr}
		}
		_, err := c.client.GraphQL(ctx, query, map[string]any{"pullRequestId": id})
		return prMutationMsg{
			repo:          repo,
			prNum:         prNum,
			toast:         toast,
			refreshDetail: true,
			err:           err,
		}
	}
}

// ReplyToReviewThread posts a reply to an existing GraphQL PR review thread.
func (c *Controller) ReplyToReviewThread(prNum int, threadID, body string) tea.Cmd {
	if c.Repo == "" || prNum <= 0 || threadID == "" || c.PRMutating || strings.TrimSpace(body) == "" {
		return nil
	}
	c.PRMutating = true
	repo := c.Repo
	toast := "replied to review thread"
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, err := c.client.GraphQL(ctx, github.AddPullRequestReviewThreadReplyMutation, map[string]any{
			"threadId": threadID,
			"body":     strings.TrimSpace(body),
		})
		return prMutationMsg{
			repo:            repo,
			prNum:           prNum,
			toast:           toast,
			refreshComments: true,
			refreshDetail:   true,
			err:             err,
		}
	}
}

// ToggleFileViewed marks or unmarks a changed file as viewed on GitHub via GraphQL.
func (c *Controller) ToggleFileViewed(prNum int, filePath string, viewed bool) tea.Cmd {
	if c.Repo == "" || prNum <= 0 || filePath == "" || c.PRMutating {
		return nil
	}
	owner, name, hasSlash := strings.Cut(c.Repo, "/")
	if !hasSlash {
		return nil
	}
	nodeID := ""
	if d, ok := c.PRDetail(prNum); ok {
		nodeID = d.NodeID
	}
	c.PRMutating = true
	repo := c.Repo
	query := github.MarkFileAsViewedMutation
	toast := fmt.Sprintf("marked %s viewed", path.Base(filePath))
	if !viewed {
		query = github.UnmarkFileAsViewedMutation
		toast = fmt.Sprintf("marked %s unviewed", path.Base(filePath))
	}
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		id, idErr := c.resolvePRNodeID(ctx, owner, name, prNum, nodeID)
		if idErr != nil {
			return prFileViewedMsg{repo: repo, prNum: prNum, path: filePath, viewed: viewed, err: idErr}
		}
		_, err := c.client.GraphQL(ctx, query, map[string]any{
			"pullRequestId": id,
			"path":          filePath,
		})
		return prFileViewedMsg{
			repo:   repo,
			prNum:  prNum,
			path:   filePath,
			viewed: viewed,
			toast:  toast,
			err:    err,
		}
	}
}

// LatestBranchBuild returns the newest non-PR build on branch (e.g. a PR's target base branch).
func (c *Controller) LatestBranchBuild(branch string) (github.Build, bool) {
	if branch == "" {
		return github.Build{}, false
	}
	var best github.Build
	found := false
	for _, b := range c.AllBuilds {
		if !b.IsBuild || b.Branch != branch || b.State == "skipped" {
			continue
		}
		if b.Event == "pull_request" || b.Event == "pull_request_target" {
			continue
		}
		if !found || github.Ms(b.StartedAt) > github.Ms(best.StartedAt) {
			best = b
			found = true
		}
	}
	return best, found
}

// UpdatePRBranch merges the latest base branch into prNum on GitHub via PUT .../update-branch.
func (c *Controller) UpdatePRBranch(prNum int, headSHA string) tea.Cmd {
	if c.Repo == "" || prNum <= 0 || c.PRMutating {
		return nil
	}
	c.PRMutating = true
	repo := c.Repo
	path := fmt.Sprintf("repos/%s/pulls/%d/update-branch", repo, prNum)
	var payload any
	if headSHA != "" {
		payload = map[string]any{"expected_head_sha": headSHA}
	}
	toast := fmt.Sprintf("updated PR #%d branch from base — refreshing checks", prNum)
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, err := c.client.Put(ctx, path, payload)
		return prMutationMsg{repo: repo, prNum: prNum, toast: toast, refreshDetail: true, err: err}
	}
}

// MergePR merges prNum using the chosen method ("squash", "merge", or "rebase").
func (c *Controller) MergePR(prNum int, method, commitTitle string) tea.Cmd {
	if c.Repo == "" || prNum <= 0 || c.PRMutating {
		return nil
	}
	c.PRMutating = true
	repo := c.Repo
	path := fmt.Sprintf("repos/%s/pulls/%d/merge", repo, prNum)
	payload := map[string]any{"merge_method": method}
	if strings.TrimSpace(commitTitle) != "" {
		payload["commit_title"] = strings.TrimSpace(commitTitle)
	}
	toast := fmt.Sprintf("PR #%d merged (%s) — tracking post-merge", prNum, method)
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		_, err := c.client.Put(ctx, path, payload)
		return prMutationMsg{repo: repo, prNum: prNum, toast: toast, merged: true, refreshDetail: true, err: err}
	}
}

func (c *Controller) fetchCurrentUser() tea.Cmd {
	if c.userFetched {
		return nil
	}
	c.userFetched = true
	c.inFlight++
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		resp, err := c.client.Get(ctx, "user", "")
		if err != nil {
			return currentUserMsg{}
		}
		return currentUserMsg{login: github.ParseUserLogin(resp.Body)}
	}
}

func (c *Controller) fetchPRMissingRuns() tea.Cmd {
	if c.View != ViewPRs || c.Repo == "" {
		return nil
	}
	p, ok := c.SelectedPRPipeline()
	if !ok {
		return nil
	}
	var cmds []tea.Cmd
	fetchSHA := func(sha string) {
		if sha == "" || c.prShaFetched[sha] {
			return
		}
		c.prShaFetched[sha] = true
		repo := c.Repo
		path := fmt.Sprintf("repos/%s/actions/runs?per_page=100&head_sha=%s", repo, sha)
		etag, cachedBody := c.cachedFor(path)
		c.inFlight++
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			resp, err := c.client.Get(ctx, path, etag)
			if err != nil {
				return prShaRunsMsg{repo: repo, sha: sha, path: path, err: err}
			}
			body := resp.Body
			if resp.NotModified {
				body = cachedBody
			}
			runs, parseErr := github.ParseRuns(body)
			if parseErr != nil {
				return prShaRunsMsg{repo: repo, sha: sha, path: path, err: parseErr}
			}
			return prShaRunsMsg{repo: repo, sha: sha, path: path, resp: resp, runs: runs}
		})
	}
	if !p.HasChecks {
		fetchSHA(p.PR.HeadSHA)
	}
	if p.PR.Merged && !p.HasPostMerge && !p.WaitingPostMerge {
		fetchSHA(p.PR.MergeCommitSHA)
	}
	return tea.Batch(cmds...)
}
