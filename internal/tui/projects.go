package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/skzv/ccmux/internal/agent"
	"github.com/skzv/ccmux/internal/daemon"
	"github.com/skzv/ccmux/internal/project"
	"github.com/skzv/ccmux/internal/scaffold"
	"github.com/skzv/ccmux/internal/tui/components"
	"github.com/skzv/ccmux/internal/tui/styles"
)

// projectsModel is the Projects screen. Three states:
//   - listing: tree of projects with detail pane
//   - form != nil: modal for creating a new project
//   - menu != nil: modal listing the project's sessions + conversations
type projectsModel struct {
	st           styles.Styles
	km           Keymap
	projects     []project.Project
	cursor       int
	form         *newProjectFormModel
	worktreeMgr  *worktreeManagerModel
	worktreeForm *worktreeFormModel
	menu         *projectMenuModel

	// hosts is the live reachable-peer list, fed in from App on every
	// sessionsLoadedMsg. Snapshot into the form at "n"-press time so
	// the picker shows what the user was looking at.
	hosts []hostStatus

	// sessions is the live session list, fed in with hosts (SetSessions).
	sessions []daemon.SessionState

	// defaultAgent — resolved cfg.Agents.Default, pushed by App on
	// config load/reload. Selects the new-project form's agent picker
	// at open time. Empty falls back to the first installed agent.
	defaultAgent string

	// agentCommands are setup-pinned executable paths for agents that
	// may not be on this process's PATH, such as npm CLIs under nvm.
	agentCommands agent.Commands

	// root is the projects root the App lists — config.toml's, or the
	// per-run --projects override. New local projects are created here.
	root string

	// Filter state. When filterActive is true, keystrokes feed the
	// textinput and the list view shows only projects whose name
	// matches the filter (case-insensitive substring). Cursor is
	// always an index into the *visible* (filtered) list, so
	// Selected() reflects what the user sees.
	filter       textinput.Model
	filterActive bool

	// loaded flips true on the first projectsLoadedMsg, regardless of
	// whether the discovered slice was empty. Lets the renderer tell
	// "no projects found yet" (spinner) from "scan finished, the
	// projects root genuinely has none" (empty-state placeholder).
	loaded bool

	// spin animates while the projects refresh is in flight. Started
	// in newProjects so the very first frame already has motion.
	spin spinner.Model
}

func newProjects(st styles.Styles, km Keymap) projectsModel {
	ti := textinput.New()
	ti.Placeholder = tr("type to filter…")
	ti.Prompt = "/ "
	ti.CharLimit = 64
	ti.Width = 40
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(st.Semantic.Accent)
	return projectsModel{st: st, km: km, filter: ti, spin: sp}
}

// SetProjects replaces the list, keeping the selection on the same
// project. The list is sorted by mtime, so working in a project moves
// it to the top on the next refresh; keeping the cursor by index left
// it pointing at whichever project slid into that slot. Identity is
// (host, path) — the same path can exist on two machines.
func (m *projectsModel) SetProjects(p []project.Project) {
	sel := m.Selected()
	m.projects = p
	m.loaded = true
	if len(p) == 0 {
		// The empty state doesn't draw the filter prompt. A filter left
		// focused here would swallow every key (1-7, q, n, ?) into an
		// input the user can't see.
		m.exitFilter()
	}
	if sel != nil {
		host := projectHost(*sel)
		for i, v := range m.visibleProjects() {
			if v.Path == sel.Path && projectHost(v) == host {
				m.cursor = i
				return
			}
		}
	}
	m.clampCursor()
}

// SetDefaultAgent is the App-side hook that pushes cfg.Agents.Default
// into the projects model so the next "new project" form opens with
// the user's preferred agent pre-selected. Pushed on startup and on
// configReloadMsg (after the user edits Settings or config.toml).
func (m *projectsModel) SetDefaultAgent(a string) {
	m.defaultAgent = a
}

// SetProjectsRoot is called by App on startup/config reload with the
// effective projects root, so `n` creates projects where the list
// comes from.
func (m *projectsModel) SetProjectsRoot(root string) {
	m.root = root
}

// SetAgentCommands is called by App on startup/config reload so the
// new-project picker can include setup-pinned agent executables even
// when their bare binary names are not on this process's PATH.
func (m *projectsModel) SetAgentCommands(commands agent.Commands) {
	m.agentCommands = commands
}

