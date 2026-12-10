package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/x3x5g63/gh-ship/internal/app"
	"github.com/x3x5g63/gh-ship/internal/state"
)

type logJumpKind int

const (
	jumpFailure logJumpKind = iota
	jumpStepEnd
	jumpTop
	jumpEnd
	jumpLineTop
)

type pendingLogJump struct {
	kind    logJumpKind
	lineIdx int
	context int
}

type uiTickMsg struct{}

// Model is the root Bubble Tea model for gh-ship.
type Model struct {
	ctrl *app.Controller

	width  int
	height int

	focusPanel  string // builds, jobs, steps, log
	tall        bool
	wrap        bool
	helpVisible bool

	repoMenuOpen  bool
	repoQuery     string
	repoSelected  int
	repoScroll    int
	lastResetSeen int
	spinner       int
	toastMsg      string
	toastUntil    time.Time

	buildsScroll    int
	jobsScroll      int
	stepsScroll     int
	logScroll       int
	logFollow       bool
	logHighlight    int
	failureIndex    int
	lastLogRows     int
	lastLogViewH    int
	lastReadingStep int
	pendingJump     *pendingLogJump

	hits     []Hitbox
	repoHit  []RepoMenuHit
	repoRect Rect
	regions  LayoutRegions
}

// NewModel creates the Bubble Tea TUI model wrapping a Controller.
func NewModel(ctrl *app.Controller) *Model {
	return &Model{
		ctrl:         ctrl,
		focusPanel:   "builds",
		wrap:         true,
		logFollow:    true,
		logHighlight: -1,
		failureIndex: -1,
		repoMenuOpen: ctrl.Repo == "",
	}
}

func scheduleUITick() tea.Cmd {
	return tea.Tick(200*time.Millisecond, func(time.Time) tea.Msg {
		return uiTickMsg{}
	})
}

// Init kicks off initial data fetching and UI ticker.
func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.ctrl.Init(), scheduleUITick()}
	if m.repoMenuOpen {
		cmds = append(cmds, m.ctrl.FetchRepositories())
	}
	return tea.Batch(cmds...)
}

// Update handles terminal sizing, async controller responses, timers, keyboard, and mouse input.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case uiTickMsg:
		m.spinner = (m.spinner + 1) % len(spinnerFrames)
		if m.ctrl.Estimate.Active {
			m.ctrl.ComputeEstimate()
		}
		if m.toastMsg != "" && time.Now().After(m.toastUntil) {
			m.toastMsg = ""
		}
		return m, scheduleUITick()

	case tea.KeyMsg:
		return m.handleKey(msg)

	case tea.MouseMsg:
		return m.handleMouse(msg)
	}

	if cmd, handled := m.ctrl.HandleMsg(msg); handled {
		m.syncLogReset()
		return m, cmd
	}
	return m, nil
}

func (m *Model) syncLogReset() {
	if m.ctrl.LogResetSeq == m.lastResetSeen {
		return
	}
	m.lastResetSeen = m.ctrl.LogResetSeq
	m.logHighlight = -1
	m.failureIndex = -1
	job, hasJob := m.ctrl.SelectedJob()
	if len(m.ctrl.Failures) > 0 && hasJob && job.State == "failure" {
		m.jumpToFailure(0)
	} else {
		m.logFollow = true
		m.pendingJump = &pendingLogJump{kind: jumpEnd}
	}
}

