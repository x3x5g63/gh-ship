package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/x3x5g63/gh-ship/internal/app"
	"github.com/x3x5g63/gh-ship/internal/github"
	"github.com/x3x5g63/gh-ship/internal/gitworktree"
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

type conflictEditorDoneMsg struct {
	err error
}

// Model is the root Bubble Tea model for gh-ship.
type Model struct {
	ctrl *app.Controller

	width  int
	height int

	focusPanel   string // builds, jobs, steps, log
	preTallFocus string
	tall         bool
	wrap         bool
	helpVisible  bool

	repoMenuOpen bool
	repoQuery    string
	repoSelected int
	repoScroll   int

	prTab           PRTab
	convScroll      int
	lastConvRows    int
	lastConvViewH   int
	commitIdx       int
	commitsScroll   int
	convModalOpen   bool
	convCommentBody string
	draftModalOpen  bool

	diffFileIdx         int
	diffFilesScroll     int
	diffScroll          int
	diffCursorIdx       int
	diffAnchorIdx       int
	lastPatchLen        int
	ensureCursorVisible bool
	lastDiffRows        int
	lastDiffViewH       int

	reviewModalOpen bool
	reviewEventIdx  int
	reviewComment   string

	draftComments     map[int][]github.PRComment
	inlineModalOpen   bool
	inlineMode        InlineCommentMode
	inlineReplyThread *github.PRComment
	inlineCommentBody string
	inlineTarget      github.PRComment

	mergeModalOpen    bool
	mergeMethodIdx    int
	mergeTitle        string
	updateModalOpen   bool
	rerunModalOpen    bool
	rerunModeIdx      int
	conflictModalOpen bool
	conflictModal     ConflictModalState
	modalRect         Rect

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
		ctrl:          ctrl,
		focusPanel:    "builds",
		prTab:         PRTabConversation,
		wrap:          true,
		diffFileIdx:   0,
		diffAnchorIdx: -1,
		draftComments: make(map[int][]github.PRComment),
		logFollow:     true,
		logHighlight:  -1,
		failureIndex:  -1,
		repoMenuOpen:  ctrl.Repo == "",
	}
}

func (m *Model) toggleTall() {
	if !m.tall {
		m.preTallFocus = m.focusPanel
		m.tall = true
		m.focusPanel = "log"
		return
	}
	m.exitTall()
}

func (m *Model) exitTall() {
	m.tall = false
	if m.preTallFocus != "" {
		m.focusPanel = m.preTallFocus
		m.preTallFocus = ""
	}
}
func (m *Model) resetPRDiffCursor() {
	m.convScroll = 0
	m.commitIdx = 0
	m.commitsScroll = 0
	m.diffFileIdx = 0
	m.diffFilesScroll = 0
	m.diffScroll = 0
	m.diffCursorIdx = 0
	m.diffAnchorIdx = -1
}

func (m *Model) selectPRTab(tab PRTab) {
	m.prTab = tab
	switch tab {
	case PRTabFiles:
		if m.diffFileIdx < 0 {
			m.diffFileIdx = 0
		}
		if m.focusPanel != "log" {
			m.focusPanel = "steps"
		}
	default:
		if m.focusPanel != "builds" {
			m.focusPanel = "log"
		}
	}
}