// visibleProjects returns the slice the user actually sees: the full
// list when no filter is engaged, or the case-insensitive substring
// match against project name + path when the filter has text.
// Centralized so the renderer and Selected() can't drift.
func (m projectsModel) visibleProjects() []project.Project {
	q := strings.TrimSpace(strings.ToLower(m.filter.Value()))
	if q == "" {
		return m.projects
	}
	out := make([]project.Project, 0, len(m.projects))
	for _, p := range m.projects {
		if matchesProjectFilter(p, q) {
			out = append(out, p)
		}
	}
	return out
}

// matchesProjectFilter is the predicate behind the "/" filter:
// case-insensitive substring match on the project name. Name-only
// (not path) because every project shares a parent directory, so
// path matching makes "/s" trigger on a name like "ccmux" via the
// "/Projects/" segment of the path — not what the user typed.
// Pulled out so the test can hit it directly without standing up the
// full TUI model.
func matchesProjectFilter(p project.Project, q string) bool {
	if q == "" {
		return true
	}
	return strings.Contains(strings.ToLower(p.Name), q)
}

// Selected returns the project under the cursor in the *filtered*
// view, or nil when nothing is visible. Callers must use this rather
// than indexing the unfiltered slice directly — otherwise enter on a
// filtered list attaches to the wrong project.
func (m projectsModel) Selected() *project.Project {
	vis := m.visibleProjects()
	if m.cursor < 0 || m.cursor >= len(vis) {
		return nil
	}
	p := vis[m.cursor]
	return &p
}

