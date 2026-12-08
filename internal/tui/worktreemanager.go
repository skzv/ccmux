package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/skzv/ccmux/internal/agent"
	"github.com/skzv/ccmux/internal/config"
	"github.com/skzv/ccmux/internal/daemon"
	"github.com/skzv/ccmux/internal/project"
	"github.com/skzv/ccmux/internal/tmux"
	"github.com/skzv/ccmux/internal/tui/components"
	"github.com/skzv/ccmux/internal/tui/styles"
	"github.com/skzv/ccmux/internal/worktree"
)

// worktreesLoadedMsg delivers the async result of listing a project's Git
// worktrees (local or remote) to worktreeManagerModel.
type worktreesLoadedMsg struct {
	Host        string
	Project     string
	ProjectPath string
	Worktrees   []daemon.WorktreeInfo
	Err         error
}

// worktreeRemovedMsg delivers the async result of removing a linked worktree.
type worktreeRemovedMsg struct {
	Host    string
	Project string
	Branch  string
	Err     error
}

// worktreeAttachMsg asks App to attach to (or create a session for) a
// selected worktree row from worktreeManagerModel.
type worktreeAttachMsg struct {
	Project      string
	ProjectPath  string
	WorktreePath string
	Branch       string
	Main         bool
	Session      string

	Host     string
	Address  string
	DialHost string
	User     string
	SSHPort  int
	Mosh     bool
}

type worktreeManagerNewMsg struct {
	Project project.Project
}

type worktreeManagerCancelMsg struct{}

// worktreeManagerModel is the modal opened by pressing `w` on any Git project
// (local or remote) in the Projects screen. It lists the repo's worktrees
// alongside live session states, lets the user attach (`enter`), create a new
// linked worktree (`n`), remove a linked worktree (double-`x`), or refresh (`r`).
type worktreeManagerModel struct {
	st          styles.Styles
	project     project.Project
	host        string
	hostDisplay string
	address     string
	dialHost    string
	user        string
	sshPort     int
	mosh        bool

	sessions      []daemon.SessionState
	worktrees     []daemon.WorktreeInfo
	cursor        int
	loading       bool
	removing      bool
	confirmBranch string
	err           string
	spin          spinner.Model
}

func newWorktreeManager(st styles.Styles, p project.Project, hosts []hostStatus, sessions []daemon.SessionState) (worktreeManagerModel, tea.Cmd) {
	sp := spinner.New()
	sp.Spinner = spinner.MiniDot
	sp.Style = lipgloss.NewStyle().Foreground(st.Semantic.Accent)

	host := projectHost(p)
	m := worktreeManagerModel{
		st:       st,
		project:  p,
		host:     host,
		sessions: append([]daemon.SessionState(nil), sessions...),
		loading:  true,
		spin:     sp,
	}
	if host != "local" {
		m.hostDisplay = hostLabel(host, hosts)
		if hs := findRemoteHost(hosts, host); hs != nil {
			m.address = hs.Address
			m.dialHost = hs.DialHost
			if m.dialHost == "" {
				m.dialHost = dialAddrFor(*hs)
			}
			m.user = hs.User
			m.sshPort = hs.SSHPort
			m.mosh = hs.Mosh
		}
	}
	return m, tea.Batch(m.loadCmd(), m.spin.Tick)
}

func (m worktreeManagerModel) loadCmd() tea.Cmd {
	return loadWorktreesCmd(m.host, m.address, m.project.Name, m.project.Path, m.sessions)
}