func (m *Model) cyclePRTab(delta int) {
	order := []PRTab{PRTabConversation, PRTabCommits, PRTabFiles}
	idx := 0
	for i, t := range order {
		if t == m.prTab {
			idx = i
			break
		}
	}
	next := (idx + delta + len(order)) % len(order)
	m.selectPRTab(order[next])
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

	case conflictEditorDoneMsg:
		if msg.err != nil {
			m.showToast("editor exited: " + msg.err.Error())
		}
		return m, m.ctrl.ReloadConflictSession()
	}

	if cmd, handled := m.ctrl.HandleMsg(msg); handled {
		m.syncLogReset()
		if m.conflictModalOpen && m.conflictModal.ConfirmPush && !m.ctrl.ConflictBusy {
			if m.ctrl.ConflictSession == nil && m.ctrl.ConflictError == "" {
				m.conflictModalOpen = false
				m.conflictModal = ConflictModalState{}
			} else if m.ctrl.ConflictError != "" && m.ctrl.ConflictSession != nil && m.ctrl.ConflictSession.RemainingCount() > 0 {
				m.conflictModal.ConfirmPush = false
			}
		}
		if toast := m.ctrl.ConsumeToast(); toast != "" {
			m.showToast(toast)
		}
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

func (m *Model) switchView() tea.Cmd {
	var cmd tea.Cmd
	if m.ctrl.View == app.ViewPRs && m.prTab == PRTabCommits {
		if p, ok := m.ctrl.SelectedPRPipeline(); ok {
			if d, okD := m.ctrl.PRDetail(p.PR.Number); okD && m.commitIdx >= 0 && m.commitIdx < len(d.Commits) {
				cmd = m.ctrl.JumpToRunsForCommit(d.Commits[m.commitIdx].OID)
			}
		}
	}
	if cmd == nil {
		cmd = m.ctrl.ToggleView()
	}
	m.buildsScroll = 0
	m.focusPanel = "builds"
	m.tall = false
	m.preTallFocus = ""
	m.resetPRDiffCursor()
	m.syncLogReset()
	return cmd
}

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		m.ctrl.CleanupConflictSession()
		return m, tea.Quit
	}

	if m.repoMenuOpen {
		return m.handleRepoMenuKey(msg)
	}
	if m.conflictModalOpen {
		return m.handleConflictModalKey(msg)
	}
	if m.reviewModalOpen {
		return m.handleReviewModalKey(msg)
	}
	if m.inlineModalOpen {
		return m.handleInlineModalKey(msg)
	}
	if m.convModalOpen {
		return m.handleConvModalKey(msg)
	}
	if m.draftModalOpen {
		return m.handleDraftModalKey(msg)
	}
	if m.mergeModalOpen {
		return m.handleMergeModalKey(msg)
	}
	if m.updateModalOpen {
		return m.handleUpdateModalKey(msg)
	}
	if m.rerunModalOpen {
		return m.handleRerunModalKey(msg)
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
		m.ctrl.CleanupConflictSession()
		return m, tea.Quit
	case "?":
		m.helpVisible = !m.helpVisible
	case "esc":
		if m.tall {
			m.exitTall()
		} else if m.ctrl.View == app.ViewPRs && m.diffAnchorIdx >= 0 {
			m.diffAnchorIdx = -1
		}
	case "g":
		m.helpVisible = false
		m.repoMenuOpen = true
		m.repoQuery = ""
		m.repoSelected = 0
		m.repoScroll = 0
		return m, m.ctrl.FetchRepositories()
	case " ", "r", "ctrl+r":
		return m, m.ctrl.Refresh()

	// View & PR stage / tabs / diff / review / merge
	case "v":
		return m, m.switchView()
	case "[":
		if m.ctrl.View == app.ViewPRs {
			m.cyclePRTab(-1)
			return m, nil
		}
	case "]":
		if m.ctrl.View == app.ViewPRs {
			m.cyclePRTab(1)
			return m, nil
		}
	case "d":
		if m.ctrl.View == app.ViewPRs {
			m.selectPRTab(PRTabFiles)
			return m, nil
		}
	case "t":
		if m.ctrl.View == app.ViewPRs {
			return m, m.ctrl.TogglePRStage()
		}
	case "i":
		if m.ctrl.View == app.ViewPRs {
			if m.prTab == PRTabConversation {
				m.openConvCommentModal()
				return m, nil
			}
			if m.prTab == PRTabFiles {
				m.openInlineCommentModal()
				return m, nil
			}
		}
	case "D":
		if m.ctrl.View == app.ViewPRs {
			m.openDraftModal()
			return m, nil
		}
	case "V":
		if m.ctrl.View == app.ViewPRs && m.prTab == PRTabFiles {
			m.toggleDiffRange()
			return m, nil
		}
	case "x":
		if m.ctrl.View == app.ViewPRs && m.prTab == PRTabFiles {
			return m, m.toggleResolveThreadAtCursor()
		}
	case "A":
		if m.ctrl.View == app.ViewPRs {
			m.openReviewModal()
			return m, nil
		}
	case "M":
		if m.ctrl.View == app.ViewPRs {
			m.openMergeModal()
			return m, nil
		}
	case "U":
		if m.ctrl.View == app.ViewPRs {
			m.openUpdateBranchModal()
			return m, nil
		}
	case "X":
		if m.ctrl.View == app.ViewPRs {
			m.openConflictModal()
			return m, nil
		}
	case "R":
		if m.ctrl.View == app.ViewRuns {
			m.openRerunModal()
			return m, nil
		}

	// PR / Build navigation
	case "j":
		return m.moveList(1)
	case "k":
		return m.moveList(-1)
	case "down":
		if m.tall {
			m.scrollContentBy(1)
			return m, nil
		}
		return m.moveList(1)
	case "up":
		if m.tall {
			m.scrollContentBy(-1)
			return m, nil
		}
		return m.moveList(-1)

	// Job / Diff / PR tab panel navigation
	case "l", "right", "tab":
		if m.ctrl.View == app.ViewPRs {
			if m.prTab == PRTabFiles {
				switch m.focusPanel {
				case "builds":
					m.focusPanel = "steps"
				default:
					m.focusPanel = "log"
				}
			} else {
				m.focusPanel = "log"
			}
			return m, nil
		}
		m.focusPanel = "jobs"
		cmd := m.ctrl.MoveJob(1)
		m.syncLogReset()
		return m, cmd
	case "h", "left", "shift+tab":
		if m.ctrl.View == app.ViewPRs {
			if m.prTab == PRTabFiles {
				switch m.focusPanel {
				case "log":
					m.focusPanel = "steps"
				default:
					m.focusPanel = "builds"
				}
			} else {
				m.focusPanel = "builds"
			}
			return m, nil
		}
		m.focusPanel = "jobs"
		cmd := m.ctrl.MoveJob(-1)
		m.syncLogReset()
		return m, cmd

	// Step / Diff file navigation
	case "n":
		if m.ctrl.View == app.ViewPRs {
			if m.prTab == PRTabCommits {
				m.movePRCommit(1)
			} else {
				if m.prTab != PRTabFiles {
					m.selectPRTab(PRTabFiles)
				} else {
					m.moveDiffFile(1)
				}
			}
		} else {
			m.moveStep(1)
		}
	case "p":
		if m.ctrl.View == app.ViewPRs {
			if m.prTab == PRTabCommits {
				m.movePRCommit(-1)
			} else {
				if m.prTab != PRTabFiles {
					m.selectPRTab(PRTabFiles)
				} else {
					m.moveDiffFile(-1)
				}
			}
		} else {
			m.moveStep(-1)
		}

	// Failure navigation (runs view)
	case "e":
		if m.ctrl.View == app.ViewRuns {
			m.jumpToFailure(m.failureIndex + 1)
		}
	case "E":
		if m.ctrl.View == app.ViewRuns {
			m.jumpToFailure(m.failureIndex - 1)
		}

	// Sharing & browser
	case "c":
		m.copyLink()
	case "y":
		if m.ctrl.View == app.ViewRuns {
			m.copyFailure()
		}
	case "C":
		if m.ctrl.View == app.ViewRuns {
			m.copyFullLog()
		}
	case "enter":
		if m.ctrl.View == app.ViewPRs && m.prTab == PRTabCommits && m.focusPanel != "builds" {
			if p, ok := m.ctrl.SelectedPRPipeline(); ok {
				if d, okD := m.ctrl.PRDetail(p.PR.Number); okD && m.commitIdx >= 0 && m.commitIdx < len(d.Commits) {
					cmd := m.ctrl.JumpToRunsForCommit(d.Commits[m.commitIdx].OID)
					m.buildsScroll = 0
					m.focusPanel = "builds"
					m.tall = false
					m.preTallFocus = ""
					m.resetPRDiffCursor()
					m.syncLogReset()
					return m, cmd
				}
			}
		}
		if m.ctrl.View == app.ViewPRs && m.prTab == PRTabFiles && m.focusPanel == "steps" {
			m.focusPanel = "log"
			return m, nil
		}
		if url := m.ctrl.OpenURL(); url != "" {
			_ = state.OpenURL(context.Background(), url)
		}
	case "o":
		if url := m.ctrl.OpenURL(); url != "" {
			_ = state.OpenURL(context.Background(), url)
		}

	// Previous main comparison (runs view)
	case "b":
		if m.ctrl.View == app.ViewRuns {
			m.focusPanel = "builds"
			cmd := m.ctrl.SelectPrevious()
			m.syncLogReset()
			return m, cmd
		}
	case "B":
		if m.ctrl.View == app.ViewRuns {
			m.focusPanel = "builds"
			cmd := m.ctrl.SelectCameFrom()
			m.syncLogReset()
			return m, cmd
		}

	// View modes & filters
	case "z":
		m.toggleTall()
	case "w":
		if m.ctrl.View == app.ViewRuns {
			m.toggleWrap()
		}
	case "m":
		m.focusPanel = "builds"
		if m.ctrl.View == app.ViewPRs {
			prev := m.ctrl.SelectedPR
			cmd := m.ctrl.TogglePROpen()
			if m.ctrl.SelectedPR != prev {
				m.resetPRDiffCursor()
			}
			return m, cmd
		}
		cmd := m.ctrl.ToggleMain()
		m.syncLogReset()
		return m, cmd
	case "f":
		m.focusPanel = "builds"
		if m.ctrl.View == app.ViewPRs {
			prev := m.ctrl.SelectedPR
			cmd := m.ctrl.TogglePRMine()
			if m.ctrl.SelectedPR != prev {
				m.resetPRDiffCursor()
			}
			return m, cmd
		}
		cmd := m.ctrl.ToggleBranch()
		m.syncLogReset()
		return m, cmd
	case "a":
		m.focusPanel = "builds"
		if m.ctrl.View == app.ViewPRs {
			prev := m.ctrl.SelectedPR
			cmd := m.ctrl.TogglePRRunning()
			if m.ctrl.SelectedPR != prev {
				m.resetPRDiffCursor()
			}
			return m, cmd
		}
		cmd := m.ctrl.ToggleRunning()
		m.syncLogReset()
		return m, cmd
	case "s":
		if m.ctrl.View == app.ViewRuns {
			m.focusPanel = "builds"
			cmd := m.ctrl.ToggleSkipped()
			m.syncLogReset()
			return m, cmd
		}
		if m.ctrl.View == app.ViewPRs && m.prTab == PRTabFiles {
			return m, m.toggleFileViewed("")
		}

	// Log / Diff scrolling
	case "pgdown", "ctrl+d":
		m.scrollContentBy(max(1, m.activeViewHeight()*9/10))
	case "pgup", "ctrl+u":
		m.scrollContentBy(-max(1, m.activeViewHeight()*9/10))
	case "home":
		if m.ctrl.View == app.ViewPRs {
			switch m.prTab {
			case PRTabConversation:
				m.convScroll = 0
			case PRTabCommits:
				m.commitIdx = 0
			default:
				m.diffScroll = 0
			}
		} else {
			m.focusPanel = "log"
			m.logFollow = false
			m.ctrl.SelectStep(-1)
			m.pendingJump = &pendingLogJump{kind: jumpTop}
		}
	case "end":
		if m.ctrl.View == app.ViewPRs {
			switch m.prTab {
			case PRTabConversation:
				m.convScroll = max(0, m.lastConvRows-m.lastConvViewH)
			case PRTabCommits:
				if p, ok := m.ctrl.SelectedPRPipeline(); ok {
					if d, okD := m.ctrl.PRDetail(p.PR.Number); okD && len(d.Commits) > 0 {
						m.commitIdx = len(d.Commits) - 1
					}
				}
			default:
				m.diffScroll = max(0, m.lastDiffRows-m.lastDiffViewH)
			}
		} else {
			m.focusPanel = "log"
			m.logFollow = true
			m.ctrl.SelectStep(-1)
			m.pendingJump = &pendingLogJump{kind: jumpEnd}
		}

	// Compact-mode quick panel switches
	case "1":
		m.focusPanel = "builds"
	case "2":
		if m.ctrl.View == app.ViewPRs {
			m.selectPRTab(PRTabConversation)
			m.focusPanel = "log"
		} else {
			m.focusPanel = "jobs"
		}
	case "3":
		if m.ctrl.View == app.ViewPRs {
			m.selectPRTab(PRTabCommits)
			m.focusPanel = "log"
		} else {
			m.focusPanel = "steps"
		}
	case "4":
		if m.ctrl.View == app.ViewPRs {
			m.selectPRTab(PRTabFiles)
		} else {
			m.focusPanel = "log"
		}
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
	m.tall = false
	m.preTallFocus = ""
	m.resetPRDiffCursor()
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

	if m.reviewModalOpen || m.mergeModalOpen || m.updateModalOpen || m.inlineModalOpen || m.convModalOpen || m.draftModalOpen || m.conflictModalOpen || m.rerunModalOpen {
		if msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress && !m.modalRect.Contains(msg.X, msg.Y) {
			m.reviewModalOpen = false
			m.mergeModalOpen = false
			m.updateModalOpen = false
			m.inlineModalOpen = false
			m.convModalOpen = false
			m.draftModalOpen = false
			m.rerunModalOpen = false
			if m.conflictModalOpen && m.ctrl.ConflictSession == nil && !m.ctrl.ConflictBusy {
				m.conflictModalOpen = false
				m.ctrl.ConflictError = ""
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
		case m.regions.ConvRect.Contains(msg.X, msg.Y):
			m.scrollConvBy(delta)
		case m.regions.DiffFilesRect.Contains(msg.X, msg.Y):
			m.diffFilesScroll = max(0, m.diffFilesScroll+delta)
		case m.regions.DiffBodyRect.Contains(msg.X, msg.Y):
			m.scrollDiffBy(delta)
		default:
			m.scrollContentBy(delta)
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
			return m, m.switchView()
		case HitSelectPRTab:
			m.selectPRTab(PRTab(hb.StrVal))
			return m, nil
		case HitSelectPRCommit:
			m.focusPanel = "log"
			m.commitIdx = int(hb.IntVal)
			return m, nil
		case HitOpenConvComment:
			m.openConvCommentModal()
			return m, nil
		case HitOpenDraftModal:
			m.openDraftModal()
			return m, nil
		case HitSelectPR:
			m.focusPanel = "builds"
			cmd := m.ctrl.SelectPR(int(hb.IntVal))
			m.resetPRDiffCursor()
			return m, cmd
		case HitSelectDiffFile:
			m.focusPanel = "steps"
			m.diffFileIdx = int(hb.IntVal)
			m.diffScroll = 0
			m.diffCursorIdx = 0
			m.diffAnchorIdx = -1
			return m, nil
		case HitSelectDiffLine:
			m.focusPanel = "log"
			m.diffCursorIdx = int(hb.IntVal)
			return m, nil
		case HitOpenInlineComment:
			m.openInlineCommentModal()
			return m, nil
		case HitToggleDiffRange:
			m.toggleDiffRange()
			return m, nil
		case HitOpenReviewModal:
			m.openReviewModal()
			return m, nil
		case HitOpenMergeModal:
			m.openMergeModal()
			return m, nil
		case HitOpenUpdateBranchModal:
			m.openUpdateBranchModal()
			return m, nil
		case HitOpenConflictModal:
			m.openConflictModal()
			return m, nil
		case HitOpenRerunModal:
			m.openRerunModal()
			return m, nil
		case HitToggleResolveThread:
			return m, m.toggleResolveThreadAtCursor()
		case HitToggleFileViewed:
			return m, m.toggleFileViewed(hb.StrVal)
		case HitSelectPRStage:
			return m, m.ctrl.SelectPRStage(hb.StrVal)
		case HitTogglePRStage:
			return m, m.ctrl.TogglePRStage()
		case HitTogglePROpen:
			m.focusPanel = "builds"
			prev := m.ctrl.SelectedPR
			cmd := m.ctrl.TogglePROpen()
			if m.ctrl.SelectedPR != prev {
				m.resetPRDiffCursor()
			}
			return m, cmd
		case HitTogglePRMine:
			m.focusPanel = "builds"
			prev := m.ctrl.SelectedPR
			cmd := m.ctrl.TogglePRMine()
			if m.ctrl.SelectedPR != prev {
				m.resetPRDiffCursor()
			}
			return m, cmd
		case HitTogglePRRunning:
			m.focusPanel = "builds"
			prev := m.ctrl.SelectedPR
			cmd := m.ctrl.TogglePRRunning()
			if m.ctrl.SelectedPR != prev {
				m.resetPRDiffCursor()
			}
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
			m.toggleTall()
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

func (m *Model) moveList(delta int) (tea.Model, tea.Cmd) {
	if m.ctrl.View == app.ViewPRs {
		switch m.focusPanel {
		case "steps":
			if m.prTab == PRTabFiles {
				m.moveDiffFile(delta)
				return m, nil
			}
		case "log":
			switch m.prTab {
			case PRTabConversation:
				m.scrollConvBy(delta)
			case PRTabCommits:
				m.movePRCommit(delta)
			default:
				if m.diffFileIdx >= 0 {
					m.moveDiffCursor(delta)
				} else {
					m.scrollDiffBy(delta)
				}
			}
			return m, nil
		}
		m.focusPanel = "builds"
		prev := m.ctrl.SelectedPR
		cmd := m.ctrl.MovePR(delta)
		if m.ctrl.SelectedPR != prev {
			m.resetPRDiffCursor()
		}
		return m, cmd
	}
	m.focusPanel = "builds"
	cmd := m.ctrl.MoveBuild(delta)
	m.syncLogReset()
	return m, cmd
}

func (m *Model) movePRCommit(delta int) {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		return
	}
	d, okD := m.ctrl.PRDetail(p.PR.Number)
	if !okD || len(d.Commits) == 0 {
		return
	}
	m.focusPanel = "log"
	m.commitIdx = clampInt(m.commitIdx+delta, 0, len(d.Commits)-1)
}

func (m *Model) moveDiffFile(delta int) {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		return
	}
	files, _ := m.ctrl.PRFiles(p.PR.Number)
	m.focusPanel = "steps"
	next := clampInt(m.diffFileIdx+delta, -1, max(-1, len(files)-1))
	if next != m.diffFileIdx {
		m.diffFileIdx = next
		m.diffScroll = 0
		m.diffCursorIdx = 0
		m.diffAnchorIdx = -1
	}
}

func (m *Model) moveDiffCursor(delta int) {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		return
	}
	files, _ := m.ctrl.PRFiles(p.PR.Number)
	if m.diffFileIdx < 0 || m.diffFileIdx >= len(files) {
		m.scrollDiffBy(delta)
		return
	}
	patchLines := github.ParsePatchLines(files[m.diffFileIdx].Patch)
	if len(patchLines) == 0 {
		m.scrollDiffBy(delta)
		return
	}
	m.focusPanel = "log"
	m.diffCursorIdx = clampInt(m.diffCursorIdx+delta, 0, len(patchLines)-1)
	m.ensureCursorVisible = true
}

func (m *Model) currentDiffCommentTarget() (github.PRComment, bool) {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		return github.PRComment{}, false
	}
	files, _ := m.ctrl.PRFiles(p.PR.Number)
	return m.diffSelectionTarget(p, files)
}