func (m *projectsModel) clampCursor() {
	n := len(m.visibleProjects())
	if m.cursor >= n {
		m.cursor = max0(n - 1)
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

// FilterActive reports whether the filter input has focus. App uses
// this to route keystrokes to the textinput (otherwise typing the
// session-switch keys 1-7 would jump screens mid-filter).
func (m projectsModel) FilterActive() bool { return m.filterActive }

// capturesInput reports whether this screen has a modal/text-entry
// state that must swallow global single-key handlers. OR'd into
// App.modalCapturingText — extend this when adding a new modal to
// the Projects screen.
func (m projectsModel) capturesInput() bool {
	return m.form != nil || m.worktreeMgr != nil || m.worktreeForm != nil || m.menu != nil || m.FilterActive()
}

// enterFilter focuses the textinput. Idempotent.
func (m *projectsModel) enterFilter() {
	m.filterActive = true
	m.filter.Focus()
}

// exitFilter drops focus and clears the buffer so the next "/" starts
// from an empty prompt. Cursor is clamped back into the (now full)
// list so we don't render with cursor==42 against a 5-row pane.
func (m *projectsModel) exitFilter() {
	m.filterActive = false
	m.filter.Blur()
	m.filter.SetValue("")
	m.clampCursor()
}

// commitFilter blurs the textinput but keeps the filter text so the
// list stays filtered after Enter. The user can still see what they
// were searching for; pressing "/" again re-focuses, esc clears.
func (m *projectsModel) commitFilter() {
	m.filterActive = false
	m.filter.Blur()
}

// SetHosts is called from App so the "n" form can populate its device
// picker with reachable peers at form-open time.
func (m *projectsModel) SetHosts(h []hostStatus) {
	m.hosts = h
}

// SetSessions receives the live session list (every host's) on each
// refresh, so the detail pane can name the session a project opens —
// its path-tagged one when a same-named project elsewhere holds
// c-<project> (projectSessionName).
func (m *projectsModel) SetSessions(s []daemon.SessionState) {
	m.sessions = s
}

// Init kicks the spinner so the very first frame animates while the
// initial refreshProjectsCmd is in flight.
func (m projectsModel) Init() tea.Cmd { return m.spin.Tick }

func (m projectsModel) Update(msg tea.Msg) (projectsModel, tea.Cmd) {
	// Spinner advances only while initial discovery or the worktree modal is loading.
	if _, ok := msg.(spinner.TickMsg); ok {
		var cmds []tea.Cmd
		if !m.loaded {
			var cmd tea.Cmd
			m.spin, cmd = m.spin.Update(msg)
			cmds = append(cmds, cmd)
		}
		if m.worktreeMgr != nil && (m.worktreeMgr.loading || m.worktreeMgr.removing) {
			wm, cmd := m.worktreeMgr.Update(msg)
			m.worktreeMgr = &wm
			cmds = append(cmds, cmd)
		}
		if len(cmds) == 0 {
			return m, nil
		}
		return m, tea.Batch(cmds...)
	}

	// Async worktree messages always reach worktreeMgr even if another
	// sub-modal (like worktreeForm) is temporarily on top.
	switch msg.(type) {
	case worktreesLoadedMsg, worktreeRemovedMsg:
		if m.worktreeMgr != nil {
			wm, cmd := m.worktreeMgr.Update(msg)
			m.worktreeMgr = &wm
			return m, cmd
		}
		return m, nil
	}

	// Menu modal: lists the project's sessions + conversations. App
	// intercepts the pick/cancel messages before they reach here, so we
	// only forward unrecognized messages to the menu's own Update.
	if m.menu != nil {
		switch msg.(type) {
		case projectMenuPickMsg, projectMenuCancelMsg:
			// App handles these at the top level; forward them up.
			return m, func() tea.Msg { return msg }
		}
		mm, cmd := m.menu.Update(msg)
		m.menu = &mm
		return m, cmd
	}

	// Modal mode: route everything to the form.
	if m.form != nil {
		switch msg := msg.(type) {
		case newProjectCancelMsg:
			m.form = nil
			return m, nil
		case newProjectSubmitMsg:
			// A local name that's already taken: say so and keep the
			// form, rather than quietly starting a session in the
			// existing project as if it had just been created.
			if msg.Host == "" || msg.Host == "local" {
				if dir := localProjectDir(m.root, msg.Name); pathExists(dir) {
					m.form.err = fmt.Sprintf(tr("%s already exists — esc, then open it from the list"), summarizePath(dir))
					return m, nil
				}
			}
			// Drop the form, kick off create+session start as a tea.Cmd.
			m.form = nil
			msg.Root = m.root
			msg.Commands = m.agentCommands
			return m, createProjectCmd(msg)
		}
		f, cmd := m.form.Update(msg)
		m.form = &f
		return m, cmd
	}

	// Worktree create form modal: route keys here while open.
	if m.worktreeForm != nil {
		switch msg := msg.(type) {
		case newWorktreeCancelMsg:
			m.worktreeForm = nil
			return m, nil
		case newWorktreeSubmitMsg:
			m.worktreeForm = nil
			m.worktreeMgr = nil
			return m, func() tea.Msg { return msg }
		}
		f, cmd := m.worktreeForm.Update(msg)
		m.worktreeForm = &f
		return m, cmd
	}

	// Worktree manager modal: list, attach, create (`n`), remove (`x`).
	if m.worktreeMgr != nil {
		switch msg := msg.(type) {
		case worktreeManagerCancelMsg:
			m.worktreeMgr = nil
			return m, nil
		case worktreeManagerNewMsg:
			f := newWorktreeForm(m.st, msg.Project, m.hosts, m.agentCommands)
			m.worktreeForm = &f
			return m, textinput.Blink
		case worktreeAttachMsg:
			m.worktreeMgr = nil
			return m, func() tea.Msg { return msg }
		}
		wm, cmd := m.worktreeMgr.Update(msg)
		m.worktreeMgr = &wm
		return m, cmd
	}

	if km, ok := msg.(tea.KeyMsg); ok {
		// Filter mode: arrow keys (only — not vim j/k, which are
		// part of the alphabet the user is typing) move the cursor.
		// Esc clears the filter; App handles Enter (which calls
		// Selected() + attach), so this branch never sees Enter.
		// Every other key feeds the textinput.
		if m.filterActive {
			switch km.Type {
			case tea.KeyUp:
				if m.cursor > 0 {
					m.cursor--
				}
				return m, nil
			case tea.KeyDown:
				if m.cursor < len(m.visibleProjects())-1 {
					m.cursor++
				}
				return m, nil
			}
			var cmd tea.Cmd
			before := m.filter.Value()
			m.filter, cmd = m.filter.Update(msg)
			if m.filter.Value() != before {
				// A new query starts at its top match, so "/name" then
				// Enter opens the first row on screen rather than
				// whatever slid under the old cursor index.
				m.cursor = 0
			}
			m.clampCursor()
			return m, cmd
		}

		switch {
		case km.String() == "/":
			if len(m.projects) == 0 {
				// Nothing to filter, and the empty and loading states
				// have no prompt line: focusing the input here would
				// trap the keyboard.
				return m, nil
			}
			m.enterFilter()
			return m, textinput.Blink
		case km.String() == "esc":
			// A committed filter (typed, then Enter) keeps narrowing the
			// list after the textinput blurs. The empty-state hint
			// promises "Press esc to clear the filter" — honor it here,
			// not just while the filter input has focus.
			if m.filter.Value() != "" {
				m.exitFilter()
				return m, nil
			}
		case km.String() == "c":
			// Drill-down: open the Conversations screen with this
			// project's path pre-applied as a filter. Lets the user
			// pivot from "what am I working on?" to "what have I
			// already done on it?" without losing context. Emitted as
			// a message so App owns the screen-switch — projects.go
			// has no business poking at App state directly.
			if sel := m.Selected(); sel != nil {
				return m, func() tea.Msg {
					return openConversationsForProjectMsg{Project: sel.Path, Agent: sel.Agent}
				}
			}
		case keyMatches(km, m.km.NewItem):
			f := newNewProjectForm(m.st, m.hosts, m.defaultAgent, m.agentCommands)
			m.form = &f
			return m, tea.Batch(textInputBlink())
		case km.String() == "w":
			if sel := m.Selected(); sel != nil {
				if !sel.HasGit {
					return m, func() tea.Msg {
						return toastMsg{
							Text:  tr("not a git repository"),
							Kind:  toastWarning,
							Until: time.Now().Add(4 * time.Second),
						}
					}
				}
				host := projectHost(*sel)
				if host != "local" {
					hs := findRemoteHost(m.hosts, host)
					if hs == nil || hs.Address == "" {
						return m, func() tea.Msg {
							return toastMsg{
								Text:  fmt.Sprintf(tr("no reachable daemon for host: %s"), hostLabel(host, m.hosts)),
								Kind:  toastError,
								Until: time.Now().Add(5 * time.Second),
							}
						}
					}
				}
				wm, cmd := newWorktreeManager(m.st, *sel, m.hosts, m.sessions)
				m.worktreeMgr = &wm
				return m, cmd
			}
		case km.String() == "a":
			// Switch the selected project's agent. Cycles through
			// installed agents on local projects or dispatches POST
			// /v1/projects/agent to the remote peer's ccmuxd.
			if sel := m.Selected(); sel != nil {
				if projectHost(*sel) == "local" {
					return m, switchAgentCmd(*sel, m.agentCommands)
				}
				return m, switchRemoteAgentCmd(*sel, m.hosts, m.agentCommands)
			}
		case keyMatches(km, m.km.Up):
			if m.cursor > 0 {
				m.cursor--
			}
		case keyMatches(km, m.km.Down):
			if m.cursor < len(m.visibleProjects())-1 {
				m.cursor++
			}
		}
	}

	return m, nil
}

// SetProjectAgent reflects a successful agent switch (the `a` key) in
// the in-memory list so the detail pane shows it before the next
// refresh lands. The App calls it on projectAgentSwitchedMsg.
func (m *projectsModel) SetProjectAgent(host, path string, id agent.ID) {
	if host == "" {
		host = "local"
	}
	for i, p := range m.projects {
		if p.Path == path && projectHost(p) == host {
			m.projects[i].Agent = id
			return
		}
	}
}

// nextAgent returns the agent after `cur` among `installed` — the agents
// this machine can launch, the same set the new-session and new-project
// pickers offer — walking agent.All()'s canonical order and wrapping.
// A `cur` that isn't installed (or is unknown) moves to the next
// installed agent after it. ok is false when there is nothing to switch
// to: no agent installed, or `cur` is the only one.
//
// Cycling every registered agent landed projects on CLIs that aren't
// installed; the next session then failed with "command not found".
func nextAgent(cur agent.ID, installed []agent.ID) (agent.ID, bool) {
	if cur == "" {
		cur = agent.IDClaude // no sidecar: the project runs Claude
	}
	have := make(map[agent.ID]bool, len(installed))
	for _, id := range installed {
		have[id] = true
	}
	all := agent.All()
	start := -1
	for i, a := range all {
		if a.ID() == cur {
			start = i
			break
		}
	}
	for step := 1; step <= len(all); step++ {
		id := all[(start+step+len(all))%len(all)].ID()
		if have[id] && id != cur {
			return id, true
		}
	}
	return "", false
}

// switchAgentCmd is the projects-detail-pane "a" action. Writes the
// sidecar, signals the in-memory list to update, and emits a success
// toast. The toast renders at the top of the frame (see
// renderTopToast in app.go) so it doesn't compete with the bottom
// HelpBar for the user's attention.
//
// Only installed agents are offered (see nextAgent); commands carries
// the setup-pinned executables so an agent outside PATH still counts.
//
// Local-only — remote agent switching would need a daemon endpoint
// (POST /v1/projects/<name>/agent) that we haven't built yet.
func switchAgentCmd(p project.Project, commands agent.Commands) tea.Cmd {
	return func() tea.Msg {
		installed := availableAgentIDs(commands)
		next, ok := nextAgent(p.Agent, installed)
		if !ok {
			text := tr("agent switch: no agent CLI found on this machine")
			if len(installed) > 0 {
				text = fmt.Sprintf(tr("%s: %s is the only agent installed — nothing to switch to"), p.Name, agentDisplayName(installed[0]))
			}
			return toastMsg{Text: text, Kind: toastInfo, Until: time.Now().Add(5 * time.Second)}
		}
		if err := project.SetAgent(p.Path, next); err != nil {
			return toastMsg{
				Text:  tr("agent switch: ") + err.Error(),
				Kind:  toastError,
				Until: time.Now().Add(5 * time.Second),
			}
		}
		return tea.Batch(
			func() tea.Msg { return projectAgentSwitchedMsg{Host: "local", Path: p.Path, Agent: next} },
			func() tea.Msg {
				return toastMsg{
					Text:  fmt.Sprintf(tr("%s: agent → %s (next session uses this)"), p.Name, agentDisplayName(next)),
					Kind:  toastSuccess,
					Until: time.Now().Add(5 * time.Second),
				}
			},
		)()
	}
}

// switchRemoteAgentCmd cycles the coding agent recorded for a remote
// project via POST /v1/projects/agent on that peer's ccmuxd.
func switchRemoteAgentCmd(p project.Project, hosts []hostStatus, commands agent.Commands) tea.Cmd {
	host := projectHost(p)
	hostsCopy := append([]hostStatus(nil), hosts...)
	return func() tea.Msg {
		hs := findRemoteHost(hostsCopy, host)
		if hs == nil || hs.Address == "" {
			return toastMsg{
				Text:  fmt.Sprintf(tr("no reachable daemon for host: %s"), hostLabel(host, hostsCopy)),
				Kind:  toastError,
				Until: time.Now().Add(5 * time.Second),
			}
		}
		candidates := availableAgentIDs(commands)
		if len(candidates) < 2 {
			// Remote peer may have agents installed that aren't on this
			// thin client; fall back to the core trio so cycling always works.
			candidates = []agent.ID{agent.IDClaude, agent.IDCodex, agent.IDAntigravity}
		}
		next, ok := nextAgent(p.Agent, candidates)
		if !ok {
			next = agent.IDClaude
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := daemon.RemoteClient(hs.Address).SetProjectAgent(ctx, daemon.SetProjectAgentRequest{
			Project: p.Name,
			Agent:   string(next),
		}); err != nil {
			return toastMsg{
				Text:  tr("agent switch: ") + err.Error(),
				Kind:  toastError,
				Until: time.Now().Add(5 * time.Second),
			}
		}
		return tea.Batch(
			func() tea.Msg { return projectAgentSwitchedMsg{Host: host, Path: p.Path, Agent: next} },
			func() tea.Msg {
				return toastMsg{
					Text:  fmt.Sprintf(tr("%s: agent → %s (next session uses this)"), p.Name, agentDisplayName(next)),
					Kind:  toastSuccess,
					Until: time.Now().Add(5 * time.Second),
				}
			},
		)()
	}
}

// agentDisplayName is the agent's display name ("Codex"), or the raw ID
// for one this build doesn't know.
func agentDisplayName(id agent.ID) string {
	if parsed, ok := agent.ParseID(string(id)); ok {
		return agent.ByID(parsed).DisplayName()
	}
	return string(id)
}

func (m projectsModel) View(width, height int) string {
	if m.worktreeForm != nil {
		formW := minInt(80, width-4)
		return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, m.worktreeForm.View(formW))
	}
	if m.worktreeMgr != nil {
		mgrW := minInt(84, width-4)
		return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, m.worktreeMgr.View(mgrW, height))
	}
	if m.menu != nil {
		menuW := minInt(80, width-4)
		return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, m.menu.View(menuW, height))
	}
	if m.form != nil {
		// Show form centered with project list dimmed behind it.
		formW := minInt(80, width-4)
		return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, m.form.View(formW))
	}
	if isNarrow(width) {
		return m.renderList(width, height, true)
	}
	// 50/50 split. The right (detail) pane carries the absolute path
	// and the chip line `[git] [CLAUDE] [docs/]`; both wrap on
	// narrower allocations like the previous 1/3 split.
	leftW := width / 2
	rightW := width - leftW - 1
	return lipgloss.JoinHorizontal(lipgloss.Top,
		m.renderList(leftW, height, false),
		" ",
		m.renderDetail(rightW, height),
	)
}