func (m *Model) showToast(msg string) {
	m.toastMsg = msg
	m.toastUntil = time.Now().Add(2200 * time.Millisecond)
}

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}

	if m.repoMenuOpen {
		return m.handleRepoMenuKey(msg)
	}
	if m.helpVisible {
		switch msg.String() {
		case "esc", "?", "q":
			m.helpVisible = false
		}
		return m, nil
	}

	key := msg.String()
	switch key {
	case "q":
		return m, tea.Quit
	case "?":
		m.helpVisible = !m.helpVisible
	case "esc":
		m.tall = false
	case "g":
		m.helpVisible = false
		m.repoMenuOpen = true
		m.repoQuery = ""
		m.repoSelected = 0
		m.repoScroll = 0
		return m, m.ctrl.FetchRepositories()
	case " ", "r", "ctrl+r":
		return m, m.ctrl.Refresh()

	// View & PR stage switching
	case "v":
		cmd := m.ctrl.ToggleView()
		m.buildsScroll = 0
		m.syncLogReset()
		return m, cmd
	case "t":
		if m.ctrl.View == app.ViewPRs {
			cmd := m.ctrl.TogglePRStage()
			m.syncLogReset()
			return m, cmd
		}

	// PR / Build navigation
	case "j":
		m.focusPanel = "builds"
		var cmd tea.Cmd
		if m.ctrl.View == app.ViewPRs {
			cmd = m.ctrl.MovePR(1)
		} else {
			cmd = m.ctrl.MoveBuild(1)
		}
		m.syncLogReset()
		return m, cmd
	case "k":
		m.focusPanel = "builds"
		var cmd tea.Cmd
		if m.ctrl.View == app.ViewPRs {
			cmd = m.ctrl.MovePR(-1)
		} else {
			cmd = m.ctrl.MoveBuild(-1)
		}
		m.syncLogReset()
		return m, cmd
	case "down":
		if m.tall {
			m.scrollLogBy(1)
			return m, nil
		}
		m.focusPanel = "builds"
		var cmd tea.Cmd
		if m.ctrl.View == app.ViewPRs {
			cmd = m.ctrl.MovePR(1)
		} else {
			cmd = m.ctrl.MoveBuild(1)
		}
		m.syncLogReset()
		return m, cmd
	case "up":
		if m.tall {
			m.scrollLogBy(-1)
			return m, nil
		}
		m.focusPanel = "builds"
		var cmd tea.Cmd
		if m.ctrl.View == app.ViewPRs {
			cmd = m.ctrl.MovePR(-1)
		} else {
			cmd = m.ctrl.MoveBuild(-1)
		}
		m.syncLogReset()
		return m, cmd

	// Job navigation
	case "l", "right", "tab":
		m.focusPanel = "jobs"
		cmd := m.ctrl.MoveJob(1)
		m.syncLogReset()
		return m, cmd
	case "h", "left", "shift+tab":
		m.focusPanel = "jobs"
		cmd := m.ctrl.MoveJob(-1)
		m.syncLogReset()
		return m, cmd

	// Step navigation
	case "n":
		m.moveStep(1)
	case "p":
		m.moveStep(-1)

	// Failure navigation
	case "e":
		m.jumpToFailure(m.failureIndex + 1)
	case "E":
		m.jumpToFailure(m.failureIndex - 1)

	// Sharing & browser
	case "c":
		m.copyLink()
	case "y":
		m.copyFailure()
	case "C":
		m.copyFullLog()
	case "o", "enter":
		if url := m.ctrl.OpenURL(); url != "" {
			_ = state.OpenURL(context.Background(), url)
		}

	// Previous main comparison
	case "b":
		m.focusPanel = "builds"
		cmd := m.ctrl.SelectPrevious()
		m.syncLogReset()
		return m, cmd
	case "B":
		m.focusPanel = "builds"
		cmd := m.ctrl.SelectCameFrom()
		m.syncLogReset()
		return m, cmd

	// View modes & filters
	case "z":
		m.tall = !m.tall
		if m.tall {
			m.focusPanel = "log"
		}
	case "w":
		m.toggleWrap()
	case "m":
		m.focusPanel = "builds"
		var cmd tea.Cmd
		if m.ctrl.View == app.ViewPRs {
			cmd = m.ctrl.TogglePROpen()
		} else {
			cmd = m.ctrl.ToggleMain()
		}
		m.syncLogReset()
		return m, cmd
	case "f":
		m.focusPanel = "builds"
		var cmd tea.Cmd
		if m.ctrl.View == app.ViewPRs {
			cmd = m.ctrl.TogglePRMine()
		} else {
			cmd = m.ctrl.ToggleBranch()
		}
		m.syncLogReset()
		return m, cmd
	case "a":
		m.focusPanel = "builds"
		var cmd tea.Cmd
		if m.ctrl.View == app.ViewPRs {
			cmd = m.ctrl.TogglePRRunning()
		} else {
			cmd = m.ctrl.ToggleRunning()
		}
		m.syncLogReset()
		return m, cmd
	case "s":
		if m.ctrl.View == app.ViewBuilds {
			m.focusPanel = "builds"
			cmd := m.ctrl.ToggleSkipped()
			m.syncLogReset()
			return m, cmd
		}

	// Log scrolling
	case "pgdown", "ctrl+d":
		m.scrollLogBy(max(1, m.lastLogViewH*9/10))
	case "pgup", "ctrl+u":
		m.scrollLogBy(-max(1, m.lastLogViewH*9/10))
	case "home":
		m.focusPanel = "log"
		m.logFollow = false
		m.ctrl.SelectStep(-1)
		m.pendingJump = &pendingLogJump{kind: jumpTop}
	case "end":
		m.focusPanel = "log"
		m.logFollow = true
		m.ctrl.SelectStep(-1)
		m.pendingJump = &pendingLogJump{kind: jumpEnd}

	// Compact-mode quick panel switches
	case "1":
		m.focusPanel = "builds"
	case "2":
		m.focusPanel = "jobs"
	case "3":
		m.focusPanel = "steps"
	case "4":
		m.focusPanel = "log"
	}
	return m, nil
}

