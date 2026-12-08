package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/skzv/ccmux/internal/agent"
	"github.com/skzv/ccmux/internal/config"
	"github.com/skzv/ccmux/internal/daemon"
	"github.com/skzv/ccmux/internal/project"
	"github.com/skzv/ccmux/internal/tmux"
	"github.com/skzv/ccmux/internal/tui/styles"
	"github.com/skzv/ccmux/internal/worktree"
)

type newWorktreeSubmitMsg struct {
	Project     string
	ProjectPath string
	Branch      string
	Agent       agent.ID

	// Remote host addressing — zero for local projects.
	Host     string
	Address  string
	DialHost string
	User     string
	SSHPort  int
	Mosh     bool
}

type newWorktreeCancelMsg struct{}

// worktreeFormModel is the modal opened by pressing `w` on a Git project
// in the Projects screen. Creates a worktree at <project>/.worktrees/<branch>
// and launches an isolated agent session there (locally or on a remote host).
type worktreeFormModel struct {
	st          styles.Styles
	projectName string
	projectPath string
	host        string
	hostDisplay string
	address     string
	dialHost    string
	user        string
	sshPort     int
	mosh        bool
	branch      textinput.Model
	focus       int // 0 branch, 1 agent
	agents      []sessionAgentChoice
	agentIdx    int
	err         string
}

func newWorktreeForm(st styles.Styles, p project.Project, hosts []hostStatus, commands agent.Commands) worktreeFormModel {
	bi := textinput.New()
	bi.Placeholder = tr("e.g. feat/auth or fix-cache")
	bi.CharLimit = 96
	bi.Width = 44
	bi.Prompt = ""
	bi.Focus()

	installed := agent.AllAvailable(context.Background(), commands)
	if len(installed) == 0 {
		installed = agent.All()
	}
	choices := make([]sessionAgentChoice, 0, len(installed))
	for _, a := range installed {
		choices = append(choices, sessionAgentChoice{ID: a.ID(), Label: a.DisplayName()})
	}
	idx := indexOfDefaultAgent(choices, string(p.Agent))

	host := projectHost(p)
	f := worktreeFormModel{
		st:          st,
		projectName: p.Name,
		projectPath: p.Path,
		host:        host,
		branch:      bi,
		focus:       0,
		agents:      choices,
		agentIdx:    idx,
	}
	if host != "local" {
		f.hostDisplay = hostLabel(host, hosts)
		if hs := findRemoteHost(hosts, host); hs != nil {
			f.address = hs.Address
			f.dialHost = hs.DialHost
			if f.dialHost == "" {
				f.dialHost = dialAddrFor(*hs)
			}
			f.user = hs.User
			f.sshPort = hs.SSHPort
			f.mosh = hs.Mosh
		}
	}
	return f
}