// renderList draws the project list. `narrow` is the terminal's
// narrow state (not derived from `width`, which in wide mode is only
// the left sub-pane): on narrow the T2 key-hint is dropped.
func (m projectsModel) renderList(width, height int, narrow bool) string {
	// This input survives Settings language changes; translate at render time.
	m.filter.Placeholder = tr("type to filter…")
	// Pane chrome reservation: border (2) + Padding(0,1) (2) = 4 cells
	// eaten before content. The components row-decorator owns 2 more
	// on the left for the accent bar (selection treatment).
	inner := width - 4
	header := m.st.Emphasis.Render(tr("Projects"))
	if !narrow {
		header += "  " + m.st.Muted.Render(fmt.Sprintf("(%d)", len(m.projects)))
	}
	if len(m.projects) == 0 {
		var body string
		if !m.loaded {
			body = lipgloss.JoinVertical(lipgloss.Left,
				header,
				"",
				m.spin.View()+" "+m.st.Muted.Render(tr("Discovering projects…")),
			)
		} else {
			body = lipgloss.JoinVertical(lipgloss.Left,
				header,
				"",
				m.st.Muted.Render(tr("No projects found under your projects root.")),
				"",
				fmt.Sprintf(tr("Press %s to scaffold a new one."), m.st.Key.Render("n")),
			)
		}
		return m.st.Pane.Width(width - 2).Height(height - 2).Render(body)
	}

	vis := m.visibleProjects()
	rows := []string{header}
	// Agent-color legend. One line directly under the title so the
	// user can correlate the per-row dots to the agent that runs
	// each project. Only emitted when the list has rows — the
	// legend is meaningless against an empty pane.
	rows = append(rows, renderAgentLegend(m.st, vis))
	if m.filterActive || m.filter.Value() != "" {
		// Filter prompt line lives beneath the header. Show the live
		// match count so the user can tell whether they need to keep
		// typing or commit.
		rows = append(rows,
			m.filter.View()+"  "+m.st.Muted.Render(fmt.Sprintf("(%d/%d)", len(vis), len(m.projects))))
	}
	rows = append(rows, "")

	if len(vis) == 0 {
		rows = append(rows,
			m.st.Muted.Render(fmt.Sprintf(tr("No projects match %s."), m.filter.Value())),
			"",
			m.st.Muted.Render(tr("Press esc to clear the filter.")),
		)
		return m.st.PaneFocused.Width(width - 2).Height(height - 2).Render(strings.Join(rows, "\n"))
	}

	// Window the project rows around the cursor so a long list never
	// scrolls the cursor out of the visible pane. Pane height passed to
	// lipgloss is `height-2`; subtract another 2 for the rounded border
	// rows, then the lines we've already pushed (header, optional filter
	// line, blank), and reserve 1 row of headroom for the "on <host>"
	// subheader that we re-emit at the top of the window.
	budget := (height - 4) - len(rows) - 1
	start, end := windowAroundCursor(m.cursor, len(vis), budget)

	currentHost := ""
	for i := start; i < end; i++ {
		p := vis[i]
		host := projectHost(p)
		if host != currentHost {
			if i > start {
				rows = append(rows, "")
			}
			rows = append(rows, m.st.Subtitle.Render(fmt.Sprintf(tr("on %s"), hostLabel(host, m.hosts))))
			currentHost = host
		}
		selected := i == m.cursor
		// The dot encodes the project's *agent* (claude, codex,
		// antigravity, cursor). Host identity is preserved in the
		// `on <host>` subheader above and in the detail pane.
		// Pressing `a` cycles the agent on the focused row and the
		// dot's color follows on the next frame.
		dot := m.st.AgentAccent(p.Agent).Render("•")
		content := dot + " " + p.Name + renderScaffoldChips(m.st, p, selected)
		line := components.RenderListRow(m.st, content, selected, inner)
		rows = append(rows, line)
	}
	return m.st.PaneFocused.Width(width - 2).Height(height - 2).Render(strings.Join(rows, "\n"))
}

