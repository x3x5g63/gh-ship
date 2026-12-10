# gh-ship

基于 Go（[Bubble Tea](https://github.com/charmbracelet/bubbletea) + [Lip Gloss](https://github.com/charmbracelet/lipgloss)实现的终端GitHub工具（TUI）.

在终端中以 `btop` / `lazygit` 风格的 5 面板界面实时跟踪仓库的 Commit 级构建进度、耗时预测、前序构建对比、Jobs 时间轴、分步增量日志与测试失败定位。

## 特性

- **Commit 级构建聚合与分支图谱**：将同一 Commit 触发的 `push`、`pull_request`、`pull_request_target`、`workflow_dispatch`、`merge_group` 工作流聚合为一条
  Build（`schedule` 等其他触发源独立展示），左侧以 `git log --graph` 风格区分默认分支与特性分支，支持 `[m]` 默认分支、`[f]` 当前分支、`[a]` 运行中、`[s]`
  已跳过筛选。
- **耗时预测与历史 Sparkline**：基于最近同类成功构建的 Job 耗时与隐式依赖关系进行三分位（Q25 / Median /
  Q75）前向推演，展示预计剩余时间、区间进度条与可点击的历史耗时 Sparkline，并可推算尚未创建的预期 Job（如 `deploy`）。
- **前序主分支对比（`[b]` / `[B]`）**：自动对比更早的最近一次默认分支构建，在摘要行、Jobs 时间轴基准线（`▁`）与右侧增量列标记 `broke` / `fixed` / `slower` /
  `faster` / `new` / `gone`。
- **Jobs 统一时间轴**：按时间轴横向对齐展示已完成（`█`）、预计剩余（`▒`）、慢分位尾段（`╌`）与 `now` 指针，自动折叠跳过的 Job。
- **增量日志与多框架失败提取**：
  - 运行中按已完成的 Step 增量拉取日志并映射行号，结束后加载完整日志。
  - 自动解析 **RSpec**、**Cucumber**、**Minitest**、**pytest**、**Jest**、**Go test (`--- FAIL:`)** 与 **`##[error]`**
    注解（无匹配时回退至退出码行），在日志顶部生成可点击的失败摘要并高亮失败块。
- **一键分享与跨平台集成**：
  - `[c]` 复制 Job 链接、`[y]` 复制面向 Coding Agent 的失败摘要与上下文、`[C]` 复制完整日志（支持 `pbcopy` / `wl-copy` / `xclip` / `xsel` 与 `OSC 52`
    终端剪贴板）。
  - `[o]` / `Enter` 在浏览器中打开对应 Job/Step；运行中的构建完成时发送跨平台桌面通知（macOS `osascript` / Linux `notify-send`，可通过 `--no-notify` 关闭）。
- **终端原生适配**：
  - 纯 ANSI 16 色配色，自动融入终端现有主题（深浅色及透明背景）。
  - 宽屏（`>= 100×30`）呈现完整 5 面板；窄屏/分屏自动切换为紧凑标签页（`[1]`–`[4]`）配合 `[z]` 全屏日志。
  - 全功能键盘快捷键 + 终端鼠标点击与滚轮支持。

## 环境要求

- Go `1.27+`（源码构建）
- GitHub 鉴权（任选其一）：
  - 已登录的 [`gh`](https://cli.github.com/) CLI（`gh auth login`，同时支持 `mise` 安装路径 `~/.local/share/mise/shims/gh`）
  - 环境变量 `GH_TOKEN` 或 `GITHUB_TOKEN`

## 安装与运行

```bash
# 从源码编译安装
go build -o gh-ship .

# 或直接运行
go run .
```

### 常用命令

```bash
gh-ship                                # 自动识别当前目录 git remote，否则打开上次仓库或仓库选择菜单
gh-ship owner/repo                     # 监控指定仓库
gh-ship owner/repo --sha 4f1c2ab       # 定位到指定 Commit 的构建（较老的提交需传完整 40 位 SHA）
gh-ship --demo                         # 离线演示模式（模拟 acme/storefront 动态构建与失败日志）
gh-ship --no-notify                    # 关闭构建完成桌面通知
```

## 快捷键

界面上的 `[key]` 标签与列表行均支持鼠标点击与滚轮操作，键盘采用全局无模式快捷键：

| 按键                                       | 功能                                                            |
| ------------------------------------------ | --------------------------------------------------------------- |
| `j` / `↓`, `k` / `↑`                       | 下一个 / 上一个 Build（在 `z` 全屏日志模式下 `↑`/`↓` 滚动日志） |
| `l` / `→` / `Tab`, `h` / `←` / `Shift+Tab` | 下一个 / 上一个 Job                                             |
| `n` / `p`                                  | 跳转到下一个 / 上一个 Step 日志结尾                             |
| `e` / `E`                                  | 跳转到下一个 / 上一个失败位置                                   |
| `c`                                        | 复制当前 Job（或 Run）链接                                      |
| `y`                                        | 复制失败摘要、链接及日志片段（适合贴给 Coding Agent）           |
| `C`                                        | 复制完整日志                                                    |
| `o` / `Enter`                              | 在浏览器中打开 GitHub 页面（定位到当前 Step）                   |
| `b` / `B`                                  | 跳转到前序默认分支构建 / 返回原构建                             |
| `z`                                        | 切换全屏日志（Tall log）                                        |
| `w`                                        | 切换日志自动换行（默认开启）                                    |
| `m`                                        | 仅显示默认分支构建                                              |
| `f`                                        | 仅显示当前分支构建（`current branch`）                          |
| `a`                                        | 仅显示运行中的构建                                              |
| `s`                                        | 显示或隐藏全跳过的构建                                          |
| `PgUp` / `PgDn`, `Ctrl+U` / `Ctrl+D`       | 上下滚动日志                                                    |
| `Home` / `End`                             | 回到日志顶部 / 跟随日志末尾                                     |
| `Space` / `r` / `Ctrl+R`                   | 立即刷新                                                        |
| `g`                                        | 打开仓库切换与搜索浮层                                          |
| `1`–`4`                                    | 窄屏模式下切换聚焦面板（builds / jobs / steps / log）           |
| `Esc`                                      | 关闭浮层或退出全屏日志                                          |
| `?`                                        | 打开 / 关闭快捷键帮助                                           |
| `q`                                        | 退出                                                            |

## 开发与测试

```bash
go test -race ./...
golangci-lint run ./...
```