func (m *Model) toggleDiffRange() {
	if _, ok := m.currentDiffCommentTarget(); !ok {
		m.diffAnchorIdx = -1
		m.showToast("move cursor to a diff code line first")
		return
	}
	if m.diffAnchorIdx >= 0 {
		m.diffAnchorIdx = -1
		return
	}
	m.focusPanel = "log"
	m.diffAnchorIdx = m.diffCursorIdx
}

func (m *Model) openInlineCommentModal() {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		return
	}
	if p.PR.State != "open" || p.PR.Merged {
		m.showToast("cannot comment on a closed or merged PR")
		return
	}
	target, ok := m.currentDiffCommentTarget()
	if !ok {
		m.showToast("select a diff code line (+/- or context) to comment")
		return
	}
	files, _ := m.ctrl.PRFiles(p.PR.Number)
	var replyPtr *github.PRComment
	mode := InlineModePost
	if th, hasTh := m.currentDiffThread(p, files); hasTh && th.ThreadID != "" {
		cp := th
		replyPtr = &cp
		mode = InlineModeReply
	}
	m.inlineModalOpen = true
	m.inlineMode = mode
	m.inlineReplyThread = replyPtr
	m.inlineCommentBody = ""
	m.inlineTarget = target
}

func (m *Model) toggleFileViewed(filePath string) tea.Cmd {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		return nil
	}
	files, _ := m.ctrl.PRFiles(p.PR.Number)
	targetPath := filePath
	if targetPath == "" {
		if m.diffFileIdx < 0 || m.diffFileIdx >= len(files) {
			m.showToast("select a changed file first")
			return nil
		}
		targetPath = files[m.diffFileIdx].Filename
	}
	viewed := false
	if d, hasD := m.ctrl.PRDetail(p.PR.Number); hasD {
		viewed = d.ViewedFiles[targetPath] == "VIEWED"
	}
	return m.ctrl.ToggleFileViewed(p.PR.Number, targetPath, !viewed)
}