// HelpBarProps returns the screen-specific key hints for Projects.
// Priorities order the collapse: ? help and q quit always survive;
// the filter and scaffold hints come next; navigation lands last.
func (m projectsModel) HelpBarProps(width int) components.HelpBarProps {
	return components.HelpBarProps{
		Hints: []components.KeyHint{
			{Key: "?", Label: tr("help"), Priority: 10},
			{Key: "q", Label: tr("quit"), Priority: 10},
			{Key: "enter", Label: tr("attach"), Priority: 8},
			{Key: "n", Label: tr("new"), Priority: 7},
			{Key: "i", Label: tr("info"), Priority: 7},
			{Key: "/", Label: tr("filter"), Priority: 6},
			{Key: "w", Label: tr("worktrees"), Priority: 5},
			{Key: "a", Label: tr("switch agent"), Priority: 5},
			{Key: "c", Label: tr("conversations"), Priority: 4},
			{Key: "r", Label: tr("refresh"), Priority: 3},
			{Key: "1-7", Label: tr("screens"), Priority: 2},
		},
		Width: width,
	}
}

func (m projectsModel) renderDetail(width, height int) string {
	sel := m.Selected()
	if sel == nil {
		return m.st.Pane.Width(width - 2).Height(height - 2).Render(m.st.Muted.Render(tr("No selection.")))
	}
	p := *sel
	host := projectHost(p)
	// Resolve the agent's display name through the registry so a future
	// rename of ID strings doesn't break the detail pane.
	agentDisplay := agent.ByID(p.Agent).DisplayName()
	detected := renderScaffoldChips(m.st, p, false)
	if detected == "" {
		detected = m.st.Muted.Render(tr("(none)"))
	} else {
		detected = strings.TrimLeft(detected, " ")
	}
	actions := m.st.Key.Render("a") + " " + m.st.Muted.Render(tr("switch agent")) + "   " +
		m.st.Key.Render("i") + " " + m.st.Muted.Render(tr("full project info"))
	if p.HasGit {
		actions += "   " + m.st.Key.Render("w") + " " + m.st.Muted.Render(tr("worktrees"))
	}
	lines := []string{
		m.st.Emphasis.Render(p.Name) + "   " + m.st.HostColor(host).Render("● "+hostLabel(host, m.hosts)),
		m.st.Muted.Render(summarizePath(p.Path)),
		"",
		padLabel(tr("session"), 10) + m.st.Emphasis.Render(projectSessionName(p, m.sessions)),
		padLabel(tr("agent"), 10) + m.st.AgentAccent(p.Agent).Render("• ") + m.st.Emphasis.Render(agentDisplay),
		padLabel(tr("detected"), 10) + detected,
		"",
		actions,
	}
	return m.st.Pane.Width(width - 2).Height(height - 2).Render(strings.Join(lines, "\n"))
}