func (m worktreeFormModel) Update(msg tea.Msg) (worktreeFormModel, tea.Cmd) {
	if km, ok := msg.(tea.KeyMsg); ok {
		switch km.String() {
		case "esc":
			return m, func() tea.Msg { return newWorktreeCancelMsg{} }
		case "tab", "down":
			m.focus = (m.focus + 1) % 2
			if m.focus == 0 {
				m.branch.Focus()
			} else {
				m.branch.Blur()
			}
			return m, nil
		case "shift+tab", "up":
			m.focus = (m.focus + 1) % 2
			if m.focus == 0 {
				m.branch.Focus()
			} else {
				m.branch.Blur()
			}
			return m, nil
		case "left", "h":
			if m.focus == 1 && len(m.agents) > 0 {
				m.agentIdx = (m.agentIdx - 1 + len(m.agents)) % len(m.agents)
				return m, nil
			}
		case "right", "l":
			if m.focus == 1 && len(m.agents) > 0 {
				m.agentIdx = (m.agentIdx + 1) % len(m.agents)
				return m, nil
			}
		case "enter":
			branch := strings.TrimSpace(m.branch.Value())
			if err := worktree.ValidateBranch(branch); err != nil {
				m.err = err.Error()
				return m, nil
			}
			var chosen agent.ID
			if m.agentIdx >= 0 && m.agentIdx < len(m.agents) {
				chosen = m.agents[m.agentIdx].ID
			}
			return m, func() tea.Msg {
				return newWorktreeSubmitMsg{
					Project:     m.projectName,
					ProjectPath: m.projectPath,
					Branch:      branch,
					Agent:       chosen,
					Host:        m.host,
					Address:     m.address,
					DialHost:    m.dialHost,
					User:        m.user,
					SSHPort:     m.sshPort,
					Mosh:        m.mosh,
				}
			}
		}
	}
	if m.focus == 0 {
		var cmd tea.Cmd
		m.branch, cmd = m.branch.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m worktreeFormModel) View(width int) string {
	st := m.st
	title := st.Emphasis.Render(tr("New worktree") + " · " + m.projectName)
	if m.host != "" && m.host != "local" {
		label := m.hostDisplay
		if label == "" {
			label = m.host
		}
		title += " " + st.HostColor(m.host).Render("@"+label)
	}
	hint := st.Subtitle.Render(tr("Creates <project>/.worktrees/<branch> and opens a parallel agent session."))

	branchLabel := st.Muted.Render(padLabel(tr("branch"), 8))
	agentLabel := st.Muted.Render(padLabel(tr("agent"), 8))
	branchPrefix := "  "
	agentPrefix := "  "
	if m.focus == 0 {
		branchPrefix = st.Emphasis.Render("▌ ")
	} else {
		agentPrefix = st.Emphasis.Render("▌ ")
	}
	agentName := ""
	if m.agentIdx >= 0 && m.agentIdx < len(m.agents) {
		agentName = m.agents[m.agentIdx].Label
	}
	agentVal := st.Muted.Render("◀ ") + st.Emphasis.Render(agentName) + st.Muted.Render(" ▶")
	keys := st.Muted.Render(tr("tab: next   ←/→: agent   enter: create   esc: cancel"))

	parts := []string{
		title,
		hint,
		"",
		branchLabel + branchPrefix + m.branch.View(),
		agentLabel + agentPrefix + agentVal,
		"",
		keys,
	}
	if m.err != "" {
		parts = append(parts, st.StatusError.Render("⚠ "+m.err))
	}
	frameW := max(24, width-2)
	return st.PaneFocused.Width(frameW).Render(strings.Join(parts, "\n"))
}

// createWorktreeSessionCmd creates the worktree at <project>/.worktrees/<branch>,
// writes its .ccmux/agent sidecar, starts a tmux session if needed, and returns
// projectSessionReadyMsg (local) or remoteSessionStartedMsg (remote) so App
// attaches cleanly.
var createWorktreeSessionCmd = func(msg newWorktreeSubmitMsg, cfg config.Config) tea.Cmd {
	return func() tea.Msg {
		if msg.Host != "" && msg.Host != "local" {
			if msg.Address == "" {
				return toastMsg{Text: fmt.Sprintf(tr("no reachable daemon for host: %s"), msg.Host), Kind: toastError, Until: time.Now().Add(5 * time.Second)}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			res, err := daemon.RemoteClient(msg.Address).CreateWorktree(ctx, daemon.CreateWorktreeRequest{
				Project: msg.Project,
				Branch:  msg.Branch,
				Agent:   string(msg.Agent),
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

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		wt, err := worktree.Create(ctx, msg.ProjectPath, msg.Branch, "")
		if err != nil {
			return toastMsg{Text: fmt.Sprintf(tr("worktree failed: %v"), err), Kind: toastError, Until: time.Now().Add(5 * time.Second)}
		}
		agentID := msg.Agent
		if agentID == "" {
			agentID = project.ReadAgent(msg.ProjectPath)
		}
		_ = project.SetAgent(wt.Path, agentID)
		session := worktree.SessionName(msg.Project, wt.Branch)
		has, err := tmux.Has(ctx, session)
		if err != nil {
			return toastMsg{Text: fmt.Sprintf(tr("worktree failed: %v"), err), Kind: toastError, Until: time.Now().Add(5 * time.Second)}
		}
		if !has {
			launch := agent.LaunchCmd(agentID, false, cfg.AgentCommands())
			if err := tmux.NewWithAgent(ctx, session, wt.Path, launch, string(agentID)); err != nil {
				return toastMsg{Text: fmt.Sprintf(tr("worktree failed: %v"), err), Kind: toastError, Until: time.Now().Add(5 * time.Second)}
			}
		}
		return projectSessionReadyMsg{Project: msg.Project + " (" + wt.Branch + ")", Session: session}
	}
}
