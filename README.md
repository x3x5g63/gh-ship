# gh-ship

[简体中文](./README.CH.md) | English

A terminal GitHub PR and CI/CD delivery workbench (TUI) built with Go [Bubble Tea](https://github.com/charmbracelet/bubbletea) +
[Lip Gloss](https://github.com/charmbracelet/lipgloss).

Built around a `btop` / `lazygit`-inspired multi-panel interface, `gh-ship` cleanly separates **full-lifecycle PR delivery in the `prs` view (PR readiness,
two-stage `PR Checks` / `Post-Merge` tracking, always-on Overview & Diff review with single/multi-line inline comments, approvals & merges, isolated worktree
conflict resolution, and workflow reruns)** from **unified CI monitoring in the `runs` view (commit-level rollups, branch graph, linked `#PR` badges, duration
forecasts, main comparisons, jobs timeline, incremental logs, and multi-framework failure extraction)**.

![prs](https://images.dev24hrs.top/blog/2026-12-12-39137108bbcf5e31.png)

![runs](https://images.dev24hrs.top/blog/2026-12-12-ef511f1048fbbc5e.png)

## Features

- **PR Lifecycle, Diff Review & Delivery (`prs` view, default)**:
  - Left panel lists open/recent PRs in compact 2-line cards, fetching conflict status (`⚡`), behind-base status (`⇣`), review decision (`✓r` / `!r`), and
    cross-repository fork permissions via GraphQL, while the top-right `pr` summary separates **PR Checks** (`head_sha`) from **Post-Merge** (`merge_commit_sha`
    default-branch deployments + `pull_request(closed)` cleanup workflows).
  - Automatically hands off to **Post-Merge** when a tracked open PR transitions to `merged`; press `[t]` (or click stage pills) to switch stages, or `[v]` (or
    click `[v] runs`) to jump straight into the `runs` view focused on that stage's commit.
  - Bottom-right workspace is organized into GitHub PR-style tabs (**`Conversation`**, **`Commits`**, **`Files changed`**; switch via `[`/`]` or `[d]`):
    - **`Conversation`** (default): renders Markdown descriptions & comments (tables, code blocks, quotes, lists), inline metadata summary (`Reviewers`,
      `Labels`, `Milestone`, linked issues), chronological timeline events, bottom Checks/Merge readiness box, PR-level commenting (`[i]`), and Draft ↔ Ready
      toggling (`[D]`).
    - **`Commits`**: lists PR commits with CI check badges and lets you press `[v]` or `Enter` to inspect any commit in `runs`.
    - **`Files changed`**: renders a directory-grouped file tree with unresolved comment badges (`💬`) and synced GitHub `VIEWED` checkboxes (`[s]` / click
      `✓`), Unified Diff, multi-line range selection (`V`), inline comments & thread replies (`i`, immediate, reply, or `[A]` draft), and GraphQL **Resolve /
      Unresolve** (`x`).
- **Reviews, Updates, Safe Merges & Workflow Reruns (`[A]` / `[U]` / `[M]` / `[R]`)**:
  - `[A]` submits a PR review (Approve / Request Changes / Comment) bundling any staged inline drafts.
  - `[U]` updates a behind PR branch from its base branch with base-CI failure warnings and confirmation.
  - `[M]` dynamically reads repository merge policies (`squash` / `merge` / `rebase`), shows check/conflict readiness, and enforces confirmation.
  - `[R]` opens the workflow rerun confirmation modal in `runs` view, supporting **`Rerun failed jobs`** and **`Rerun all jobs`** (preferring failed/cancelled
    runs over already-passing workflows on the same SHA) and invalidating stale local caches on trigger.
  - Every remote write operation (Review, Update, Merge, Push, Rerun) requires explicit confirmation.
- **Isolated Worktree Conflict Resolution (`[X]`)**:
  - Creates a temporary detached `git worktree` under `/tmp` without touching your active checkout, defaulting to `git merge origin/<base>` (with an option for
    `git rebase origin/<base>` + `--force-with-lease`).
  - Previews conflict blocks (including `diff3`), lets you pick `1`/`o` (Ours), `2`/`t` (Theirs), or `3`/`b` (Both), or suspend the TUI via `tea.ExecProcess`
    (`e`) to open `$VISUAL`/`$EDITOR` and re-scan markers on return; press `s` to stage manually resolved files.
  - Displays target fork and `maintainer_can_modify` warnings for cross-repo PRs, confirms before pushing (`P`), triggers fresh GitHub CI on the updated head
    branch, and cleans up temporary worktrees automatically on push, abort, or quit.
- **Unified CI Monitoring, Commit Rollups & Branch Graph (`runs` view)**:
  - Rolls up `push`, `pull_request`, `pull_request_target`, `workflow_dispatch`, and `merge_group` workflows sharing the same commit SHA into a single item
    (`schedule` and other events appear independently), with a clickable `#PR` badge linking back (`[v]`) to the associated PR and stage.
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

| Key                                        | Action                                                                                                               |
| ------------------------------------------ | -------------------------------------------------------------------------------------------------------------------- |
| `j` / `↓`, `k` / `↑`                       | Next / previous PR (or Run); in `Conversation`/`Commits`/`Files`, scroll, select commit/file, or move cursor         |
| `l` / `→` / `Tab`, `h` / `←` / `Shift+Tab` | `prs` view: switch focus `prs` / `files` / body; `runs` view: next / previous Job                                    |
| `[` / `]`                                  | `prs` view: cycle PR tabs (`Conversation` / `Commits` / `Files changed`)                                             |
| `d`                                        | `prs` view: jump directly to `Files changed` tab                                                                     |
| `t`                                        | `prs` view: switch between `PR Checks` and `Post-Merge` stages                                                       |
| `i` / `V`                                  | `prs` view: comment (`Conversation` PR comment, or `Files` reply / inline comment + `V` range)                       |
| `x`                                        | `prs` view: resolve / unresolve the GraphQL review thread on the cursor line                                         |
| `D`                                        | `prs` view: toggle PR between Draft and Ready for review                                                             |
| `A`                                        | `prs` view: open PR review modal (Approve / Request Changes / Comment, attaching draft inline comments)              |
| `U`                                        | `prs` view: update behind PR branch from base                                                                        |
| `X`                                        | `prs` view: open isolated worktree conflict resolver (`1`/`o` `2`/`t` `3`/`b`, `e` `$EDITOR`, `P` push)              |
| `M`                                        | `prs` view: open PR merge confirmation modal (`squash` / `merge` / `rebase` per repo policy)                         |
| `R`                                        | `runs` view: open workflow rerun confirmation modal (`Rerun failed jobs` / `Rerun all jobs`)                         |
| `v`                                        | Switch `prs` ↔ `runs` (auto-jumps to linked commit run or linked PR stage)                                           |
| `n` / `p`                                  | `prs` view: next / previous changed file (and overview); `runs` view: next / previous step                           |
| `e` / `E`                                  | `runs` view: jump to next / previous failure                                                                         |
| `c`                                        | Copy URL of the selected PR (`prs` view) or Job / Run (`runs` view)                                                  |
| `y`                                        | `runs` view: copy failure summary, link, and excerpt (ready for coding agents)                                       |
| `C`                                        | `runs` view: copy the full log                                                                                       |
| `o` / `Enter`                              | Open in browser on GitHub (`Enter` on `files` panel in `prs` view moves focus to `diff`)                             |
| `b` / `B`                                  | `runs` view: jump to previous default-branch build / jump back                                                       |
| `z`                                        | Toggle tall `diff` (`prs` view) or tall `log` (`runs` view)                                                          |
| `w`                                        | `runs` view: toggle log line wrapping (enabled by default)                                                           |
| `m`                                        | `prs` view: open only; `runs` view: default branch only                                                              |
| `f`                                        | `prs` view: authored by `@me`; `runs` view: current branch only                                                      |
| `a`                                        | `prs` view: active tracking only; `runs` view: running only                                                          |
| `s`                                        | `prs` view (`Files`): toggle `VIEWED` state; `runs` view: show or hide fully skipped runs                            |
| `PgUp` / `PgDn`, `Ctrl+U` / `Ctrl+D`       | Page up / down in diff or log                                                                                        |
| `Home` / `End`                             | Top of diff/log, or bottom / follow live log end                                                                     |
| `Space` / `r` / `Ctrl+R`                   | Refresh now                                                                                                          |
| `g`                                        | Open repository switcher & search overlay                                                                            |
| `1`–`4`                                    | Switch focused panel in narrow mode (`prs`: `1 prs` `2 files` `3 diff`; `runs`: `1 runs` `2 jobs` `3 steps` `4 log`) |
| `Esc`                                      | Close modal/overlay, clear multi-line diff selection, or exit tall mode                                              |
| `?`                                        | Toggle keyboard shortcuts help                                                                                       |
| `q`                                        | Quit (automatically cleans up any active temporary conflict worktree)                                                |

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