func (m *Model) toggleResolveThreadAtCursor() tea.Cmd {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		return nil
	}
	if p.PR.State != "open" || p.PR.Merged {
		m.showToast("cannot resolve comments on a closed or merged PR")
		return nil
	}
	files, _ := m.ctrl.PRFiles(p.PR.Number)
	th, ok := m.currentDiffThread(p, files)
	if !ok {
		m.showToast("move cursor to a line with a review comment (💬)")
		return nil
	}
	return m.ctrl.ToggleResolveReviewThread(p.PR.Number, th.ThreadID, !th.Resolved)
}

func (m *Model) scrollConvBy(delta int) {
	m.focusPanel = "log"
	maxScroll := max(0, m.lastConvRows-m.lastConvViewH)
	m.convScroll = clampInt(m.convScroll+delta, 0, maxScroll)
}

func (m *Model) scrollDiffBy(delta int) {
	m.focusPanel = "log"
	maxScroll := max(0, m.lastDiffRows-m.lastDiffViewH)
	m.diffScroll = clampInt(m.diffScroll+delta, 0, maxScroll)
}

func (m *Model) scrollContentBy(delta int) {
	if m.ctrl.View == app.ViewPRs {
		switch m.prTab {
		case PRTabConversation:
			m.scrollConvBy(delta)
		case PRTabCommits:
			m.movePRCommit(delta)
		default:
			m.scrollDiffBy(delta)
		}
		return
	}
	m.scrollLogBy(delta)
}