func (m *Model) handleRepoMenuKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	shown := FilterRepositories(m.ctrl.Repositories, m.repoQuery)
	switch msg.String() {
	case "esc":
		if m.ctrl.Repo != "" {
			m.repoMenuOpen = false
		}
		return m, nil
	case "enter":
		if m.repoSelected >= 0 && m.repoSelected < len(shown) {
			return m.pickRepo(shown[m.repoSelected].Name)
		}
		return m, nil
	case "down", "ctrl+n", "ctrl+j":
		if len(shown) > 0 {
			m.repoSelected = clampInt(m.repoSelected+1, 0, len(shown)-1)
		}
	case "up", "ctrl+p", "ctrl+k":
		if len(shown) > 0 {
			m.repoSelected = clampInt(m.repoSelected-1, 0, len(shown)-1)
		}
	case "pgdown":
		if len(shown) > 0 {
			m.repoSelected = clampInt(m.repoSelected+10, 0, len(shown)-1)
		}
	case "pgup":
		if len(shown) > 0 {
			m.repoSelected = clampInt(m.repoSelected-10, 0, len(shown)-1)
		}
	case "backspace", "ctrl+h":
		runes := []rune(m.repoQuery)
		if len(runes) > 0 {
			m.repoQuery = string(runes[:len(runes)-1])
			m.repoSelected = 0
		}
	case "ctrl+u":
		m.repoQuery = ""
		m.repoSelected = 0
	default:
		if len(msg.Runes) > 0 {
			m.repoQuery += string(msg.Runes)
			m.repoSelected = 0
		}
	}
	return m, nil
}

func (m *Model) pickRepo(name string) (tea.Model, tea.Cmd) {
	m.repoMenuOpen = false
	m.focusPanel = "builds"
	cmd := m.ctrl.Show(name, "")
	m.syncLogReset()
	return m, cmd
}

