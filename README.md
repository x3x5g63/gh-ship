# gh-ship

[简体中文](./README.CH.md) | English

A terminal GitHub PR and CI/CD delivery workbench (TUI) built with Go [Bubble Tea](https://github.com/charmbracelet/bubbletea) +
[Lip Gloss](https://github.com/charmbracelet/lipgloss).

Built around a `btop` / `lazygit`-inspired 5-panel interface, `gh-ship` covers the **full PR lifecycle (pre-merge PR Checks and post-merge deployment tracking),
PR diff review with single/multi-line inline comments, approvals & merges, isolated worktree conflict resolution, workflow reruns, plus commit-level `runs`
rollups, duration forecasts, and multi-framework failure extraction**.

|                   `prs` View (PR Lifecycle & Delivery)                   |                `runs` View (Commit Rollups & Log Timeline)                |
| :----------------------------------------------------------------------: | :-----------------------------------------------------------------------: |
| ![prs](https://images.dev24hrs.top/blog/2026-12-10-4e051ea6b8c4cb78.png) | ![runs](https://images.dev24hrs.top/blog/2026-12-10-9920c437305613e7.png) |

## Features

- **PR Lifecycle & Post-Merge Tracking (default `prs` view)**:
  - Organizes open/recent PRs on the left, fetching conflict status (`⚡`), review decision (`✓r` / `!r`), and cross-repository fork permissions via a single
    GraphQL query, while splitting the right side into **PR Checks** (`head_sha`) and **Post-Merge** (`merge_commit_sha` default-branch deployments +
    `pull_request(closed)` cleanup workflows).
  - Automatically hands off to the **Post-Merge** stage when a tracked open PR transitions to `merged` (with a 20s dispatch grace window and desktop completion
    notifications); press `[t]` or click the stage pills to switch anytime, or `[v]` to switch to `runs`.
- **PR Diff Review & Single/Multi-Line Inline Comments (`[d]` / `[i]` / `[V]` / `[x]`)**:
  - Press `[d]` to enter the PR overview & diff view (overview + changed files tree on the left, line-numbered unified diff + existing review comments `💬` / `✓ [resolved]` on the right).
  - Navigate files with `j`/`k`/`↑`/`↓` when `files` is focused; press `→`/`l`/`Enter` (or click) to enter the `diff` panel, move line-by-line, anchor a multi-line selection with `V`, press `i` to open the inline comment modal (`Tab` toggles **immediate posting** vs **review draft**), and press `x` on any commented line to toggle GraphQL **Resolve / Unresolve**.
- **Reviews, Safe Merges & Workflow Reruns (`[A]` / `[M]` / `[R]`)**:
  - `[A]` submits a PR review (Approve / Request Changes / Comment) bundling any staged inline drafts.
  - `[M]` dynamically reads repository merge policies (`squash` / `merge` / `rebase`), shows check/conflict readiness, and enforces confirmation.
  - `[R]` opens the workflow rerun confirmation modal across both `prs` and `runs` views, supporting **`Rerun failed jobs`** and **`Rerun all jobs`**
    (preferring failed/cancelled runs over already-passing workflows on the same SHA) and invalidating stale local caches on trigger.
  - Every remote write operation (Review, Merge, Push, Rerun) requires explicit confirmation.
- **Isolated Worktree Conflict Resolution (`[X]`)**:
  - Creates a temporary detached `git worktree` under `/tmp` without touching your active checkout, defaulting to `git merge origin/<base>` (with an option for
    `git rebase origin/<base>` + `--force-with-lease`).
  - Previews conflict blocks (including `diff3`), lets you pick `1`/`o` (Ours), `2`/`t` (Theirs), or `3`/`b` (Both), or suspend the TUI via `tea.ExecProcess`
    (`e`) to open `$VISUAL`/`$EDITOR` and re-scan markers on return; press `s` to stage manually resolved files.
  - Displays target fork and `maintainer_can_modify` warnings for cross-repo PRs, confirms before pushing (`P`), triggers fresh GitHub CI on the updated head
    branch, and cleans up temporary worktrees automatically on push, abort, or quit.
- **Commit-Level Rollups & Branch Graph (`runs` view)**:
  - Rolls up `push`, `pull_request`, `pull_request_target`, `workflow_dispatch`, and `merge_group` workflows sharing the same commit SHA into a single item
    (`schedule` and other events appear independently).
  - Renders a `git log --graph`-style branch tree with `[m]` default branch, `[f]` `current branch`, `[a]` running, and `[s]` skipped filters.
- **Duration Forecasts, History Sparkline & Main Comparison (`[b]` / `[B]`)**:
  - Estimates remaining time using Q25 / Median / Q75 quartiles from recent similar passing builds and predicts not-yet-created jobs (such as `deploy`),
    alongside a clickable history sparkline.
  - Compares against the previous default-branch run (`broke` / `fixed` / `slower` / `faster` / `new` / `gone`) with `▁` baselines on the job timeline.
- **Unified Jobs Timeline, Incremental Logs & Failure Extraction**:
  - Aligns completed (`█`), estimated remaining (`▒`), slow-quartile tail (`╌`), and `now` marker while collapsing skipped jobs.
  - Streams completed steps incrementally while active and parses **RSpec**, **Cucumber**, **Minitest**, **pytest**, **Jest**, **Go test (`--- FAIL:`)**, and
    **`##[error]`** annotations (falling back to exit-code lines).
- **Sharing, Notifications & Native Terminal Integration**:
  - `[c]` copies URLs, `[y]` copies agent-ready failure summaries + excerpts, `[C]` copies full logs (`pbcopy` / `wl-copy` / `xclip` / `xsel` + `OSC 52`).
  - `[o]` / `Enter` opens GitHub in the browser; desktop notifications via `osascript` (macOS) / `notify-send` (Linux), toggleable via `--no-notify`.
  - Pure ANSI 16 colors blend into any terminal theme; wide layout (`>= 100×30`) shows all 5 panels while narrow terminals switch to compact tabs (`[1]`–`[4]`)
    with `[z]` tall log and full mouse click/wheel support.

## Requirements

- Go `1.27.5+` (building from source)
- `git` (only needed for `[X]` isolated worktree conflict resolution inside a local clone; optional `$EDITOR` / `$VISUAL`)
- GitHub authentication (resolved automatically in order, no config file needed):
  1. `GH_TOKEN` or `GITHUB_TOKEN` environment variable
  2. Authenticated [`gh`](https://cli.github.com/) CLI (`gh auth login`; also checks `~/.local/share/mise/shims/gh`)

## Installation & Usage

### Option 1: Install globally with `go install` (recommended)

From the repository root:

```bash
go install .
```

The binary is installed to `$(go env GOPATH)/bin/gh-ship`. If `gh-ship` is not found in your shell, add `$(go env GOPATH)/bin` to your `PATH` (for example in
`~/.zshrc`):

```bash
export PATH="$(go env GOPATH)/bin:$PATH"
```

### Option 2: Build binary to a specific path

```bash
# Build into your personal PATH directory (or /usr/local/bin/gh-ship)
go build -o ~/.local/bin/gh-ship .

# Or build into the current directory
go build -o gh-ship .
```

### Option 3: Run directly without installing (offline demo available)

```bash
go run . --demo
```

### Common Commands

```bash
gh-ship                                # Starts in prs view; detects git remote in cwd or opens repo picker
gh-ship owner/repo                     # Watch a specific repository (prs view)
gh-ship owner/repo --pr 12             # Jump straight to PR #12 lifecycle tracking
gh-ship owner/repo --runs              # Start in commit-level runs view (--builds kept as alias)
gh-ship owner/repo --sha 4f1c2ab       # Focus a specific commit run (switches to runs view)
gh-ship --demo                         # Offline demo (simulates PR lifecycle, conflicts, diff comments, reruns, post-merge)
gh-ship --no-notify                    # Disable desktop notifications on completion
gh-ship --version                      # Print version and exit
```

## Keybindings

All `[key]` badges and list rows support mouse clicks and scroll wheels alongside modeless keyboard shortcuts:

| Key                                        | Action                                                                                                    |
| ------------------------------------------ | --------------------------------------------------------------------------------------------------------- |
| `j` / `↓`, `k` / `↑`                       | Next / previous PR (or Run); in Diff mode, select file or move diff line cursor; scroll in tall mode      |
| `l` / `→` / `Tab`, `h` / `←` / `Shift+Tab` | Next / previous Job; in Diff mode, switch focus between `prs` / `files` / `diff`                          |
| `t`                                        | Switch between `PR Checks` and `Post-Merge` stages                                                        |
| `d`                                        | Toggle PR overview & changed files diff view                                                              |
| `i` / `V`                                  | In Diff mode, add inline comment on cursor line (or `V` multi-line range), post now or save as draft      |
| `x`                                        | In Diff mode, resolve / unresolve the GraphQL review thread on the cursor line                            |
| `A`                                        | Open PR review modal (Approve / Request Changes / Comment, attaching draft inline comments)               |
| `R`                                        | Open workflow rerun confirmation modal (`Rerun failed jobs` / `Rerun all jobs`, `prs` & `runs`)           |
| `X`                                        | Open isolated worktree conflict resolver (Merge/Rebase, `1`/`o` `2`/`t` `3`/`b`, `e` `$EDITOR`, `P` push) |
| `M`                                        | Open PR merge confirmation modal (`squash` / `merge` / `rebase` per repo policy)                          |
| `v`                                        | Toggle between `prs` and `runs` views                                                                     |
| `n` / `p`                                  | Jump to end of next / previous step; switch next / previous file in Diff mode                             |
| `e` / `E`                                  | Jump to next / previous failure                                                                           |
| `c`                                        | Copy URL of the selected Job, Run, or PR                                                                  |
| `y`                                        | Copy failure summary, link, and excerpt (ready for coding agents)                                         |
| `C`                                        | Copy the full log                                                                                         |
| `o` / `Enter`                              | Open in browser on GitHub (`Enter` on `files` panel in Diff mode moves focus to `diff`)                   |
| `b` / `B`                                  | Jump to previous default-branch build / jump back                                                         |
| `z`                                        | Toggle tall log / diff view                                                                               |
| `w`                                        | Toggle line wrapping (enabled by default)                                                                 |
| `m`                                        | `prs` view: open only; `runs` view: default branch only                                                   |
| `f`                                        | `prs` view: authored by `@me`; `runs` view: current branch only                                           |
| `a`                                        | `prs` view: active tracking only; `runs` view: running only                                               |
| `s`                                        | `runs` view: show or hide fully skipped runs                                                              |
| `PgUp` / `PgDn`, `Ctrl+U` / `Ctrl+D`       | Page up / down in log or diff                                                                             |
| `Home` / `End`                             | Top of log/diff, or follow live log end                                                                   |
| `Space` / `r` / `Ctrl+R`                   | Refresh now                                                                                               |
| `g`                                        | Open repository switcher & search overlay                                                                 |
| `1`–`4`                                    | Switch focused panel in narrow mode (`prs` / `runs`, `jobs`, `steps`, `log`)                              |
| `Esc`                                      | Close modal/overlay, clear multi-line diff selection, exit diff or tall mode                              |
| `?`                                        | Toggle keyboard shortcuts help                                                                            |
| `q`                                        | Quit (automatically cleans up any active temporary conflict worktree)                                     |

## Project Structure

```text
.
├── main.go                  # CLI flag parsing & Bubble Tea program entrypoint
└── internal/
    ├── app/                 # State controller, PR lifecycle tracking, conflict & rerun orchestration
    ├── compare/             # Previous default-branch comparison & job deltas
    ├── estimate/            # Quartile duration forecasting & history sparkline
    ├── failures/            # Multi-framework failure extraction & log highlighting
    ├── github/              # REST / GraphQL clients, diff parsing, PR/build rollups & demo dataset
    ├── gitworktree/         # Isolated temporary git worktree lifecycle, conflict parsing & push
    ├── state/               # Local repo detection, state persistence, clipboard & desktop notifications
    └── tui/                 # Bubble Tea model, panels/diff rendering & interactive modals
```

## Development & Testing

```bash
gofmt -w .
go test -race ./...
golangci-lint run ./...
```

## License

Licensed under the [Apache License 2.0](./LICENSE) (Copyright © 2026 x3x5g63).