func (m *Model) activeViewHeight() int {
	if m.ctrl.View == app.ViewPRs {
		if m.prTab == PRTabConversation {
			return m.lastConvViewH
		}
		return m.lastDiffViewH
	}
	return m.lastLogViewH
}

func (m *Model) openConvCommentModal() {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		return
	}
	if p.PR.State != "open" || p.PR.Merged {
		m.showToast("cannot comment on a closed or merged PR")
		return
	}
	m.convModalOpen = true
	m.convCommentBody = ""
}

func (m *Model) handleConvModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		m.convModalOpen = false
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.convModalOpen = false
		return m, nil
	case "enter":
		body := strings.TrimSpace(m.convCommentBody)
		if body == "" {
			m.showToast("comment body cannot be empty")
			return m, nil
		}
		m.convModalOpen = false
		return m, m.ctrl.PostConversationComment(p.PR.Number, body)
	case "backspace", "ctrl+h":
		runes := []rune(m.convCommentBody)
		if len(runes) > 0 {
			m.convCommentBody = string(runes[:len(runes)-1])
		}
	case "ctrl+u":
		m.convCommentBody = ""
	default:
		if len(msg.Runes) > 0 {
			m.convCommentBody += string(msg.Runes)
		}
	}
	return m, nil
}

func (m *Model) openDraftModal() {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		return
	}
	if p.PR.State != "open" || p.PR.Merged {
		m.showToast("cannot change draft state on a closed or merged PR")
		return
	}
	m.draftModalOpen = true
}

func (m *Model) handleDraftModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		m.draftModalOpen = false
		return m, nil
	}
	switch msg.String() {
	case "esc", "n", "N":
		m.draftModalOpen = false
		return m, nil
	case "enter", "y", "Y":
		m.draftModalOpen = false
		return m, m.ctrl.ToggleDraftState(p.PR.Number, !p.PR.Draft)
	}
	return m, nil
}

func (m *Model) openReviewModal() {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		return
	}
	if p.PR.State != "open" || p.PR.Merged {
		m.showToast("cannot review a closed or merged PR")
		return
	}
	m.reviewModalOpen = true
	if m.ctrl.CurrentUser != "" && strings.EqualFold(p.PR.Author, m.ctrl.CurrentUser) {
		m.reviewEventIdx = 2 // GitHub forbids Approve/Request Changes on own PR.
	} else {
		m.reviewEventIdx = 0
	}
	m.reviewComment = ""
}

func (m *Model) openMergeModal() {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		return
	}
	if p.PR.State != "open" || p.PR.Merged {
		m.showToast("PR is already closed or merged")
		return
	}
	m.mergeModalOpen = true
	m.mergeMethodIdx = 0
	m.mergeTitle = ""
}

func (m *Model) openUpdateBranchModal() {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		return
	}
	if p.PR.State != "open" || p.PR.Merged {
		m.showToast("PR is already closed or merged")
		return
	}
	m.updateModalOpen = true
}

func (m *Model) handleReviewModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		m.reviewModalOpen = false
		return m, nil
	}
	events := []string{github.ReviewApprove, github.ReviewRequestChanges, github.ReviewComment}
	switch msg.String() {
	case "esc":
		m.reviewModalOpen = false
		return m, nil
	case "tab", "right":
		m.reviewEventIdx = (m.reviewEventIdx + 1) % len(events)
	case "shift+tab", "left":
		m.reviewEventIdx = (m.reviewEventIdx - 1 + len(events)) % len(events)
	case "1":
		if m.reviewComment == "" {
			m.reviewEventIdx = 0
			return m, nil
		}
		m.reviewComment += "1"
	case "2":
		if m.reviewComment == "" {
			m.reviewEventIdx = 1
			return m, nil
		}
		m.reviewComment += "2"
	case "3":
		if m.reviewComment == "" {
			m.reviewEventIdx = 2
			return m, nil
		}
		m.reviewComment += "3"
	case "enter":
		ev := events[clampInt(m.reviewEventIdx, 0, len(events)-1)]
		comment := m.reviewComment
		drafts := append([]github.PRComment(nil), m.draftComments[p.PR.Number]...)
		if ev == github.ReviewComment && strings.TrimSpace(comment) == "" && len(drafts) == 0 {
			m.showToast("comment review needs summary text or an inline draft")
			return m, nil
		}
		delete(m.draftComments, p.PR.Number)
		m.reviewModalOpen = false
		return m, m.ctrl.SubmitReview(p.PR.Number, ev, comment, drafts)
	case "backspace", "ctrl+h":
		runes := []rune(m.reviewComment)
		if len(runes) > 0 {
			m.reviewComment = string(runes[:len(runes)-1])
		}
	case "ctrl+u":
		m.reviewComment = ""
	default:
		if len(msg.Runes) > 0 {
			m.reviewComment += string(msg.Runes)
		}
	}
	return m, nil
}