func (m *Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.repoMenuOpen {
		shown := FilterRepositories(m.ctrl.Repositories, m.repoQuery)
		switch msg.Button {
		case tea.MouseButtonWheelDown:
			if len(shown) > 0 {
				m.repoSelected = clampInt(m.repoSelected+1, 0, len(shown)-1)
			}
			return m, nil
		case tea.MouseButtonWheelUp:
			if len(shown) > 0 {
				m.repoSelected = clampInt(m.repoSelected-1, 0, len(shown)-1)
			}
			return m, nil
		case tea.MouseButtonLeft:
			if msg.Action == tea.MouseActionPress {
				if !m.repoRect.Contains(msg.X, msg.Y) {
					if m.ctrl.Repo != "" {
						m.repoMenuOpen = false
					}
					return m, nil
				}
				for _, rh := range m.repoHit {
					if msg.Y == rh.Y {
						return m.pickRepo(rh.Name)
					}
				}
			}
		}
		return m, nil
	}

	if m.helpVisible {
		if msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress {
			m.helpVisible = false
		}
		return m, nil
	}

	// Wheel scrolling.
	if msg.Button == tea.MouseButtonWheelDown || msg.Button == tea.MouseButtonWheelUp {
		delta := 3
		if msg.Button == tea.MouseButtonWheelUp {
			delta = -3
		}
		switch {
		case m.regions.BuildsRect.Contains(msg.X, msg.Y):
			m.buildsScroll = max(0, m.buildsScroll+delta)
		case m.regions.JobsRect.Contains(msg.X, msg.Y):
			m.jobsScroll = max(0, m.jobsScroll+delta)
		case m.regions.StepsRect.Contains(msg.X, msg.Y):
			m.stepsScroll = max(0, m.stepsScroll+delta)
		default:
			m.scrollLogBy(delta)
		}
		return m, nil
	}

	if msg.Button != tea.MouseButtonLeft || msg.Action != tea.MouseActionPress {
		return m, nil
	}

	for _, hb := range m.hits {
		if !hb.Rect.Contains(msg.X, msg.Y) {
			continue
		}
		switch hb.Action {
		case HitRepoMenu:
			m.repoMenuOpen = true
			m.repoQuery = ""
			m.repoSelected = 0
			return m, m.ctrl.FetchRepositories()
		case HitToggleView:
			cmd := m.ctrl.ToggleView()
			m.buildsScroll = 0
			m.syncLogReset()
			return m, cmd
		case HitSelectPR:
			m.focusPanel = "builds"
			cmd := m.ctrl.SelectPR(int(hb.IntVal))
			m.syncLogReset()
			return m, cmd
		case HitSelectPRStage:
			cmd := m.ctrl.SelectPRStage(hb.StrVal)
			m.syncLogReset()
			return m, cmd
		case HitTogglePRStage:
			cmd := m.ctrl.TogglePRStage()
			m.syncLogReset()
			return m, cmd
		case HitTogglePROpen:
			m.focusPanel = "builds"
			cmd := m.ctrl.TogglePROpen()
			m.syncLogReset()
			return m, cmd
		case HitTogglePRMine:
			m.focusPanel = "builds"
			cmd := m.ctrl.TogglePRMine()
			m.syncLogReset()
			return m, cmd
		case HitTogglePRRunning:
			m.focusPanel = "builds"
			cmd := m.ctrl.TogglePRRunning()
			m.syncLogReset()
			return m, cmd
		case HitToggleMain:
			m.focusPanel = "builds"
			cmd := m.ctrl.ToggleMain()
			m.syncLogReset()
			return m, cmd
		case HitToggleBranch:
			m.focusPanel = "builds"
			cmd := m.ctrl.ToggleBranch()
			m.syncLogReset()
			return m, cmd
		case HitToggleRunning:
			m.focusPanel = "builds"
			cmd := m.ctrl.ToggleRunning()
			m.syncLogReset()
			return m, cmd
		case HitToggleSkipped:
			m.focusPanel = "builds"
			cmd := m.ctrl.ToggleSkipped()
			m.syncLogReset()
			return m, cmd
		case HitRefresh:
			return m, m.ctrl.Refresh()
		case HitHelp:
			m.helpVisible = true
		case HitSelectBuild:
			m.focusPanel = "builds"
			cmd := m.ctrl.SelectBuild(hb.StrVal)
			m.syncLogReset()
			return m, cmd
		case HitSelectJob:
			m.focusPanel = "jobs"
			cmd := m.ctrl.SelectJob(hb.IntVal)
			m.syncLogReset()
			return m, cmd
		case HitSelectStep:
			m.jumpToStep(int(hb.IntVal))
		case HitSelectFailure:
			m.jumpToFailure(int(hb.IntVal))
		case HitPrevious:
			m.focusPanel = "builds"
			cmd := m.ctrl.SelectPrevious()
			m.syncLogReset()
			return m, cmd
		case HitCameFrom:
			m.focusPanel = "builds"
			cmd := m.ctrl.SelectCameFrom()
			m.syncLogReset()
			return m, cmd
		case HitCopyLink:
			m.copyLink()
		case HitCopyFailure:
			m.copyFailure()
		case HitOpenGitHub:
			if url := m.ctrl.OpenURL(); url != "" {
				_ = state.OpenURL(context.Background(), url)
			}
		case HitToggleWrap:
			m.toggleWrap()
		case HitToggleTall:
			m.tall = !m.tall
			if m.tall {
				m.focusPanel = "log"
			}
		case HitFollowEnd:
			m.focusPanel = "log"
			m.logFollow = true
			m.ctrl.SelectStep(-1)
			m.pendingJump = &pendingLogJump{kind: jumpEnd}
		case HitFocusPanel:
			m.focusPanel = hb.StrVal
		}
		return m, nil
	}
	return m, nil
}

