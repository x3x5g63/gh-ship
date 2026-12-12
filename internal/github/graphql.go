package github

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

type gqlCommentID int64

func (g *gqlCommentID) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*g = 0
		return nil
	}
	s = strings.Trim(s, `"`)
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return err
	}
	*g = gqlCommentID(v)
	return nil
}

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
              fullDatabaseId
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

// AddPullRequestReviewThreadReplyMutation posts a reply to an existing PR review thread.
const AddPullRequestReviewThreadReplyMutation = `mutation($threadId: ID!, $body: String!) {
  addPullRequestReviewThreadReply(input: {pullRequestReviewThreadId: $threadId, body: $body}) {
    comment {
      fullDatabaseId
      body
      createdAt
      author { login }
    }
  }
}`

// MarkPullRequestReadyForReviewMutation marks a draft pull request as ready for review.
const MarkPullRequestReadyForReviewMutation = `mutation($pullRequestId: ID!) {
  markPullRequestReadyForReview(input: {pullRequestId: $pullRequestId}) {
    pullRequest { id isDraft }
  }
}`

// ConvertPullRequestToDraftMutation converts an open pull request back into draft state.
const ConvertPullRequestToDraftMutation = `mutation($pullRequestId: ID!) {
  convertPullRequestToDraft(input: {pullRequestId: $pullRequestId}) {
    pullRequest { id isDraft }
  }
}`

// MarkFileAsViewedMutation marks a changed file as viewed by the authenticated user.
const MarkFileAsViewedMutation = `mutation($pullRequestId: ID!, $path: String!) {
  markFileAsViewed(input: {pullRequestId: $pullRequestId, path: $path}) {
    pullRequest { id }
  }
}`

// UnmarkFileAsViewedMutation marks a changed file as unviewed by the authenticated user.
const UnmarkFileAsViewedMutation = `mutation($pullRequestId: ID!, $path: String!) {
  unmarkFileAsViewed(input: {pullRequestId: $pullRequestId, path: $path}) {
    pullRequest { id }
  }
}`