func (m *Model) handleInlineModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		m.inlineModalOpen = false
		return m, nil
	}
	modes := []InlineCommentMode{InlineModePost, InlineModeDraft}
	if m.inlineReplyThread != nil {
		modes = []InlineCommentMode{InlineModeReply, InlineModePost, InlineModeDraft}
	}
	switch msg.String() {
	case "esc":
		m.inlineModalOpen = false
		return m, nil
	case "tab", "right":
		cur := 0
		for i, md := range modes {
			if md == m.inlineMode {
				cur = i
				break
			}
		}
		m.inlineMode = modes[(cur+1)%len(modes)]
	case "shift+tab", "left":
		cur := 0
		for i, md := range modes {
			if md == m.inlineMode {
				cur = i
				break
			}
		}
		m.inlineMode = modes[(cur-1+len(modes))%len(modes)]
	case "enter":
		body := strings.TrimSpace(m.inlineCommentBody)
		if body == "" {
			m.showToast("comment body cannot be empty")
			return m, nil
		}
		cm := m.inlineTarget
		cm.Body = body
		cm.Author = m.ctrl.CurrentUser
		if cm.Author == "" {
			cm.Author = "you"
		}
		m.inlineModalOpen = false
		m.diffAnchorIdx = -1
		if m.inlineMode == InlineModeReply && m.inlineReplyThread != nil {
			return m, m.ctrl.ReplyToReviewThread(p.PR.Number, m.inlineReplyThread.ThreadID, body)
		}
		if m.inlineMode == InlineModeDraft {
			cm.Draft = true
			if m.draftComments == nil {
				m.draftComments = make(map[int][]github.PRComment)
			}
			m.draftComments[p.PR.Number] = append(m.draftComments[p.PR.Number], cm)
			m.showToast(fmt.Sprintf("added inline draft (%d pending for [A] review)", len(m.draftComments[p.PR.Number])))
			return m, nil
		}
		cm.Draft = false
		return m, m.ctrl.PostInlineComment(p.PR.Number, p.PR.HeadSHA, cm)
	case "backspace", "ctrl+h":
		runes := []rune(m.inlineCommentBody)
		if len(runes) > 0 {
			m.inlineCommentBody = string(runes[:len(runes)-1])
		}
	case "ctrl+u":
		m.inlineCommentBody = ""
	default:
		if len(msg.Runes) > 0 {
			m.inlineCommentBody += string(msg.Runes)
		}
	}
	return m, nil
}

func (m *Model) handleMergeModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		m.mergeModalOpen = false
		return m, nil
	}
	methods := m.ctrl.MergePolicy.AllowedMethods()
	switch msg.String() {
	case "esc":
		m.mergeModalOpen = false
		return m, nil
	case "tab", "right":
		m.mergeMethodIdx = (m.mergeMethodIdx + 1) % len(methods)
	case "shift+tab", "left":
		m.mergeMethodIdx = (m.mergeMethodIdx - 1 + len(methods)) % len(methods)
	case "1", "2", "3":
		idx := int(msg.String()[0] - '1')
		if m.mergeTitle == "" && idx < len(methods) {
			m.mergeMethodIdx = idx
			return m, nil
		}
		m.mergeTitle += msg.String()
	case "enter":
		if p.PR.Mergeable == "CONFLICTING" {
			m.showToast("cannot merge: resolve merge conflicts first ([X])")
			return m, nil
		}
		method := methods[clampInt(m.mergeMethodIdx, 0, len(methods)-1)]
		title := m.mergeTitle
		m.mergeModalOpen = false
		return m, m.ctrl.MergePR(p.PR.Number, method, title)
	case "X":
		if m.mergeTitle == "" {
			m.mergeModalOpen = false
			m.openConflictModal()
			return m, nil
		}
		m.mergeTitle += "X"
	case "U":
		if m.mergeTitle == "" {
			m.mergeModalOpen = false
			m.openUpdateBranchModal()
			return m, nil
		}
		m.mergeTitle += "U"
	case "backspace", "ctrl+h":
		runes := []rune(m.mergeTitle)
		if len(runes) > 0 {
			m.mergeTitle = string(runes[:len(runes)-1])
		}
	case "ctrl+u":
		m.mergeTitle = ""
	default:
		if len(msg.Runes) > 0 {
			m.mergeTitle += string(msg.Runes)
		}
	}
	return m, nil
}

func (m *Model) handleUpdateModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		m.updateModalOpen = false
		return m, nil
	}
	switch msg.String() {
	case "esc", "n", "N":
		m.updateModalOpen = false
		return m, nil
	case "X":
		if p.PR.Mergeable == "CONFLICTING" {
			m.updateModalOpen = false
			m.openConflictModal()
			return m, nil
		}
	case "enter", "y", "Y":
		if p.PR.Mergeable == "CONFLICTING" {
			m.showToast("cannot update branch: resolve merge conflicts first ([X])")
			return m, nil
		}
		m.updateModalOpen = false
		return m, m.ctrl.UpdatePRBranch(p.PR.Number, p.PR.HeadSHA)
	}
	return m, nil
}

func (m *Model) openConflictModal() {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		return
	}
	if p.PR.State != "open" || p.PR.Merged {
		m.showToast("cannot resolve conflicts on a closed or merged PR")
		return
	}
	if m.ctrl.ConflictSession != nil && m.ctrl.ConflictSession.PRNumber != p.PR.Number {
		m.ctrl.CleanupConflictSession()
	}
	m.conflictModalOpen = true
	m.conflictModal = ConflictModalState{}
	m.ctrl.ConflictError = ""
}

func (m *Model) handleConflictModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p, ok := m.ctrl.SelectedPRPipeline()
	if !ok {
		m.conflictModalOpen = false
		return m, m.ctrl.AbortConflictResolution()
	}
	if m.ctrl.ConflictBusy {
		return m, nil
	}

	sess := m.ctrl.ConflictSession
	if sess == nil {
		switch msg.String() {
		case "esc":
			m.conflictModalOpen = false
			m.ctrl.ConflictError = ""
			return m, nil
		case "tab", "shift+tab", "left", "right", "j", "k", "up", "down":
			m.conflictModal.StrategyIdx = 1 - clampInt(m.conflictModal.StrategyIdx, 0, 1)
		case "1":
			m.conflictModal.StrategyIdx = 0
		case "2":
			m.conflictModal.StrategyIdx = 1
		case "enter":
			strat := gitworktree.StrategyMerge
			if m.conflictModal.StrategyIdx == 1 {
				strat = gitworktree.StrategyRebase
			}
			return m, m.ctrl.StartConflictResolution(p.PR.Number, strat)
		}
		return m, nil
	}

	if m.conflictModal.ConfirmPush {
		switch msg.String() {
		case "esc", "n":
			m.conflictModal.ConfirmPush = false
			return m, nil
		case "enter", "y":
			return m, m.ctrl.CommitAndPushConflictResolution()
		}
		return m, nil
	}

	fileCount := len(sess.Files)
	m.conflictModal.FileIdx = clampInt(m.conflictModal.FileIdx, 0, max(0, fileCount-1))
	switch msg.String() {
	case "esc":
		m.conflictModalOpen = false
		m.conflictModal = ConflictModalState{}
		return m, m.ctrl.AbortConflictResolution()
	case "j", "down":
		if fileCount > 0 {
			m.conflictModal.FileIdx = clampInt(m.conflictModal.FileIdx+1, 0, fileCount-1)
			m.conflictModal.BlockIdx = 0
		}
	case "k", "up":
		if fileCount > 0 {
			m.conflictModal.FileIdx = clampInt(m.conflictModal.FileIdx-1, 0, fileCount-1)
			m.conflictModal.BlockIdx = 0
		}
	case "]":
		if fileCount > 0 && len(sess.Files[m.conflictModal.FileIdx].Blocks) > 0 {
			n := len(sess.Files[m.conflictModal.FileIdx].Blocks)
			m.conflictModal.BlockIdx = (m.conflictModal.BlockIdx + 1) % n
		}
	case "[":
		if fileCount > 0 && len(sess.Files[m.conflictModal.FileIdx].Blocks) > 0 {
			n := len(sess.Files[m.conflictModal.FileIdx].Blocks)
			m.conflictModal.BlockIdx = (m.conflictModal.BlockIdx - 1 + n) % n
		}
	case "1", "o":
		return m, m.applyConflictChoice(sess, gitworktree.ChoiceOurs)
	case "2", "t":
		return m, m.applyConflictChoice(sess, gitworktree.ChoiceTheirs)
	case "3", "b":
		return m, m.applyConflictChoice(sess, gitworktree.ChoiceBoth)
	case "s":
		if fileCount > 0 {
			cf := sess.Files[m.conflictModal.FileIdx]
			return m, m.ctrl.MarkConflictFileResolved(cf.Path)
		}
	case "e":
		if fileCount > 0 && sess.WorktreeDir != "" {
			cf := sess.Files[m.conflictModal.FileIdx]
			cmd := conflictEditorCommand(filepath.Join(sess.WorktreeDir, cf.Path))
			return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
				return conflictEditorDoneMsg{err: err}
			})
		}
	case "P", "enter":
		if rem := sess.RemainingCount(); rem > 0 {
			m.showToast(fmt.Sprintf("%d conflicted file(s) still unresolved", rem))
			return m, nil
		}
		m.conflictModal.ConfirmPush = true
	}
	return m, nil
}