// projectHost returns the canonical host label for `p` — "local" when
// the project lives on this machine, the remote routing key otherwise.
// Centralized so the renderer and the attach router can't drift.
func projectHost(p project.Project) string {
	if p.HostKey != "" {
		return p.HostKey
	}
	if p.Host == "" {
		return "local"
	}
	return p.Host
}

// renderAgentLegend renders the per-agent color key shown at the top of
// the Projects list. It lists only the agents actually in use by the
// visible projects — the legend exists to decode the per-row dots, so a
// dot that never appears in the list is noise. With a six-agent roster
// the full legend fit one line; now that the roster is larger, scoping
// to in-use agents keeps it to one line and relevant. Agents are shown
// in canonical agent.All() order so the legend ordering is stable
// regardless of project order. Format:
// `agents:  ● claude  ● codex`. Dots render through Styles.AgentAccent
// so the legend and per-row dots always agree on the same color.
func renderAgentLegend(st styles.Styles, projects []project.Project) string {
	inUse := map[agent.ID]bool{}
	for _, p := range projects {
		id := p.Agent
		if id == "" {
			id = agent.IDClaude // unset sidecar resolves to claude
		}
		inUse[id] = true
	}
	parts := []string{st.Muted.Render(tr("agents:"))}
	for _, a := range agent.All() {
		if !inUse[a.ID()] {
			continue
		}
		dot := st.AgentAccent(a.ID()).Render("•")
		// Lowercase agent ID (not DisplayName) — the IDs are short
		// enough to fit on one line, and they're already the canonical
		// strings the rest of the codebase uses (the `.ccmux/agent`
		// sidecar, the CLI, the toast).
		parts = append(parts, dot+" "+st.Muted.Render(string(a.ID())))
	}
	return strings.Join(parts, "  ")
}

