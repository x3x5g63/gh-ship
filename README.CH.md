# gh-ship

简体中文 | [English](./README.md)

基于 Go [Bubble Tea](https://github.com/charmbracelet/bubbletea) + [Lip Gloss](https://github.com/charmbracelet/lipgloss) 构建的终端 GitHub PR 与 CI/CD
一站式交付工作台（TUI）。

在终端中以 `btop` / `lazygit` 风格的多面板界面，清晰拆分 **PR 全周期交付视图（`prs`：PR 就绪度与 `PR Checks` / `Post-Merge` 阶段追踪、常驻 Overview & Diff 审查与单/多行行内评论、审批、更新分支、隔离 Worktree 解冲突、安全合并与工作流重跑）** 与 **统一 CI 监控视图（`runs`：Commit 级聚合、分支图谱、关联 `#PR` 标签、耗时预测、前序主分支对比、Jobs 时间轴、增量日志与多框架失败提取）**。

|                   `prs` 视图（PR 生命周期 & 审查交付）                   |                  `runs` 视图（Commit 聚合 & 日志时间轴）                  |
| :----------------------------------------------------------------------: | :-----------------------------------------------------------------------: |
| ![prs](https://images.dev24hrs.top/blog/2026-12-10-4e051ea6b8c4cb78.png) | ![runs](https://images.dev24hrs.top/blog/2026-12-10-9920c437305613e7.png) |

## 特性

- **PR 全生命周期、Diff 审查与交付（默认 `prs` 视图）**：
  - 左侧以精简 2 行 PR 卡片组织，通过 GraphQL 感知冲突（`⚡`）、落后主分支（`⇣`）、审批状态（`✓r` / `!r`）与跨 Fork 权限；右上 `pr` 摘要区分 **PR Checks**（合并前 `head_sha` 检查）与 **Post-Merge**（`merge_commit_sha` 触发的默认分支部署及 `pull_request(closed)` 清理流水线）。
  - 选中的 PR 从 `open` 变为 `merged` 时自动交接到 **Post-Merge** 阶段；按 `[t]`（或点击阶段胶囊）随时切换阶段，按 `[v]`（或点击 `[v] runs`）直接跳转到 `runs` 视图并定位到对应阶段的 Commit 运行记录。
  - 右下主工作区采用 GitHub PR 风格的三标签页布局（**`Conversation`** / **`Commits`** / **`Files changed`**，可用 `[`/`]` 切换或 `[d]` 直达文件变更）：
    - **`Conversation`**（默认）：内置 Lip Gloss Markdown 渲染 PR 描述与评论（支持标题、表格、代码块、引用与任务列表），顶部内联展示元数据摘要（`Reviewers` / `Labels` / `Milestone` / 关联 Issue），按时间轴展示评论/Review/Commit/Label/Merge 事件，底部呈现 Checks/Merge 就绪状态卡片，支持直接发表普通评论（`[i]`）与切换 Draft ↔ Ready（`[D]`）。
    - **`Commits`**：展示 PR 内每个 Commit 及 CI 检查状态，按 `[v]` 或 `Enter` 直接跳到 `runs` 视图查看该 Commit 日志。
    - **`Files changed`**：按目录树分组展示变更文件（附未解决评论数 `💬` 与同步 GitHub 的 `VIEWED` 勾选状态 `[s]` / 点击 `✓`），支持多行框选（`V`）、行内评论与线程回复（`i`，支持回复线程、新建评论或暂存草稿）及 GraphQL **Resolve / Unresolve**（`x`）。
- **PR 审批、更新分支、安全合并与工作流重跑（`[A]` / `[U]` / `[M]` / `[R]`）**：
  - `[A]` 提交 PR 审批（Approve / Request Changes / Comment），自动附带已暂存的草稿行内评论。
  - `[U]` 当 PR 落后目标分支时一键同步更新分支（若目标分支 CI 失败会给出风险提示并二次确认）。
  - `[M]` 动态读取仓库允许的合并策略（`squash` / `merge` / `rebase`），展示检查与冲突就绪度并要求二次确认。
  - `[R]` 在 `runs` 视图打开工作流重跑确认弹窗，支持 **`Rerun failed jobs`** 与 **`Rerun all jobs`**（优先聚焦失败/取消的工作流以免误重跑已通过的部署流），触发后自动清理旧缓存并立即追踪新运行状态。
  - 所有远程写操作（Review、Update、Merge、Push、Rerun）均强制弹出二次确认框。
- **隔离 Worktree 交互式解冲突（`[X]`）**：
  - 在 `/tmp` 创建与主工作区完全隔离的临时 `git worktree`，默认拉取并执行 `git merge origin/<base>`（弹窗可选 `git rebase origin/<base>` +
    `--force-with-lease`），绝不污染当前工作区分支。
  - 弹窗内预览冲突块（支持 `diff3`），可用 `1`/`o`（Ours）、`2`/`t`（Theirs）、`3`/`b`（Both）快速择边，或按 `e` 通过 `tea.ExecProcess` 挂起 TUI 唤起
    `$VISUAL`/`$EDITOR` 手动编辑，返回后自动重扫冲突标记；按 `s` 暂存已解决文件。
  - 若为跨 Fork PR，自动识别目标仓库及 `maintainer_can_modify` 权限并给出提示；全部解决后按 `P` 进入推送二次确认，推送后由 GitHub 自动触发新一轮
    CI，退出或取消时自动清理临时 worktree。
- **统一 CI 监控、Commit 级构建聚合与分支图谱（`runs` 视图）**：
  - 将同一 Commit 触发的 `push`、`pull_request`、`pull_request_target`、`workflow_dispatch`、`merge_group` 工作流聚合为一条运行记录（`schedule` 等其他触发源独立展示），并自动匹配关联 PR 在摘要栏展示 `#PR` 阶段徽章（支持按 `[v]` 或点击直接跳回对应 PR）。
  - 左侧以 `git log --graph` 风格区分默认分支与特性分支，支持 `[m]` 默认分支、`[f]` `current branch`、`[a]` 运行中、`[s]` 已跳过筛选。
- **耗时预测、历史 Sparkline 与前序主分支对比**：
  - 基于最近同类成功构建的 Job 耗时与隐式依赖关系进行三分位（Q25 / Median / Q75）前向推演，展示预计剩余时间、区间进度条与可点击的历史耗时
    Sparkline，并可推算尚未创建的预期 Job（如 `deploy`）。
  - 自动对比更早的最近一次默认分支构建（`[b]` / `[B]` 跳转回溯），在摘要行、Jobs 时间轴基准线（`▁`）与增量列标记 `broke` / `fixed` / `slower` / `faster` / `new`
    / `gone`。
- **Jobs 时间轴、增量日志与多框架失败提取**：
  - 按时间轴横向对齐展示已完成（`█`）、预计剩余（`▒`）、慢分位尾段（`╌`）与 `now` 指针，自动折叠跳过的 Job。
  - 运行中按已完成的 Step 增量拉取日志并映射行号，自动解析 **RSpec**、**Cucumber**、**Minitest**、**pytest**、**Jest**、**Go test (`--- FAIL:`)** 与
    **`##[error]`** 注解（无匹配时回退至退出码行），在日志顶部生成可点击的失败摘要并高亮失败块。
- **一键分享、跨平台通知与终端原生适配**：
  - `[c]` 复制链接、`[y]` 复制面向 Coding Agent 的失败摘要与上下文、`[C]` 复制完整日志（支持 `pbcopy` / `wl-copy` / `xclip` / `xsel` 与 `OSC 52`）。
  - `[o]` / `Enter` 在浏览器打开 GitHub 页面；运行中的构建完成时发送跨平台桌面通知（macOS `osascript` / Linux `notify-send`，可通过 `--no-notify` 关闭）。
  - 纯 ANSI 16 色配色融入终端主题；宽屏（`>= 100×30`）呈现完整 5 面板，窄屏自动切换紧凑标签页（`[1]`–`[4]`）配合 `[z]` 全屏日志，完整支持鼠标点击与滚轮。

## 环境要求

- Go `1.27.5+`（源码构建）
- `git`（仅使用 `[X]` 隔离 Worktree 解冲突时需要，且需在目标仓库本地克隆目录运行；可选配置 `$EDITOR` / `$VISUAL`）
- GitHub 鉴权（按以下顺序自动读取，无需单独配置文件）：
  1. 环境变量 `GH_TOKEN` 或 `GITHUB_TOKEN`
  2. 已登录的 [`gh`](https://cli.github.com/) CLI（执行 `gh auth login`，同时支持 `mise` 安装路径 `~/.local/share/mise/shims/gh`）

## 安装与运行

### 方式一：`go install` 安装到全局（推荐）

在仓库根目录执行：

```bash
go install .
```

安装完成后二进制会生成在 `$(go env GOPATH)/bin/gh-ship`。若终端提示 `command not found: gh-ship`，请确保已将该目录加入 `PATH`（例如写入 `~/.zshrc`）：

```bash
export PATH="$(go env GOPATH)/bin:$PATH"
```

### 方式二：编译二进制到指定目录

```bash
# 编译到个人 PATH 目录（或 /usr/local/bin/gh-ship）
go build -o ~/.local/bin/gh-ship .

# 或编译到当前目录
go build -o gh-ship .
```

### 方式三：免安装直接运行（支持离线 Demo）

```bash
go run . --demo
```

### 常用命令

```bash
gh-ship                                # 默认进入 prs 视图，自动识别当前目录 git remote，否则打开上次仓库或仓库选择菜单
gh-ship owner/repo                     # 监控指定仓库（prs 视图）
gh-ship owner/repo --pr 12             # 直接定位到指定 PR 的生命周期追踪
gh-ship owner/repo --runs              # 启动时直接进入 Commit 级 runs 视图（兼容旧参数 --builds）
gh-ship owner/repo --sha 4f1c2ab       # 定位到指定 Commit 的运行记录（自动进入 runs 视图，较老的提交需传完整 40 位 SHA）
gh-ship --demo                         # 离线演示模式（模拟 acme/storefront PR 生命周期、冲突解决、Diff 评论、重跑与 Post-Merge 部署）
gh-ship --no-notify                    # 关闭构建完成桌面通知
gh-ship --version                      # 打印版本号并退出
```

## 快捷键

界面上的 `[key]` 标签与列表行均支持鼠标点击与滚轮操作，键盘采用全局无模式快捷键：

| 按键                                       | 功能                                                                                                             |
| ------------------------------------------ | ---------------------------------------------------------------------------------------------------------------- |
| `j` / `↓`, `k` / `↑`                       | 下一个 / 上一个 PR（或 Run）；在 `Conversation`/`Commits`/`Files` 中滚动、选提交/文件或移动代码行光标         |
| `l` / `→` / `Tab`, `h` / `←` / `Shift+Tab` | `prs` 视图：在 `prs` / `files` / 主内容面板间切换聚焦；`runs` 视图：下一个 / 上一个 Job                        |
| `[` / `]`                                  | `prs` 视图：在 `Conversation` / `Commits` / `Files changed` 标签页间切换                                         |
| `d`                                        | `prs` 视图：一键跳转到 `Files changed` 标签页                                                                    |
| `t`                                        | `prs` 视图：在 `PR Checks` 与 `Post-Merge` 两阶段间切换                                                          |
| `i` / `V`                                  | `prs` 视图：发表评论（`Conversation` 下发表普通评论；`Files` 下回复线程或添加行内评论，支持 `V` 框选） |
| `x`                                        | `prs` 视图：切换当前光标所在评审评论的 Resolve / Unresolve 状态（GraphQL）                                       |
| `D`                                        | `prs` 视图：切换 PR 的 Draft / Ready for review 状态                                                             |
| `A`                                        | `prs` 视图：打开 PR 审批弹窗（Approve / Request Changes / Comment，附带草稿行内评论）                            |
| `U`                                        | `prs` 视图：同步更新落后于目标分支的 PR 分支                                                                     |
| `X`                                        | `prs` 视图：打开隔离 Worktree 交互式解冲突弹窗（`1`/`o` `2`/`t` `3`/`b`、`e` 调 `$EDITOR`、`P` 确认推送）        |
| `M`                                        | `prs` 视图：打开 PR 合并弹窗（动态匹配仓库支持的 `squash` / `merge` / `rebase` 二次确认）                        |
| `R`                                        | `runs` 视图：打开工作流重跑确认弹窗（支持 Rerun failed jobs / Rerun all jobs）                                  |
| `v`                                        | 在 `prs` 与 `runs` 视图间联动跳转（自动定位对应阶段的 Commit Run 或关联的 PR）                                   |
| `n` / `p`                                  | `prs` 视图：切换下一个 / 上一个变更文件（及 Overview）；`runs` 视图：跳转到下一个 / 上一个 Step 日志结尾        |
| `e` / `E`                                  | `runs` 视图：跳转到下一个 / 上一个失败位置                                                                       |
| `c`                                        | 复制链接（`prs` 视图复制 PR 链接；`runs` 视图复制当前 Job / Run 链接）                                           |
| `y`                                        | `runs` 视图：复制失败摘要、链接及日志片段（适合贴给 Coding Agent）                                               |
| `C`                                        | `runs` 视图：复制完整日志                                                                                        |
| `o` / `Enter`                              | 在浏览器中打开 GitHub 页面（`prs` 视图聚焦 `files` 时按 `Enter` 进入右侧 `diff` 面板）                           |
| `b` / `B`                                  | `runs` 视图：跳转到前序默认分支构建 / 返回原构建                                                                 |
| `z`                                        | 切换全屏 Diff（`prs` 视图）或全屏日志（`runs` 视图）                                                             |
| `w`                                        | `runs` 视图：切换日志自动换行（默认开启）                                                                        |
| `m`                                        | `prs` 视图：仅 open / 追踪中；`runs` 视图：仅默认分支                                                            |
| `f`                                        | `prs` 视图：仅我创建的（`@me`）；`runs` 视图：仅当前分支（`current branch`）                                     |
| `a`                                        | `prs` 视图：仅活跃追踪中；`runs` 视图：仅运行中                                                                  |
| `s`                                        | `prs` 视图（`Files`）：切换文件 `VIEWED` 状态；`runs` 视图：显示或隐藏全跳过的运行                          |
| `PgUp` / `PgDn`, `Ctrl+U` / `Ctrl+D`       | 上下滚动 Diff / 日志                                                                                             |
| `Home` / `End`                             | 回到 Diff / 日志顶部，或滚到底部 / 跟随日志末尾                                                                  |
| `Space` / `r` / `Ctrl+R`                   | 立即刷新                                                                                                         |
| `g`                                        | 打开仓库切换与搜索浮层                                                                                           |
| `1`–`4`                                    | 窄屏模式下切换聚焦面板（`prs`：`1 prs` `2 files` `3 diff`；`runs`：`1 runs` `2 jobs` `3 steps` `4 log`）        |
| `Esc`                                      | 关闭浮层、取消多行 Diff 选区或退出全屏模式                                                                       |
| `?`                                        | 打开 / 关闭快捷键帮助                                                                                            |
| `q`                                        | 退出（自动清理活动中的临时冲突 worktree）                                                                        |

## 目录结构

```text
.
├── main.go                  # CLI 参数解析与 Bubble Tea 程序入口
└── internal/
    ├── app/                 # 状态机控制器、PR 生命周期追踪、冲突与重跑编排
    ├── compare/             # 前序默认分支构建对比与 Job 增量分析
    ├── estimate/            # 三分位耗时预测与历史 Sparkline 推演
    ├── failures/            # 多测试框架失败提取与日志高亮片段生成
    ├── github/              # REST / GraphQL 客户端、Diff 解析、PR/Build 聚合与 Demo 数据源
    ├── gitworktree/         # 隔离临时 git worktree 生命周期、冲突块解析与推送
    ├── state/               # 本地仓库识别、状态持久化、剪贴板与跨平台通知
    └── tui/                 # Bubble Tea 模型、面板/Diff 渲染与交互弹窗
```

## 开发与测试

```bash
gofmt -w .
go test -race ./...
golangci-lint run ./...
```

## 许可证

本项目基于 [Apache License 2.0](./LICENSE) 开源（Copyright © 2026 x3x5g63）。