func (m *Model) moveStep(delta int) {
	m.focusPanel = "steps"
	from := m.ctrl.SelectedStep
	if from < 0 {
		from = m.lastReadingStep
	}
	startFrom := from
	if delta <= 0 && from < 0 {
		startFrom = len(m.ctrl.Steps)
	}
	if idx := m.ctrl.MoveStep(startFrom, delta); idx >= 0 {
		m.showStep(idx)
	}
}

func (m *Model) jumpToStep(idx int) {
	if idx < 0 || idx >= len(m.ctrl.Steps) {
		return
	}
	s := m.ctrl.Steps[idx]
	if s.Line < 0 && !s.Pending {
		return
	}
	m.focusPanel = "steps"
	m.ctrl.SelectStep(idx)
	m.showStep(idx)
}

func (m *Model) showStep(idx int) {
	if idx < 0 || idx >= len(m.ctrl.Steps) {
		return
	}
	s := m.ctrl.Steps[idx]
	if s.Line < 0 && !s.Pending {
		return
	}
	m.logHighlight = -1
	last := len(m.ctrl.LogLines) - 1
	if !s.Pending {
		last = m.ctrl.StepEnd(idx)
	}
	if s.Pending || (s.State == "running" && last >= len(m.ctrl.LogLines)-1) {
		m.logFollow = true
		m.pendingJump = &pendingLogJump{kind: jumpEnd}
		return
	}
	m.logFollow = false
	m.pendingJump = &pendingLogJump{kind: jumpStepEnd, lineIdx: last}
}

func (m *Model) jumpToFailure(index int) {
	n := len(m.ctrl.Failures)
	if n == 0 {
		return
	}
	m.focusPanel = "log"
	m.failureIndex = ((index % n) + n) % n
	f := m.ctrl.Failures[m.failureIndex]
	m.ctrl.SelectStep(-1)
	m.logFollow = false
	m.logHighlight = f.Line
	m.pendingJump = &pendingLogJump{
		kind:    jumpFailure,
		lineIdx: f.Line,
		context: min(2, max(0, f.Line-f.First)),
	}
}

func (m *Model) scrollLogBy(delta int) {
	m.focusPanel = "log"
	maxScroll := max(0, m.lastLogRows-m.lastLogViewH)
	m.logScroll = clampInt(m.logScroll+delta, 0, maxScroll)
	m.logFollow = m.logScroll >= maxScroll-1
	m.ctrl.SelectStep(-1)
}

func (m *Model) toggleWrap() {
	m.focusPanel = "log"
	m.wrap = !m.wrap
	if !m.logFollow {
		// Preserve approximate top line across wrap mode change.
		m.pendingJump = &pendingLogJump{kind: jumpLineTop, lineIdx: m.logScroll}
	}
}

func (m *Model) applyPendingLogJump(rows []LogDisplayRow, viewH int) {
	j := m.pendingJump
	m.pendingJump = nil
	if j == nil || len(rows) == 0 {
		return
	}
	maxScroll := max(0, len(rows)-viewH)
	switch j.kind {
	case jumpTop:
		m.logScroll = 0
	case jumpEnd:
		m.logScroll = maxScroll
	case jumpLineTop:
		m.logScroll = clampInt(j.lineIdx, 0, maxScroll)
	case jumpFailure:
		targetLine := max(0, j.lineIdx-j.context)
		for ri, r := range rows {
			if r.LineIdx >= targetLine {
				m.logScroll = clampInt(ri, 0, maxScroll)
				return
			}
		}
	case jumpStepEnd:
		lastRow := -1
		for ri, r := range rows {
			if r.LineIdx == j.lineIdx {
				lastRow = ri
			}
		}
		if lastRow >= 0 {
			m.logScroll = clampInt(lastRow-viewH+1, 0, maxScroll)
		}
	}
}

