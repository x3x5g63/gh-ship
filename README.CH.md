# gh-ship

简体中文 | [English](./README.md)

基于 Go [Bubble Tea](https://github.com/charmbracelet/bubbletea) + [Lip Gloss](https://github.com/charmbracelet/lipgloss) 构建的终端 GitHub PR 与 CI/CD
一站式交付工作台（TUI）。

在终端中以 `btop` / `lazygit` 风格的 5 面板界面，覆盖 **PR 全生命周期追踪（Merge 前 Checks 与 Merge 后 Post-Merge 部署）、PR Diff
审查与单/多行行内评论、审批合并、隔离 Worktree 交互式解冲突、工作流重跑，以及 Commit 级 `runs` 聚合监控、耗时预测与失败日志提取**。

|                   `prs` 视图（PR 生命周期 & 审查交付）                   |                  `runs` 视图（Commit 聚合 & 日志时间轴）                  |
| :----------------------------------------------------------------------: | :-----------------------------------------------------------------------: |
| ![prs](https://images.dev24hrs.top/blog/2026-12-10-4e051ea6b8c4cb78.png) | ![runs](https://images.dev24hrs.top/blog/2026-12-10-9920c437305613e7.png) |

## 特性

- **PR 全生命周期与 Merge 后流水线追踪（默认 `prs` 视图）**：
  - 左侧按 PR 列表组织，通过单次 GraphQL 查询感知冲突（`⚡`）、审批状态（`✓r` / `!r`）与跨 Fork 权限，右侧区分 **PR Checks**（合并前 `head_sha` 检查）与
    **Post-Merge**（`merge_commit_sha` 触发的默认分支部署及 `pull_request(closed)` 清理流水线）。
  - 选中的 PR 从 `open` 变为 `merged` 时自动交接到 **Post-Merge** 阶段，提供 20 秒派发等待窗并在完成后发送桌面通知；按 `[t]` 或点击阶段胶囊随时切换阶段，按
    `[v]` 切换至 `runs` 视图。
- **PR Diff 审查与行级/多行行内评论（`[d]` / `[i]` / `[V]` / `[x]`）**：
  - 按 `[d]` 进入 PR 详情与变更文件 Diff 视图（左侧为 Overview 与文件变更树，右侧渲染带行号的 Unified Diff 及已有评审评论 `💬` / `✓ [resolved]`）。
  - 聚焦 `files` 面板可用 `j`/`k`/`↑`/`↓` 选文件，按 `→`/`l`/`Enter`（或点击右侧）进入 `diff` 面板逐行移动代码光标；按 `V` 框选多行范围，按 `i` 打开行内评论弹窗（支持 `Tab` 切换立即发送或暂存 Review 草稿），光标停在已有评论行时按 `x` 可通过 GraphQL 一键 **Resolve / Unresolve**。
- **PR 审批、安全合并与工作流重跑（`[A]` / `[M]` / `[R]`）**：
  - `[A]` 提交 PR 审批（Approve / Request Changes / Comment），自动附带已暂存的草稿行内评论。
  - `[M]` 动态读取仓库允许的合并策略（`squash` / `merge` / `rebase`），展示检查与冲突就绪度并要求二次确认。
  - `[R]` 打开工作流重跑确认弹窗（同时支持 `prs` 与 `runs` 视图），支持 **`Rerun failed jobs`** 与
    **`Rerun all jobs`**（优先聚焦失败/取消的工作流以免误重跑已通过的部署流），触发后自动清理旧缓存并立即追踪新运行状态。
  - 所有远程写操作（Review、Merge、Push、Rerun）均强制弹出二次确认框。
- **隔离 Worktree 交互式解冲突（`[X]`）**：
  - 在 `/tmp` 创建与主工作区完全隔离的临时 `git worktree`，默认拉取并执行 `git merge origin/<base>`（弹窗可选 `git rebase origin/<base>` +
    `--force-with-lease`），绝不污染当前工作区分支。
  - 弹窗内预览冲突块（支持 `diff3`），可用 `1`/`o`（Ours）、`2`/`t`（Theirs）、`3`/`b`（Both）快速择边，或按 `e` 通过 `tea.ExecProcess` 挂起 TUI 唤起
    `$VISUAL`/`$EDITOR` 手动编辑，返回后自动重扫冲突标记；按 `s` 暂存已解决文件。
  - 若为跨 Fork PR，自动识别目标仓库及 `maintainer_can_modify` 权限并给出提示；全部解决后按 `P` 进入推送二次确认，推送后由 GitHub 自动触发新一轮
    CI，退出或取消时自动清理临时 worktree。
- **Commit 级构建聚合与分支图谱（`runs` 视图）**：
  - 将同一 Commit 触发的 `push`、`pull_request`、`pull_request_target`、`workflow_dispatch`、`merge_group` 工作流聚合为一条运行记录（`schedule`
    等其他触发源独立展示）。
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

| 按键                                       | 功能                                                                                                        |
| ------------------------------------------ | ----------------------------------------------------------------------------------------------------------- |
| `j` / `↓`, `k` / `↑`                       | 下一个 / 上一个 PR（或 Run）；Diff 模式下按聚焦面板选择文件或移动代码行光标；`z` 全屏模式下滚动日志         |
| `l` / `→` / `Tab`, `h` / `←` / `Shift+Tab` | 下一个 / 上一个 Job；Diff 模式下在 `prs` / `files` / `diff` 面板间切换聚焦                                  |
| `t`                                        | 在 `PR Checks` 与 `Post-Merge` 两阶段间切换                                                                 |
| `d`                                        | 切换 PR 描述与变更文件 Diff 视图                                                                            |
| `i` / `V`                                  | Diff 模式下为当前光标行（或 `V` 框选的多行范围）添加行内评论（立即发送或暂存进 Review 草稿）                |
| `x`                                        | Diff 模式下切换当前光标所在评审评论的 Resolve / Unresolve 状态（GraphQL）                                 |
| `A`                                        | 打开 PR 审批弹窗（Approve / Request Changes / Comment，附带草稿行内评论）                                   |
| `R`                                        | 打开工作流重跑确认弹窗（支持 Rerun failed jobs / Rerun all jobs，兼容 `prs` 与 `runs` 视图）                |
| `X`                                        | 打开隔离 Worktree 交互式解冲突弹窗（Merge/Rebase、`1`/`o` `2`/`t` `3`/`b`、`e` 调 `$EDITOR`、`P` 确认推送） |
| `M`                                        | 打开 PR 合并弹窗（动态匹配仓库支持的 `squash` / `merge` / `rebase` 二次确认）                               |
| `v`                                        | 切换 `prs` / `runs` 视图                                                                                    |
| `n` / `p`                                  | 跳转到下一个 / 上一个 Step 日志结尾；Diff 模式下切换下一个 / 上一个文件                                     |
| `e` / `E`                                  | 跳转到下一个 / 上一个失败位置                                                                               |
| `c`                                        | 复制当前 Job（或 Run / PR）链接                                                                             |
| `y`                                        | 复制失败摘要、链接及日志片段（适合贴给 Coding Agent）                                                       |
| `C`                                        | 复制完整日志                                                                                                |
| `o` / `Enter`                              | 在浏览器中打开 GitHub 页面（Diff 模式下聚焦 `files` 时按 `Enter` 进入右侧 `diff` 面板）                     |
| `b` / `B`                                  | 跳转到前序默认分支构建 / 返回原构建                                                                         |
| `z`                                        | 切换全屏日志（Tall log）                                                                                    |
| `w`                                        | 切换日志自动换行（默认开启）                                                                                |
| `m`                                        | `prs` 视图：仅 open / 追踪中；`runs` 视图：仅默认分支                                                       |
| `f`                                        | `prs` 视图：仅我创建的（`@me`）；`runs` 视图：仅当前分支（`current branch`）                                |
| `a`                                        | `prs` 视图：仅活跃追踪中；`runs` 视图：仅运行中                                                             |
| `s`                                        | `runs` 视图：显示或隐藏全跳过的运行                                                                         |
| `PgUp` / `PgDn`, `Ctrl+U` / `Ctrl+D`       | 上下滚动日志 / Diff                                                                                         |
| `Home` / `End`                             | 回到日志 / Diff 顶部，或跟随日志末尾                                                                        |
| `Space` / `r` / `Ctrl+R`                   | 立即刷新                                                                                                    |
| `g`                                        | 打开仓库切换与搜索浮层                                                                                      |
| `1`–`4`                                    | 窄屏模式下切换聚焦面板（prs / runs、jobs、steps、log）                                                      |
| `Esc`                                      | 关闭浮层、取消多行 Diff 选区、退出 Diff 或全屏日志                                                          |
| `?`                                        | 打开 / 关闭快捷键帮助                                                                                       |
| `q`                                        | 退出（自动清理活动中的临时冲突 worktree）                                                                   |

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