func (m *Model) applyConflictChoice(sess *gitworktree.Session, choice gitworktree.Choice) tea.Cmd {
	if len(sess.Files) == 0 {
		return nil
	}
	cf := sess.Files[m.conflictModal.FileIdx]
	bIdx := clampInt(m.conflictModal.BlockIdx, 0, max(0, len(cf.Blocks)-1))
	if len(cf.Blocks) == 0 {
		bIdx = -1
	}
	m.conflictModal.BlockIdx = 0
	return m.ctrl.ResolveConflictChoice(cf.Path, bIdx, choice)
}

func conflictEditorCommand(filePath string) *exec.Cmd {
	editor := strings.TrimSpace(os.Getenv("VISUAL"))
	if editor == "" {
		editor = strings.TrimSpace(os.Getenv("EDITOR"))
	}
	if editor == "" {
		editor = "vi"
	}
	parts := strings.Fields(editor)
	args := append(parts[1:], filePath)
	return exec.Command(parts[0], args...)
}

func (m *Model) openRerunModal() {
	scope, ok := m.ctrl.CurrentRerunScope()
	if !ok || !scope.CanRerunAny() {
		m.showToast("no completed runs to rerun yet")
		return
	}
	m.rerunModalOpen = true
	if scope.CanRerunFailed() {
		m.rerunModeIdx = 0
	} else {
		m.rerunModeIdx = 1
	}
}