func (m *Model) copyLink() {
	url := m.ctrl.ShareURL()
	if url == "" {
		m.showToast("nothing to link to yet")
		return
	}
	_ = state.CopyClipboard(context.Background(), url)
	m.showToast("copied " + url)
}

func (m *Model) copyFailure() {
	report := m.ctrl.FailureReport()
	if report == "" {
		m.showToast("this job has no failure to copy")
		return
	}
	_ = state.CopyClipboard(context.Background(), report)
	m.showToast("copied the failure and its link")
}

func (m *Model) copyFullLog() {
	_ = state.CopyClipboard(context.Background(), m.ctrl.FullLogText())
	m.showToast("copied the whole log")
}

// View renders the entire TUI frame.
func (m *Model) View() string {
	w, h := m.width, m.height
	if w <= 0 || h <= 0 {
		w, h = 120, 36
	}
	if w < 40 || h < 12 {
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center,
			StyleDim.Render(fmt.Sprintf("terminal too small (%dx%d, need >=40x12)", w, h)))
	}

	m.hits = m.hits[:0]
	m.repoHit = nil
	m.repoRect = Rect{}

	bg := m.renderMainView(w, h)
	if m.repoMenuOpen {
		m.hits = m.hits[:0]
		shown := FilterRepositories(m.ctrl.Repositories, m.repoQuery)
		view, rh, modalRect := RenderRepoMenu(
			bg, m.ctrl.Repositories, shown, m.ctrl.Repo, m.repoQuery,
			m.repoSelected, m.repoScroll, m.ctrl.RepositoriesLoading,
			m.ctrl.RepositoriesError, m.ctrl.Repo == "", w, h, time.Now(),
		)
		m.repoHit = rh
		m.repoRect = modalRect
		return view
	}
	if m.helpVisible {
		m.hits = m.hits[:0]
		return RenderHelpModal(bg, w, h)
	}
	return bg
}