func (m *worktreeManagerModel) clampCursor() {
	if m.cursor >= len(m.worktrees) {
		m.cursor = max0(len(m.worktrees) - 1)
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

func (m worktreeManagerModel) selected() *daemon.WorktreeInfo {
	if m.cursor < 0 || m.cursor >= len(m.worktrees) {
		return nil
	}
	w := m.worktrees[m.cursor]
	return &w
}

func (m worktreeManagerModel) Update(msg tea.Msg) (worktreeManagerModel, tea.Cmd) {
	switch msg := msg.(type) {
	case spinner.TickMsg:
		if !m.loading && !m.removing {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case worktreesLoadedMsg:
		if msg.Host != m.host || msg.ProjectPath != m.project.Path {
			return m, nil
		}
		m.loading = false
		m.removing = false
		if msg.Err != nil {
			m.err = msg.Err.Error()
			return m, nil
		}
		m.err = ""
		m.confirmBranch = ""
		m.worktrees = msg.Worktrees
		m.clampCursor()
		return m, nil

	case worktreeRemovedMsg:
		if msg.Host != m.host || msg.Project != m.project.Name {
			return m, nil
		}
		m.removing = false
		m.confirmBranch = ""
		if msg.Err != nil {
			m.err = msg.Err.Error()
			return m, nil
		}
		m.err = ""
		m.loading = true
		return m, tea.Batch(m.loadCmd(), m.spin.Tick)

	case tea.KeyMsg:
		if m.removing {
			if msg.String() == "esc" {
				return m, func() tea.Msg { return worktreeManagerCancelMsg{} }
			}
			return m, nil
		}
		switch msg.String() {
		case "esc":
			if m.confirmBranch != "" {
				m.confirmBranch = ""
				return m, nil
			}
			return m, func() tea.Msg { return worktreeManagerCancelMsg{} }
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
			m.confirmBranch = ""
			m.err = ""
			return m, nil
		case "down", "j":
			if m.cursor < len(m.worktrees)-1 {
				m.cursor++
			}
			m.confirmBranch = ""
			m.err = ""
			return m, nil
		case "r":
			m.loading = true
			m.err = ""
			m.confirmBranch = ""
			return m, tea.Batch(m.loadCmd(), m.spin.Tick)
		case "n":
			p := m.project
			return m, func() tea.Msg { return worktreeManagerNewMsg{Project: p} }
		case "enter":
			sel := m.selected()
			if sel == nil {
				return m, nil
			}
			attach := worktreeAttachMsg{
				Project:      m.project.Name,
				ProjectPath:  m.project.Path,
				WorktreePath: sel.Path,
				Branch:       sel.Branch,
				Main:         sel.Main,
				Session:      sel.Session,
				Host:         m.host,
				Address:      m.address,
				DialHost:     m.dialHost,
				User:         m.user,
				SSHPort:      m.sshPort,
				Mosh:         m.mosh,
			}
			return m, func() tea.Msg { return attach }
		case "x":
			sel := m.selected()
			if sel == nil {
				return m, nil
			}
			if sel.Main {
				m.err = tr("cannot remove main repository checkout")
				m.confirmBranch = ""
				return m, nil
			}
			target := sel.Branch
			if target == "" {
				target = sel.Path
			}
			if m.confirmBranch != target {
				m.confirmBranch = target
				m.err = ""
				return m, nil
			}
			m.confirmBranch = ""
			m.removing = true
			m.err = ""
			return m, tea.Batch(
				removeWorktreeCmd(m.host, m.address, m.project.Name, m.project.Path, target),
				m.spin.Tick,
			)
		default:
			m.confirmBranch = ""
		}
	}
	return m, nil
}

func (m worktreeManagerModel) View(width, height int) string {
	st := m.st
	rowW := max(24, width-4)
	title := st.Emphasis.Render(tr("Worktrees") + " · " + m.project.Name)
	if m.host != "" && m.host != "local" {
		label := m.hostDisplay
		if label == "" {
			label = m.host
		}
		title += " " + st.HostColor(m.host).Render("@"+label)
	}
	head := []string{
		title,
		st.Muted.Render(truncate(summarizePath(m.project.Path), rowW)),
		"",
	}

	var statusLines []string
	if m.confirmBranch != "" {
		statusLines = append(statusLines, st.StatusWarning.Render("⚠ "+fmt.Sprintf(tr("press x again to remove %s"), m.confirmBranch)))
	}
	if m.err != "" {
		statusLines = append(statusLines, st.StatusError.Render("⚠ "+truncate(m.err, rowW-2)))
	}
	footer := append(statusLines, "", st.Muted.Render(truncate(tr("↑/↓: move   enter: attach   n: new   x: remove   r: refresh   esc: close"), rowW)))

	var body []string
	switch {
	case m.removing:
		body = []string{m.spin.View() + " " + st.Muted.Render(tr("Removing worktree…"))}
	case m.loading && len(m.worktrees) == 0:
		body = []string{m.spin.View() + " " + st.Muted.Render(tr("Loading worktrees…"))}
	case len(m.worktrees) == 0:
		body = []string{st.Muted.Render(tr("No worktrees found."))}
	default:
		rows := make([]string, 0, len(m.worktrees))
		for i, wt := range m.worktrees {
			rows = append(rows, components.RenderListRow(st, m.renderRow(wt, rowW-2), i == m.cursor, rowW))
		}
		budget := height - 2 - len(head) - len(footer)
		if budget < 1 {
			budget = 1
		}
		start, end := windowAroundCursor(m.cursor, len(rows), budget)
		body = rows[start:end]
	}

	lines := append(append(head, body...), footer...)
	return st.PaneFocused.Width(max(24, width-2)).Render(strings.Join(lines, "\n"))
}

func (m worktreeManagerModel) renderRow(wt daemon.WorktreeInfo, maxW int) string {
	st := m.st
	branch := wt.Branch
	if branch == "" {
		branch = "(detached)"
	}
	label := st.Emphasis.Render("⎇ " + branch)
	if wt.Main {
		label += " " + st.Muted.Render("[main]")
	}
	if wt.Session != "" {
		glyph := stateGlyph(st, wt.SessionState)
		label += "   " + glyph + " " + st.Muted.Render(wt.Session)
	}
	return truncate(label, maxW)
}

var loadWorktreesCmd = realLoadWorktreesCmd

func realLoadWorktreesCmd(host, address, projName, projPath string, sessions []daemon.SessionState) tea.Cmd {
	sessionsCopy := append([]daemon.SessionState(nil), sessions...)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if host != "" && host != "local" {
			if address == "" {
				return worktreesLoadedMsg{
					Host: host, Project: projName, ProjectPath: projPath,
					Err: fmt.Errorf(tr("no reachable daemon for host: %s"), host),
				}
			}
			list, err := daemon.RemoteClient(address).ListWorktrees(ctx, projName)
			return worktreesLoadedMsg{Host: host, Project: projName, ProjectPath: projPath, Worktrees: list, Err: err}
		}

		wts, err := worktree.List(ctx, projPath)
		if err != nil {
			return worktreesLoadedMsg{Host: host, Project: projName, ProjectPath: projPath, Err: err}
		}
		out := make([]daemon.WorktreeInfo, 0, len(wts))
		for _, wt := range wts {
			info := daemon.WorktreeInfo{
				Path:   wt.Path,
				Branch: wt.Branch,
				Head:   wt.Head,
				Main:   wt.Main,
			}
			wantName := ""
			if !wt.Main && wt.Branch != "" {
				wantName = worktree.SessionName(projName, wt.Branch)
			}
			for _, s := range sessionsCopy {
				if !isLocalSessionHost(sessionHostLabel(s)) {
					continue
				}
				if (wantName != "" && s.Name == wantName) || tmux.SamePath(s.Path, wt.Path) {
					info.Session = s.Name
					info.SessionState = s.State
					break
				}
			}
			out = append(out, info)
		}
		return worktreesLoadedMsg{Host: host, Project: projName, ProjectPath: projPath, Worktrees: out}
	}
}

var removeWorktreeCmd = realRemoveWorktreeCmd

func realRemoveWorktreeCmd(host, address, projName, projPath, branch string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if host != "" && host != "local" {
			if address == "" {
				return worktreeRemovedMsg{
					Host: host, Project: projName, Branch: branch,
					Err: fmt.Errorf(tr("no reachable daemon for host: %s"), host),
				}
			}
			_, err := daemon.RemoteClient(address).RemoveWorktree(ctx, daemon.RemoveWorktreeRequest{
				Project: projName,
				Branch:  branch,
			})
			return worktreeRemovedMsg{Host: host, Project: projName, Branch: branch, Err: err}
		}
		removed, err := worktree.Remove(ctx, projPath, branch, false)
		if err != nil {
			return worktreeRemovedMsg{Host: host, Project: projName, Branch: branch, Err: err}
		}
		session := worktree.SessionName(projName, removed.Branch)
		if has, _ := tmux.Has(ctx, session); has {
			_ = tmux.Kill(ctx, session)
		}
		return worktreeRemovedMsg{Host: host, Project: projName, Branch: removed.Branch}
	}
}

var attachWorktreeCmd = realAttachWorktreeCmd

func realAttachWorktreeCmd(msg worktreeAttachMsg, cfg config.Config) tea.Cmd {
	return func() tea.Msg {
		if msg.Host != "" && msg.Host != "local" {
			if msg.Session != "" {
				return remoteSessionStartedMsg{
					SessionName: msg.Session,
					DialHost:    msg.DialHost,
					User:        msg.User,
					SSHPort:     msg.SSHPort,
					Mosh:        msg.Mosh,
				}
			}
			if msg.Address == "" {
				return toastMsg{Text: fmt.Sprintf(tr("no reachable daemon for host: %s"), msg.Host), Kind: toastError, Until: time.Now().Add(5 * time.Second)}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cli := daemon.RemoteClient(msg.Address)
			if msg.Main {
				ss, err := cli.NewSession(ctx, daemon.NewSessionRequest{Project: msg.Project})
				if err != nil {
					return toastMsg{Text: tr("remote start: ") + err.Error(), Kind: toastError, Until: time.Now().Add(6 * time.Second)}
				}
				return remoteSessionStartedMsg{
					SessionName: ss.Name,
					DialHost:    msg.DialHost,
					User:        msg.User,
					SSHPort:     msg.SSHPort,
					Mosh:        msg.Mosh,
				}
			}
			res, err := cli.CreateWorktree(ctx, daemon.CreateWorktreeRequest{
				Project: msg.Project,
				Branch:  msg.Branch,
			})
			if err != nil {
				return toastMsg{Text: fmt.Sprintf(tr("worktree failed: %v"), err), Kind: toastError, Until: time.Now().Add(5 * time.Second)}
			}
			return remoteSessionStartedMsg{
				SessionName: res.Session,
				DialHost:    msg.DialHost,
				User:        msg.User,
				SSHPort:     msg.SSHPort,
				Mosh:        msg.Mosh,
			}
		}

		label := msg.Project
		if !msg.Main && msg.Branch != "" {
			label = msg.Project + " (" + msg.Branch + ")"
		}
		if msg.Session != "" {
			return projectSessionReadyMsg{Project: label, Session: msg.Session}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		dir := msg.WorktreePath
		if dir == "" {
			dir = msg.ProjectPath
		}
		session := worktree.SessionName(msg.Project, msg.Branch)
		if msg.Main {
			live, err := tmux.List(ctx)
			if err != nil {
				return toastMsg{Text: fmt.Sprintf(tr("worktree failed: %v"), err), Kind: toastError, Until: time.Now().Add(5 * time.Second)}
			}
			session, _ = tmux.ProjectSessionName(live, dir)
		}
		has, err := tmux.Has(ctx, session)
		if err != nil {
			return toastMsg{Text: fmt.Sprintf(tr("worktree failed: %v"), err), Kind: toastError, Until: time.Now().Add(5 * time.Second)}
		}
		if !has {
			agentID := project.ReadAgent(dir)
			if agentID == "" {
				agentID = project.ReadAgent(msg.ProjectPath)
			}
			launch := agent.LaunchCmd(agentID, false, cfg.AgentCommands())
			if err := tmux.NewWithAgent(ctx, session, dir, launch, string(agentID)); err != nil {
				return toastMsg{Text: fmt.Sprintf(tr("worktree failed: %v"), err), Kind: toastError, Until: time.Now().Add(5 * time.Second)}
			}
		}
		return projectSessionReadyMsg{Project: label, Session: session}
	}
}
