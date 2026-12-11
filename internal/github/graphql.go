package github

import (
	"encoding/json"
	"fmt"
)

// PRListGraphQLQuery fetches repository merge policy and recent PRs with conflict and review metadata.
const PRListGraphQLQuery = `query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) {
    mergeCommitAllowed
    squashMergeAllowed
    rebaseMergeAllowed
    pullRequests(first: 30, orderBy: {field: UPDATED_AT, direction: DESC}) {
      nodes {
        number
        title
        body
        state
        isDraft
        url
        updatedAt
        mergedAt
        mergeable
        mergeStateStatus
        reviewDecision
        additions
        deletions
        changedFiles
        isCrossRepository
        maintainerCanModify
        headRepository { nameWithOwner }
        author { login }
        headRefName
        headRefOid
        baseRefName
        mergeCommit { oid }
      }
    }
  }
}`

// ParsePRListGraphQL decodes the GraphQL PR list response into PullRequest slices and merge policy.
func ParsePRListGraphQL(raw []byte) ([]PullRequest, RepoMergePolicy, error) {
	var payload struct {
		Data struct {
			Repository *struct {
				MergeCommitAllowed bool `json:"mergeCommitAllowed"`
				SquashMergeAllowed bool `json:"squashMergeAllowed"`
				RebaseMergeAllowed bool `json:"rebaseMergeAllowed"`
				PullRequests       struct {
					Nodes []struct {
						Number              int    `json:"number"`
						Title               string `json:"title"`
						Body                string `json:"body"`
						State               string `json:"state"`
						IsDraft             bool   `json:"isDraft"`
						URL                 string `json:"url"`
						UpdatedAt           string `json:"updatedAt"`
						MergedAt            string `json:"mergedAt"`
						Mergeable           string `json:"mergeable"`
						MergeStateStatus    string `json:"mergeStateStatus"`
						ReviewDecision      string `json:"reviewDecision"`
						Additions           int    `json:"additions"`
						Deletions           int    `json:"deletions"`
						ChangedFiles        int    `json:"changedFiles"`
						IsCrossRepository   bool   `json:"isCrossRepository"`
						MaintainerCanModify bool   `json:"maintainerCanModify"`
						HeadRepository      *struct {
							NameWithOwner string `json:"nameWithOwner"`
						} `json:"headRepository"`
						Author *struct {
							Login string `json:"login"`
						} `json:"author"`
						HeadRefName string `json:"headRefName"`
						HeadRefOid  string `json:"headRefOid"`
						BaseRefName string `json:"baseRefName"`
						MergeCommit *struct {
							Oid string `json:"oid"`
						} `json:"mergeCommit"`
					} `json:"nodes"`
				} `json:"pullRequests"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, RepoMergePolicy{}, fmt.Errorf("GitHub GraphQL response isn't JSON: %w", err)
	}
	if payload.Data.Repository == nil {
		return nil, RepoMergePolicy{}, fmt.Errorf("repository not found in GraphQL response")
	}

	repo := payload.Data.Repository
	policy := RepoMergePolicy{
		MergeCommitAllowed: repo.MergeCommitAllowed,
		SquashMergeAllowed: repo.SquashMergeAllowed,
		RebaseMergeAllowed: repo.RebaseMergeAllowed,
	}

	prs := make([]PullRequest, 0, len(repo.PullRequests.Nodes))
	for _, n := range repo.PullRequests.Nodes {
		state := "open"
		merged := n.State == "MERGED" || n.MergedAt != ""
		if n.State == "CLOSED" || n.State == "MERGED" {
			state = "closed"
		}
		author := ""
		if n.Author != nil {
			author = n.Author.Login
		}
		mergeSHA := ""
		if n.MergeCommit != nil {
			mergeSHA = n.MergeCommit.Oid
		}
		headRepo := ""
		if n.HeadRepository != nil {
			headRepo = n.HeadRepository.NameWithOwner
		}
		prs = append(prs, PullRequest{
			Number:              n.Number,
			Title:               n.Title,
			Body:                n.Body,
			State:               state,
			Draft:               n.IsDraft,
			Merged:              merged,
			Author:              author,
			HeadRef:             n.HeadRefName,
			HeadSHA:             n.HeadRefOid,
			HeadRepo:            headRepo,
			BaseRef:             n.BaseRefName,
			MergedAt:            n.MergedAt,
			MergeCommitSHA:      mergeSHA,
			Mergeable:           n.Mergeable,
			MergeStateStatus:    n.MergeStateStatus,
			ReviewDecision:      n.ReviewDecision,
			Additions:           n.Additions,
			Deletions:           n.Deletions,
			ChangedFiles:        n.ChangedFiles,
			IsCrossRepo:         n.IsCrossRepository,
			MaintainerCanModify: n.MaintainerCanModify,
			URL:                 n.URL,
			UpdatedAt:           n.UpdatedAt,
		})
	}
	return prs, policy, nil
}

// ParsePRFiles decodes changed files and patches from repos/{owner}/{repo}/pulls/{num}/files.
func ParsePRFiles(raw []byte) ([]PRFile, error) {
	var payload []struct {
		Filename         string `json:"filename"`
		PreviousFilename string `json:"previous_filename"`
		Status           string `json:"status"`
		Additions        int    `json:"additions"`
		Deletions        int    `json:"deletions"`
		Changes          int    `json:"changes"`
		Patch            string `json:"patch"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("GitHub PR files response isn't JSON: %w", err)
	}
	files := make([]PRFile, 0, len(payload))
	for _, f := range payload {
		files = append(files, PRFile{
			Filename:         f.Filename,
			PreviousFilename: f.PreviousFilename,
			Status:           f.Status,
			Additions:        f.Additions,
			Deletions:        f.Deletions,
			Changes:          f.Changes,
			Patch:            f.Patch,
		})
	}
	return files, nil
}

// PRReviewThreadsGraphQLQuery fetches review threads and resolution state for one pull request.
const PRReviewThreadsGraphQLQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      reviewThreads(first: 100) {
        nodes {
          id
          isResolved
          path
          line
          originalLine
          diffSide
          startLine
          originalStartLine
          startDiffSide
          comments(first: 20) {
            nodes {
              databaseId
              body
              createdAt
              author { login }
            }
          }
        }
      }
    }
  }
}`

// ResolveReviewThreadMutation marks a PR review thread as resolved.
const ResolveReviewThreadMutation = `mutation($threadId: ID!) {
  resolveReviewThread(input: {threadId: $threadId}) {
    thread { id isResolved }
  }
}`

// UnresolveReviewThreadMutation reopens a resolved PR review thread.
const UnresolveReviewThreadMutation = `mutation($threadId: ID!) {
  unresolveReviewThread(input: {threadId: $threadId}) {
    thread { id isResolved }
  }
}`

// ParsePRReviewThreads decodes GraphQL reviewThreads into PRComment entries carrying ThreadID and Resolved.
func ParsePRReviewThreads(raw []byte) ([]PRComment, error) {
	var payload struct {
		Data struct {
			Repository *struct {
				PullRequest *struct {
					ReviewThreads struct {
						Nodes []struct {
							ID                string `json:"id"`
							IsResolved        bool   `json:"isResolved"`
							Path              string `json:"path"`
							Line              int    `json:"line"`
							OriginalLine      int    `json:"originalLine"`
							DiffSide          string `json:"diffSide"`
							StartLine         int    `json:"startLine"`
							OriginalStartLine int    `json:"originalStartLine"`
							StartDiffSide     string `json:"startDiffSide"`
							Comments          struct {
								Nodes []struct {
									DatabaseID int64  `json:"databaseId"`
									Body       string `json:"body"`
									CreatedAt  string `json:"createdAt"`
									Author     *struct {
										Login string `json:"login"`
									} `json:"author"`
								} `json:"nodes"`
							} `json:"comments"`
						} `json:"nodes"`
					} `json:"reviewThreads"`
				} `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("GitHub GraphQL reviewThreads response isn't JSON: %w", err)
	}
	if payload.Data.Repository == nil || payload.Data.Repository.PullRequest == nil {
		return nil, nil
	}
	var out []PRComment
	for _, th := range payload.Data.Repository.PullRequest.ReviewThreads.Nodes {
		line := th.Line
		if line == 0 {
			line = th.OriginalLine
		}
		side := th.DiffSide
		if side == "" {
			side = "RIGHT"
		}
		startLine := th.StartLine
		if startLine == 0 {
			startLine = th.OriginalStartLine
		}
		startSide := th.StartDiffSide
		if startLine > 0 && startSide == "" {
			startSide = side
		}
		for _, c := range th.Comments.Nodes {
			author := ""
			if c.Author != nil {
				author = c.Author.Login
			}
			out = append(out, PRComment{
				ID:        c.DatabaseID,
				ThreadID:  th.ID,
				Resolved:  th.IsResolved,
				Path:      th.Path,
				Side:      side,
				Line:      line,
				StartSide: startSide,
				StartLine: startLine,
				Author:    author,
				Body:      c.Body,
				CreatedAt: c.CreatedAt,
			})
		}
	}
	return out, nil
}