func (m *Model) renderMainView(w, h int) string {

	wide := w >= 100 && h >= 30
	m.regions = LayoutRegions{Wide: wide}

	var rows []string
	rows = append(rows, m.renderTopBar(w, &m.hits))
	y := 1

	if !wide && !m.tall {
		rows = append(rows, m.renderCompactTabs(w, &m.hits))
		y++
	}

	if m.ctrl.Error != "" {
		errH := 3
		errBody := StyleBad.Render(TruncateText(m.ctrl.Error, w-4))
		rows = append(rows, RenderPanel("error", "", "", ColorBad, w, errH, false, ColorBad, errBody))
		y += errH
	}

	remH := max(6, h-y)
	_, hasBuild := m.ctrl.SelectedBuild()
	_, hasPR := m.ctrl.SelectedPRPipeline()
	hasSummary := hasBuild
	if m.ctrl.View == app.ViewPRs {
		hasSummary = hasPR
	}

	renderLeft := func(r Rect) string {
		if m.ctrl.View == app.ViewPRs {
			return m.renderPRsPanel(r, &m.hits)
		}
		return m.renderBuildsPanel(r, &m.hits)
	}
	renderSummary := func(r Rect) string {
		if m.ctrl.View == app.ViewPRs {
			return m.renderPRSummaryPanel(r, &m.hits)
		}
		return m.renderBuildPanel(r, &m.hits)
	}

	if wide {
		buildsW := clampInt(int(float64(w)*0.25), 32, 42)
		buildsRect := Rect{X: 0, Y: y, W: buildsW, H: remH}
		m.regions.BuildsRect = buildsRect
		leftCol := renderLeft(buildsRect)

		rightW := w - buildsW
		var rightCol string
		if !hasSummary {
			rightCol = strings.Repeat(strings.Repeat(" ", rightW)+"\n", remH-1) + strings.Repeat(" ", rightW)
		} else if m.tall {
			logRect := Rect{X: buildsW, Y: y, W: rightW, H: remH}
			m.regions.LogRect = logRect
			rightCol, _ = m.renderLogPanel(logRect, &m.hits)
		} else {
			buildH := 6
			if hasBuild && m.ctrl.Previous.Present {
				buildH = 7
			}
			jobsH := 0
			if len(m.ctrl.Jobs) > 0 {
				jobsH = clampInt(len(m.ctrl.Jobs)+3, 5, min(11, max(5, remH/3)))
			}
			bottomH := max(6, remH-buildH-jobsH)
			if buildH+jobsH+bottomH > remH {
				jobsH = max(0, remH-buildH-bottomH)
			}

			buildRect := Rect{X: buildsW, Y: y, W: rightW, H: buildH}
			m.regions.BuildRect = buildRect
			buildView := renderSummary(buildRect)

			jobsView := ""
			if jobsH > 0 {
				jobsRect := Rect{X: buildsW, Y: y + buildH, W: rightW, H: jobsH}
				m.regions.JobsRect = jobsRect
				jobsView = m.renderJobsPanel(jobsRect, &m.hits)
			}

			stepsW := clampInt(int(float64(rightW)*0.27), 24, 36)
			logW := rightW - stepsW
			botY := y + buildH + jobsH
			stepsRect := Rect{X: buildsW, Y: botY, W: stepsW, H: bottomH}
			logRect := Rect{X: buildsW + stepsW, Y: botY, W: logW, H: bottomH}
			m.regions.StepsRect = stepsRect
			m.regions.LogRect = logRect

			// Render log first so readingStep is fresh for steps panel.
			logView, readingStep := m.renderLogPanel(logRect, &m.hits)
			stepsView := m.renderStepsPanel(stepsRect, &m.hits, readingStep)
			botView := lipgloss.JoinHorizontal(lipgloss.Top, stepsView, logView)

			var stack []string
			stack = append(stack, buildView)
			if jobsView != "" {
				stack = append(stack, jobsView)
			}
			stack = append(stack, botView)
			rightCol = lipgloss.JoinVertical(lipgloss.Left, stack...)
		}
		rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, leftCol, rightCol))
	} else {
		// Compact / narrow mode: build summary (unless tall) + focused pane.
		var pane string
		if m.tall || m.focusPanel == "log" {
			logRect := Rect{X: 0, Y: y, W: w, H: remH}
			m.regions.LogRect = logRect
			pane, _ = m.renderLogPanel(logRect, &m.hits)
		} else {
			switch m.focusPanel {
			case "builds":
				r := Rect{X: 0, Y: y, W: w, H: remH}
				m.regions.BuildsRect = r
				pane = renderLeft(r)
			case "jobs":
				if !hasSummary {
					r := Rect{X: 0, Y: y, W: w, H: remH}
					m.regions.BuildsRect = r
					pane = renderLeft(r)
				} else {
					buildH := 6
					if m.ctrl.Previous.Present {
						buildH = 7
					}
					buildH = min(buildH, max(4, remH/2))
					jobsH := max(4, remH-buildH)
					br := Rect{X: 0, Y: y, W: w, H: buildH}
					jr := Rect{X: 0, Y: y + buildH, W: w, H: jobsH}
					m.regions.BuildRect = br
					m.regions.JobsRect = jr
					pane = lipgloss.JoinVertical(lipgloss.Left,
						renderSummary(br),
						m.renderJobsPanel(jr, &m.hits),
					)
				}
			case "steps":
				r := Rect{X: 0, Y: y, W: w, H: remH}
				m.regions.StepsRect = r
				pane = m.renderStepsPanel(r, &m.hits, m.lastReadingStep)
			default:
				r := Rect{X: 0, Y: y, W: w, H: remH}
				m.regions.LogRect = r
				pane, _ = m.renderLogPanel(r, &m.hits)
			}
		}
		rows = append(rows, pane)
	}

	out := strings.Join(rows, "\n")
	if m.toastMsg != "" {
		toastBox := lipgloss.NewStyle().
			Border(lipgloss.NormalBorder()).
			BorderForeground(ColorAccent).
			Foreground(ColorAccent).
			Bold(true).
			Padding(0, 2).
			Render(TruncateText(m.toastMsg, max(10, w-10)))
		out = OverlayBottom(out, toastBox, w, 1)
	}
	return out
}