// renderScaffoldChips renders the bracketed `[git] [CLAUDE] [docs/]`
// chips for the project row. Selected rows use the accent foreground;
// off-row stays muted. Returns "" when the project has no scaffolding
// flags so callers don't render a leading gap for nothing.
func renderScaffoldChips(st styles.Styles, p project.Project, selected bool) string {
	labels := []string{}
	if p.HasGit {
		labels = append(labels, "[git]")
	}
	if p.HasCM {
		labels = append(labels, "[CLAUDE]")
	}
	if p.HasAgents {
		labels = append(labels, "[AGENTS]")
	}
	if p.HasDocs {
		labels = append(labels, "[docs/]")
	}
	if len(labels) == 0 {
		return ""
	}
	style := st.Muted
	if selected {
		style = lipgloss.NewStyle().Foreground(st.Semantic.Accent)
	}
	return "   " + style.Render(strings.Join(labels, " "))
}

// createProjectCmd creates a new project — its directory plus an agent
// session — and returns a projectSessionReadyMsg so app.go can dispatch
// the tmux-attach via tea.ExecProcess. It does NOT scaffold the project
// (no CLAUDE.md / docs/ / git init); ccmux only makes the directory and
// launches the agent.
//
// For a remote host pick, ccmux POSTs /v1/projects to that host's
// ccmuxd so the directory + session are created natively on the remote,
// then fires remoteSessionStartedMsg so the app exec's into ssh-attach.
func createProjectCmd(submit newProjectSubmitMsg) tea.Cmd {
	return func() tea.Msg {
		// Remote case: hand off to the remote daemon.
		if submit.Host != "" && submit.Host != "local" && submit.Address != "" {
			cli := daemon.RemoteClient(submit.Address)
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			res, err := cli.NewProject(ctx, daemon.NewProjectRequest{
				Name:  submit.Name,
				Agent: string(submit.Agent),
			})
			if err != nil {
				return toastMsg{
					Text:  fmt.Sprintf(tr("new project on %s: %s"), submit.Host, err.Error()),
					Kind:  toastError,
					Until: time.Now().Add(8 * time.Second),
				}
			}
			return remoteStartedFromProjectSubmit(submit, res.Session)
		}
		// Local case: pass the picker's chosen agent through so the
		// sidecar gets written and the launch command matches.
		opts := scaffold.Options{
			Name: submit.Name,
			// Place the new project under the configured projects root,
			// exactly as the daemon's createProject does. Without an
			// explicit Dir, scaffold.PrepareDir falls back to
			// filepath.Abs(Name), which resolves against the TUI
			// process's working directory (typically $HOME) — so a
			// project created from the Projects screen would land in ~
			// instead of ~/Projects.
			Dir:      localProjectDir(submit.Root, submit.Name),
			Agent:    submit.Agent,
			Commands: submit.Commands,
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		session, err := startProjectSession(ctx, opts)
		if err != nil {
			return toastMsg{Text: fmt.Sprintf(tr("new project: %s"), err.Error()), Kind: toastError, Until: time.Now().Add(6 * time.Second)}
		}
		return projectSessionReadyMsg{Session: session, Project: submit.Name}
	}
}

// startProjectSession is scaffold.StartSession — a seam so tests can see
// where a new local project would be created without a tmux server.
var startProjectSession = scaffold.StartSession

// remoteStartedFromProjectSubmit maps a remote new-project submit onto
// the attach trigger, carrying every SSH addressing field (DialHost,
// User, SSHPort, Mosh) so the follow-up ssh/mosh dial honors the
// host's configured login user, sshd port, and mosh preference. The
// old inline construction dropped all three and the attach dialed
// port 22 as the local user over plain ssh. Pure — extracted so tests
// can pin the mapping without a live remote daemon.
func remoteStartedFromProjectSubmit(submit newProjectSubmitMsg, session string) remoteSessionStartedMsg {
	dial := submit.DialHost
	if dial == "" {
		dial = submit.Host
	}
	return remoteSessionStartedMsg{
		SessionName: session,
		DialHost:    dial,
		User:        submit.User,
		SSHPort:     submit.SSHPort,
		Mosh:        submit.Mosh,
	}
}

// localProjectDir resolves the absolute directory a locally-created
// project lands in: under the configured projects root, identical to
// what the daemon's createProject computes. Extracted so the path
// resolution is unit-testable without standing up tmux (StartSession
// shells out). The historical bug this guards against: leaving Dir
// empty let scaffold.PrepareDir fall back to filepath.Abs(Name),
// which resolves against the TUI's working directory ($HOME) and
// dropped new projects in ~ instead of ~/Projects.
func localProjectDir(root, name string) string {
	return filepath.Join(project.ResolveRoot(root), name)
}

// textInputBlink is a small wrapper around textinput.Blink so callers
// outside this file don't need the textinput import. Previously a
// stub returning nil, which left the new-project form's name field
// without a blinking cursor — the blink schedule is a Cmd chain that
// must be primed once when the input gains focus, exactly like the
// new-session form does with textinput.Blink.
func textInputBlink() tea.Cmd {
	return textinput.Blink
}

// isNarrow reports whether the terminal is too narrow for side-by-side
// layouts. The single layout breakpoint for the whole TUI: every screen
// and the chrome rows branch on this and nothing else. 120 catches the
// whole phone — iPhone portrait (~40–65 cols) and landscape (~90–110)
// both fall below it — so a real phone never gets the desktop layout.
func isNarrow(width int) bool { return width < 120 }

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