// PRDetailGraphQLQuery fetches full GitHub PR page data (sidebar metadata, commits, timeline, viewed files, and review threads).
const PRDetailGraphQLQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      id
      number
      updatedAt
      headRefOid
      authorAssociation
      assignees(first: 20) {
        nodes { login }
      }
      labels(first: 20) {
        nodes { name color description }
      }
      milestone { title }
      closingIssuesReferences(first: 10) {
        nodes { number title state url }
      }
      reviewRequests(first: 20) {
        nodes {
          requestedReviewer {
            __typename
            ... on User { login }
            ... on Team { name slug }
          }
        }
      }
      latestReviews(first: 20) {
        nodes {
          author { login }
          state
        }
      }
      commits(first: 100) {
        nodes {
          commit {
            oid
            abbreviatedOid
            messageHeadline
            committedDate
            author {
              name
              user { login }
            }
            statusCheckRollup { state }
          }
        }
      }
      files(first: 100) {
        nodes { path viewerViewedState }
      }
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
          comments(first: 30) {
            nodes {
              fullDatabaseId
              body
              createdAt
              author { login }
            }
          }
        }
      }
      timelineItems(first: 100, itemTypes: [
        ISSUE_COMMENT,
        PULL_REQUEST_REVIEW,
        PULL_REQUEST_COMMIT,
        LABELED_EVENT,
        READY_FOR_REVIEW_EVENT,
        CONVERT_TO_DRAFT_EVENT,
        MERGED_EVENT,
        CLOSED_EVENT,
        REOPENED_EVENT,
        REVIEW_REQUESTED_EVENT
      ]) {
        nodes {
          __typename
          ... on IssueComment {
            id
            author { login }
            authorAssociation
            body
            createdAt
          }
          ... on PullRequestReview {
            id
            author { login }
            authorAssociation
            body
            state
            createdAt
            comments(first: 30) {
              nodes {
                fullDatabaseId
                path
                line
                originalLine
                startLine
                originalStartLine
                body
                createdAt
                author { login }
              }
            }
          }
          ... on PullRequestCommit {
            commit {
              oid
              abbreviatedOid
              messageHeadline
              committedDate
              author {
                name
                user { login }
              }
              statusCheckRollup { state }
            }
          }
          ... on LabeledEvent {
            actor { login }
            createdAt
            label { name color }
          }
          ... on ReadyForReviewEvent {
            actor { login }
            createdAt
          }
          ... on ConvertToDraftEvent {
            actor { login }
            createdAt
          }
          ... on MergedEvent {
            actor { login }
            createdAt
            commit { abbreviatedOid }
          }
          ... on ClosedEvent {
            actor { login }
            createdAt
          }
          ... on ReopenedEvent {
            actor { login }
            createdAt
          }
          ... on ReviewRequestedEvent {
            actor { login }
            createdAt
            requestedReviewer {
              __typename
              ... on User { login }
              ... on Team { name slug }
            }
          }
        }
      }
    }
  }
}`

type gqlReviewThreadNode struct {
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
			DatabaseID     gqlCommentID `json:"databaseId"`
			FullDatabaseID gqlCommentID `json:"fullDatabaseId"`
			Body           string       `json:"body"`
			CreatedAt      string       `json:"createdAt"`
			Author         *struct {
				Login string `json:"login"`
			} `json:"author"`
		} `json:"nodes"`
	} `json:"comments"`
}

func parseReviewThreadNodes(nodes []gqlReviewThreadNode) []PRComment {
	var out []PRComment
	for _, th := range nodes {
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
			id := int64(c.FullDatabaseID)
			if id == 0 {
				id = int64(c.DatabaseID)
			}
			out = append(out, PRComment{
				ID:        id,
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
	return out
}

func normalizeCheckRollupState(s string) string {
	switch strings.ToUpper(s) {
	case "SUCCESS":
		return "success"
	case "FAILURE", "ERROR":
		return "failure"
	case "PENDING", "EXPECTED":
		return "running"
	default:
		return ""
	}
}

type gqlRequestedReviewer struct {
	TypeName string `json:"__typename"`
	Login    string `json:"login"`
	Name     string `json:"name"`
	Slug     string `json:"slug"`
}

func (r *gqlRequestedReviewer) displayName() string {
	if r == nil {
		return ""
	}
	if r.Login != "" {
		return r.Login
	}
	if r.Slug != "" {
		return r.Slug
	}
	return r.Name
}

type gqlCommitNode struct {
	OID             string `json:"oid"`
	AbbreviatedOid  string `json:"abbreviatedOid"`
	MessageHeadline string `json:"messageHeadline"`
	CommittedDate   string `json:"committedDate"`
	Author          *struct {
		Name string `json:"name"`
		User *struct {
			Login string `json:"login"`
		} `json:"user"`
	} `json:"author"`
	StatusCheckRollup *struct {
		State string `json:"state"`
	} `json:"statusCheckRollup"`
}

func (c gqlCommitNode) toPRCommit() PRCommit {
	author := ""
	if c.Author != nil {
		if c.Author.User != nil && c.Author.User.Login != "" {
			author = c.Author.User.Login
		} else {
			author = c.Author.Name
		}
	}
	short := c.AbbreviatedOid
	if short == "" && len(c.OID) >= 7 {
		short = c.OID[:7]
	}
	check := ""
	if c.StatusCheckRollup != nil {
		check = normalizeCheckRollupState(c.StatusCheckRollup.State)
	}
	return PRCommit{
		OID:         c.OID,
		ShortSHA:    short,
		Message:     c.MessageHeadline,
		Author:      author,
		CommittedAt: c.CommittedDate,
		CheckState:  check,
	}
}

// ParsePRDetailGraphQL decodes PRDetailGraphQLQuery into a PRDetail struct.
func ParsePRDetailGraphQL(raw []byte) (PRDetail, error) {
	var payload struct {
		Data struct {
			Repository *struct {
				PullRequest *struct {
					ID                string `json:"id"`
					Number            int    `json:"number"`
					UpdatedAt         string `json:"updatedAt"`
					HeadRefOid        string `json:"headRefOid"`
					AuthorAssociation string `json:"authorAssociation"`
					Assignees         struct {
						Nodes []struct {
							Login string `json:"login"`
						} `json:"nodes"`
					} `json:"assignees"`
					Labels struct {
						Nodes []struct {
							Name        string `json:"name"`
							Color       string `json:"color"`
							Description string `json:"description"`
						} `json:"nodes"`
					} `json:"labels"`
					Milestone *struct {
						Title string `json:"title"`
					} `json:"milestone"`
					ClosingIssuesReferences struct {
						Nodes []struct {
							Number int    `json:"number"`
							Title  string `json:"title"`
							State  string `json:"state"`
							URL    string `json:"url"`
						} `json:"nodes"`
					} `json:"closingIssuesReferences"`
					ReviewRequests struct {
						Nodes []struct {
							RequestedReviewer *gqlRequestedReviewer `json:"requestedReviewer"`
						} `json:"nodes"`
					} `json:"reviewRequests"`
					LatestReviews struct {
						Nodes []struct {
							Author *struct {
								Login string `json:"login"`
							} `json:"author"`
							State string `json:"state"`
						} `json:"nodes"`
					} `json:"latestReviews"`
					Commits struct {
						Nodes []struct {
							Commit gqlCommitNode `json:"commit"`
						} `json:"nodes"`
					} `json:"commits"`
					Files struct {
						Nodes []struct {
							Path              string `json:"path"`
							ViewerViewedState string `json:"viewerViewedState"`
						} `json:"nodes"`
					} `json:"files"`
					ReviewThreads struct {
						Nodes []gqlReviewThreadNode `json:"nodes"`
					} `json:"reviewThreads"`
					TimelineItems struct {
						Nodes []struct {
							TypeName          string `json:"__typename"`
							ID                string `json:"id"`
							Body              string `json:"body"`
							State             string `json:"state"`
							CreatedAt         string `json:"createdAt"`
							AuthorAssociation string `json:"authorAssociation"`
							Author            *struct {
								Login string `json:"login"`
							} `json:"author"`
							Actor *struct {
								Login string `json:"login"`
							} `json:"actor"`
							Label *struct {
								Name  string `json:"name"`
								Color string `json:"color"`
							} `json:"label"`
							RequestedReviewer *gqlRequestedReviewer `json:"requestedReviewer"`
							Commit            *gqlCommitNode        `json:"commit"`
							Comments          struct {
								Nodes []struct {
									DatabaseID        gqlCommentID `json:"databaseId"`
									FullDatabaseID    gqlCommentID `json:"fullDatabaseId"`
									Path              string       `json:"path"`
									Line              int          `json:"line"`
									OriginalLine      int          `json:"originalLine"`
									StartLine         int          `json:"startLine"`
									OriginalStartLine int          `json:"originalStartLine"`
									Body              string       `json:"body"`
									CreatedAt         string       `json:"createdAt"`
									Author            *struct {
										Login string `json:"login"`
									} `json:"author"`
								} `json:"nodes"`
							} `json:"comments"`
						} `json:"nodes"`
					} `json:"timelineItems"`
				} `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return PRDetail{}, fmt.Errorf("GitHub GraphQL PR detail response isn't JSON: %w", err)
	}
	if payload.Data.Repository == nil || payload.Data.Repository.PullRequest == nil {
		return PRDetail{}, fmt.Errorf("pull request not found in GraphQL response")
	}

	pr := payload.Data.Repository.PullRequest
	detail := PRDetail{
		Number:            pr.Number,
		NodeID:            pr.ID,
		UpdatedAt:         pr.UpdatedAt,
		HeadSHA:           pr.HeadRefOid,
		AuthorAssociation: pr.AuthorAssociation,
		ViewedFiles:       make(map[string]string, len(pr.Files.Nodes)),
		Threads:           parseReviewThreadNodes(pr.ReviewThreads.Nodes),
	}
	for _, a := range pr.Assignees.Nodes {
		if a.Login != "" {
			detail.Assignees = append(detail.Assignees, a.Login)
		}
	}
	for _, l := range pr.Labels.Nodes {
		detail.Labels = append(detail.Labels, PRLabel{
			Name:        l.Name,
			Color:       l.Color,
			Description: l.Description,
		})
	}
	if pr.Milestone != nil {
		detail.Milestone = pr.Milestone.Title
	}
	for _, iss := range pr.ClosingIssuesReferences.Nodes {
		detail.LinkedIssues = append(detail.LinkedIssues, PRLinkedIssue{
			Number: iss.Number,
			Title:  iss.Title,
			State:  iss.State,
			URL:    iss.URL,
		})
	}

	reviewerIdx := make(map[string]int)
	for _, lr := range pr.LatestReviews.Nodes {
		if lr.Author == nil || lr.Author.Login == "" {
			continue
		}
		if _, exists := reviewerIdx[lr.Author.Login]; !exists {
			reviewerIdx[lr.Author.Login] = len(detail.Reviewers)
			detail.Reviewers = append(detail.Reviewers, PRReviewer{
				Login: lr.Author.Login,
				State: lr.State,
			})
		}
	}
	for _, rr := range pr.ReviewRequests.Nodes {
		login := rr.RequestedReviewer.displayName()
		if login == "" {
			continue
		}
		if idx, exists := reviewerIdx[login]; exists {
			detail.Reviewers[idx].Requested = true
			detail.Reviewers[idx].State = "PENDING"
		} else {
			reviewerIdx[login] = len(detail.Reviewers)
			detail.Reviewers = append(detail.Reviewers, PRReviewer{
				Login:     login,
				State:     "PENDING",
				Requested: true,
			})
		}
	}

	for _, cn := range pr.Commits.Nodes {
		detail.Commits = append(detail.Commits, cn.Commit.toPRCommit())
	}
	for _, fn := range pr.Files.Nodes {
		if fn.Path != "" {
			detail.ViewedFiles[fn.Path] = fn.ViewerViewedState
		}
	}

	for _, tn := range pr.TimelineItems.Nodes {
		actor := ""
		if tn.Actor != nil && tn.Actor.Login != "" {
			actor = tn.Actor.Login
		} else if tn.Author != nil && tn.Author.Login != "" {
			actor = tn.Author.Login
		}

		switch tn.TypeName {
		case "IssueComment":
			detail.Timeline = append(detail.Timeline, PRTimelineItem{
				Kind:      TimelineComment,
				ID:        tn.ID,
				Actor:     actor,
				ActorRole: tn.AuthorAssociation,
				Body:      tn.Body,
				CreatedAt: tn.CreatedAt,
			})
		case "PullRequestReview":
			if tn.State == "PENDING" {
				continue
			}
			var rComments []PRComment
			for _, rc := range tn.Comments.Nodes {
				line := rc.Line
				if line == 0 {
					line = rc.OriginalLine
				}
				startLine := rc.StartLine
				if startLine == 0 {
					startLine = rc.OriginalStartLine
				}
				cAuthor := ""
				if rc.Author != nil {
					cAuthor = rc.Author.Login
				}
				id := int64(rc.FullDatabaseID)
				if id == 0 {
					id = int64(rc.DatabaseID)
				}
				rComments = append(rComments, PRComment{
					ID:        id,
					Path:      rc.Path,
					Side:      "RIGHT",
					Line:      line,
					StartLine: startLine,
					Author:    cAuthor,
					Body:      rc.Body,
					CreatedAt: rc.CreatedAt,
				})
			}
			if strings.TrimSpace(tn.Body) == "" && len(rComments) == 0 && tn.State == "COMMENTED" {
				continue
			}
			detail.Timeline = append(detail.Timeline, PRTimelineItem{
				Kind:      TimelineReview,
				ID:        tn.ID,
				Actor:     actor,
				ActorRole: tn.AuthorAssociation,
				Body:      tn.Body,
				State:     tn.State,
				CreatedAt: tn.CreatedAt,
				Comments:  rComments,
			})
		case "PullRequestCommit":
			if tn.Commit == nil {
				continue
			}
			c := tn.Commit.toPRCommit()
			detail.Timeline = append(detail.Timeline, PRTimelineItem{
				Kind:      TimelineCommit,
				Actor:     c.Author,
				State:     c.CheckState,
				CreatedAt: c.CommittedAt,
				CommitSHA: c.ShortSHA,
				CommitMsg: c.Message,
			})
		case "LabeledEvent":
			if tn.Label == nil {
				continue
			}
			detail.Timeline = append(detail.Timeline, PRTimelineItem{
				Kind:       TimelineLabeled,
				Actor:      actor,
				CreatedAt:  tn.CreatedAt,
				LabelName:  tn.Label.Name,
				LabelColor: tn.Label.Color,
			})
		case "ReadyForReviewEvent":
			detail.Timeline = append(detail.Timeline, PRTimelineItem{
				Kind:      TimelineReadyForReview,
				Actor:     actor,
				CreatedAt: tn.CreatedAt,
			})
		case "ConvertToDraftEvent":
			detail.Timeline = append(detail.Timeline, PRTimelineItem{
				Kind:      TimelineConvertedToDraft,
				Actor:     actor,
				CreatedAt: tn.CreatedAt,
			})
		case "MergedEvent":
			sha := ""
			if tn.Commit != nil {
				sha = tn.Commit.AbbreviatedOid
			}
			detail.Timeline = append(detail.Timeline, PRTimelineItem{
				Kind:      TimelineMerged,
				Actor:     actor,
				CreatedAt: tn.CreatedAt,
				CommitSHA: sha,
			})
		case "ClosedEvent":
			detail.Timeline = append(detail.Timeline, PRTimelineItem{
				Kind:      TimelineClosed,
				Actor:     actor,
				CreatedAt: tn.CreatedAt,
			})
		case "ReopenedEvent":
			detail.Timeline = append(detail.Timeline, PRTimelineItem{
				Kind:      TimelineReopened,
				Actor:     actor,
				CreatedAt: tn.CreatedAt,
			})
		case "ReviewRequestedEvent":
			detail.Timeline = append(detail.Timeline, PRTimelineItem{
				Kind:        TimelineReviewRequested,
				Actor:       actor,
				CreatedAt:   tn.CreatedAt,
				TargetLogin: tn.RequestedReviewer.displayName(),
			})
		}
	}
	return detail, nil
}

// ParsePRReviewThreads decodes GraphQL reviewThreads into PRComment entries carrying ThreadID and Resolved.
func ParsePRReviewThreads(raw []byte) ([]PRComment, error) {
	var payload struct {
		Data struct {
			Repository *struct {
				PullRequest *struct {
					ReviewThreads struct {
						Nodes []gqlReviewThreadNode `json:"nodes"`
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
	return parseReviewThreadNodes(payload.Data.Repository.PullRequest.ReviewThreads.Nodes), nil
}