func (m *Model) handleRerunModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	scope, ok := m.ctrl.CurrentRerunScope()
	if !ok || !scope.CanRerunAny() {
		m.rerunModalOpen = false
		return m, nil
	}
	switch msg.String() {
	case "esc", "n":
		m.rerunModalOpen = false
		return m, nil
	case "tab", "shift+tab", "left", "right", "j", "k", "up", "down":
		if scope.CanRerunFailed() {
			m.rerunModeIdx = 1 - clampInt(m.rerunModeIdx, 0, 1)
		} else {
			m.rerunModeIdx = 1
		}
	case "1":
		if scope.CanRerunFailed() {
			m.rerunModeIdx = 0
		}
	case "2":
		m.rerunModeIdx = 1
	case "enter", "y":
		failedOnly := m.rerunModeIdx == 0 && scope.CanRerunFailed()
		targets := scope.AllRuns
		if failedOnly {
			targets = scope.FailedRuns
		}
		ids := make([]int64, 0, len(targets))
		for _, r := range targets {
			ids = append(ids, r.ID)
		}
		m.rerunModalOpen = false
		return m, m.ctrl.RerunRuns(ids, scope.Build.FullSHA, failedOnly)
	}
	return m, nil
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
	m.modalRect = Rect{}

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
	if m.inlineModalOpen {
		if p, ok := m.ctrl.SelectedPRPipeline(); ok {
			m.hits = m.hits[:0]
			view, mr := RenderInlineCommentModal(bg, p, m.inlineTarget, m.inlineReplyThread, m.inlineCommentBody, m.inlineMode, m.ctrl.PRMutating, w, h)
			m.modalRect = mr
			return view
		}
	}
	if m.convModalOpen {
		if p, ok := m.ctrl.SelectedPRPipeline(); ok {
			m.hits = m.hits[:0]
			view, mr := RenderConversationCommentModal(bg, p, m.convCommentBody, m.ctrl.PRMutating, w, h)
			m.modalRect = mr
			return view
		}
	}
	if m.draftModalOpen {
		if p, ok := m.ctrl.SelectedPRPipeline(); ok {
			m.hits = m.hits[:0]
			view, mr := RenderDraftModal(bg, p, m.ctrl.PRMutating, w, h)
			m.modalRect = mr
			return view
		}
	}
	if m.reviewModalOpen {
		if p, ok := m.ctrl.SelectedPRPipeline(); ok {
			m.hits = m.hits[:0]
			selfPR := m.ctrl.CurrentUser != "" && strings.EqualFold(p.PR.Author, m.ctrl.CurrentUser)
			view, mr := RenderReviewModal(bg, p, m.reviewEventIdx, m.reviewComment, len(m.draftComments[p.PR.Number]), selfPR, m.ctrl.PRMutating, w, h)
			m.modalRect = mr
			return view
		}
	}
	if m.conflictModalOpen {
		if p, ok := m.ctrl.SelectedPRPipeline(); ok {
			m.hits = m.hits[:0]
			view, mr := RenderConflictModal(bg, p, m.ctrl.ConflictSession, m.conflictModal, m.ctrl.ConflictBusy, m.ctrl.ConflictError, w, h)
			m.modalRect = mr
			return view
		}
	}
	if m.rerunModalOpen {
		if scope, ok := m.ctrl.CurrentRerunScope(); ok {
			var prPtr *github.PRPipeline
			if p, okPR := m.ctrl.SelectedPRPipeline(); okPR {
				prPtr = &p
			}
			m.hits = m.hits[:0]
			view, mr := RenderRerunModal(bg, m.ctrl.View, prPtr, m.ctrl.PRStage, scope, m.rerunModeIdx, m.ctrl.Rerunning, w, h)
			m.modalRect = mr
			return view
		}
	}
	if m.mergeModalOpen {
		if p, ok := m.ctrl.SelectedPRPipeline(); ok {
			m.hits = m.hits[:0]
			var basePtr *github.Build
			if b, okBase := m.ctrl.LatestBranchBuild(p.PR.BaseRef); okBase {
				basePtr = &b
			}
			view, mr := RenderMergeModal(bg, p, basePtr, m.ctrl.MergePolicy, m.mergeMethodIdx, m.mergeTitle, m.ctrl.PRMutating, w, h)
			m.modalRect = mr
			return view
		}
	}
	if m.updateModalOpen {
		if p, ok := m.ctrl.SelectedPRPipeline(); ok {
			m.hits = m.hits[:0]
			var basePtr *github.Build
			if b, okBase := m.ctrl.LatestBranchBuild(p.PR.BaseRef); okBase {
				basePtr = &b
			}
			view, mr := RenderUpdateBranchModal(bg, p, basePtr, m.ctrl.PRMutating, w, h)
			m.modalRect = mr
			return view
		}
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
		if m.ctrl.View == app.ViewPRs {
			buildsW = clampInt(int(float64(w)*0.19), 26, 34)
		}
		buildsRect := Rect{X: 0, Y: y, W: buildsW, H: remH}
		m.regions.BuildsRect = buildsRect
		leftCol := renderLeft(buildsRect)

		rightW := w - buildsW
		var rightCol string
		if !hasSummary {
			rightCol = strings.Repeat(strings.Repeat(" ", rightW)+"\n", remH-1) + strings.Repeat(" ", rightW)
		} else if m.tall {
			if m.ctrl.View == app.ViewPRs {
				p, _ := m.ctrl.SelectedPRPipeline()
				detail, hasDetail := m.ctrl.PRDetail(p.PR.Number)
				switch m.prTab {
				case PRTabCommits:
					cr := Rect{X: buildsW, Y: y, W: rightW, H: remH}
					m.regions.CommitsRect = cr
					rightCol = m.renderPRCommitsPanel(cr, p, detail, hasDetail, &m.hits)
				case PRTabFiles:
					files, _ := m.ctrl.PRFiles(p.PR.Number)
					diffRect := Rect{X: buildsW, Y: y, W: rightW, H: remH}
					m.regions.DiffBodyRect = diffRect
					rightCol = m.renderDiffBodyPanel(diffRect, p, files, &m.hits)
				default:
					cr := Rect{X: buildsW, Y: y, W: rightW, H: remH}
					m.regions.ConvRect = cr
					rightCol = m.renderPRConversationPanel(cr, p, detail, hasDetail, true, &m.hits)
				}
			} else {
				logRect := Rect{X: buildsW, Y: y, W: rightW, H: remH}
				m.regions.LogRect = logRect
				rightCol, _ = m.renderLogPanel(logRect, &m.hits)
			}
		} else if m.ctrl.View == app.ViewPRs {
			p, _ := m.ctrl.SelectedPRPipeline()
			detail, hasDetail := m.ctrl.PRDetail(p.PR.Number)
			prH := 5
			bottomH := max(6, remH-prH)
			prRect := Rect{X: buildsW, Y: y, W: rightW, H: prH}
			m.regions.BuildRect = prRect
			prView := renderSummary(prRect)

			botY := y + prH
			var botView string
			switch m.prTab {
			case PRTabCommits:
				cr := Rect{X: buildsW, Y: botY, W: rightW, H: bottomH}
				m.regions.CommitsRect = cr
				botView = m.renderPRCommitsPanel(cr, p, detail, hasDetail, &m.hits)
			case PRTabFiles:
				files, _ := m.ctrl.PRFiles(p.PR.Number)
				filesW := clampInt(int(float64(rightW)*0.29), 24, 38)
				diffW := rightW - filesW
				filesRect := Rect{X: buildsW, Y: botY, W: filesW, H: bottomH}
				diffRect := Rect{X: buildsW + filesW, Y: botY, W: diffW, H: bottomH}
				m.regions.DiffFilesRect = filesRect
				m.regions.DiffBodyRect = diffRect
				filesView := m.renderDiffFilesPanel(filesRect, p, files, &m.hits)
				diffView := m.renderDiffBodyPanel(diffRect, p, files, &m.hits)
				botView = lipgloss.JoinHorizontal(lipgloss.Top, filesView, diffView)
			default:
				convRect := Rect{X: buildsW, Y: botY, W: rightW, H: bottomH}
				m.regions.ConvRect = convRect
				botView = m.renderPRConversationPanel(convRect, p, detail, hasDetail, true, &m.hits)
			}
			rightCol = lipgloss.JoinVertical(lipgloss.Left, prView, botView)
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
		if m.ctrl.View == app.ViewPRs {
			if !hasSummary || (!m.tall && m.focusPanel == "builds") {
				r := Rect{X: 0, Y: y, W: w, H: remH}
				m.regions.BuildsRect = r
				pane = renderLeft(r)
			} else {
				p, _ := m.ctrl.SelectedPRPipeline()
				detail, hasDetail := m.ctrl.PRDetail(p.PR.Number)
				switch m.prTab {
				case PRTabCommits:
					cr := Rect{X: 0, Y: y, W: w, H: remH}
					m.regions.CommitsRect = cr
					pane = m.renderPRCommitsPanel(cr, p, detail, hasDetail, &m.hits)
				case PRTabFiles:
					files, _ := m.ctrl.PRFiles(p.PR.Number)
					if m.tall || m.focusPanel == "log" {
						dr := Rect{X: 0, Y: y, W: w, H: remH}
						m.regions.DiffBodyRect = dr
						pane = m.renderDiffBodyPanel(dr, p, files, &m.hits)
					} else {
						fr := Rect{X: 0, Y: y, W: w, H: remH}
						m.regions.DiffFilesRect = fr
						pane = m.renderDiffFilesPanel(fr, p, files, &m.hits)
					}
				default:
					cr := Rect{X: 0, Y: y, W: w, H: remH}
					m.regions.ConvRect = cr
					pane = m.renderPRConversationPanel(cr, p, detail, hasDetail, true, &m.hits)
				}
			}
		} else if m.tall || m.focusPanel == "log" {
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
