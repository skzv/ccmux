package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/skzv/ccmux/internal/agent"
	"github.com/skzv/ccmux/internal/config"
	"github.com/skzv/ccmux/internal/daemon"
	"github.com/skzv/ccmux/internal/project"
	"github.com/skzv/ccmux/internal/tui/styles"
)

func TestWorktreeForm_ValidationAndSubmit(t *testing.T) {
	st := styles.Default()
	p := project.Project{Name: "ccmux", Path: "/Users/demo/Projects/ccmux", HasGit: true, Agent: agent.IDCodex}
	f := newWorktreeForm(st, p, nil, agent.Commands{})

	// Invalid branch keeps form open with error.
	f.branch.SetValue("../bad")
	f, cmd := f.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || f.err == "" {
		t.Fatalf("expected inline error for invalid branch, got err=%q cmd=%v", f.err, cmd)
	}

	// Valid branch emits newWorktreeSubmitMsg.
	f.branch.SetValue("feat/parallel")
	f, cmd = f.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected submit cmd")
	}
	msg, ok := cmd().(newWorktreeSubmitMsg)
	if !ok {
		t.Fatalf("got %T, want newWorktreeSubmitMsg", msg)
	}
	if msg.Project != "ccmux" || msg.Branch != "feat/parallel" {
		t.Fatalf("unexpected submit payload: %+v", msg)
	}
}

func TestProjects_WKeyOpensWorktreeModalForGitProject(t *testing.T) {
	st := styles.Default()
	m := newProjects(st, DefaultKeymap())
	m.SetProjects([]project.Project{
		{Name: "repo", Path: "/tmp/repo", HasGit: true, Agent: agent.IDClaude},
		{Name: "notes-only", Path: "/tmp/notes-only", HasGit: false, Agent: agent.IDClaude},
	})

	// On git project: opens worktree manager modal; `n` opens create form.
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	if m.worktreeMgr == nil || !m.capturesInput() {
		t.Fatal("pressing w on a git project should open worktreeMgr and capture input")
	}

	// `n` inside manager opens the create form modal.
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	if cmd != nil {
		m, _ = m.Update(cmd())
	}
	if m.worktreeForm == nil {
		t.Fatal("pressing n in worktreeMgr should open worktreeForm")
	}

	// Esc dismisses create form, second Esc dismisses manager.
	m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil {
		m, _ = m.Update(cmd())
	}
	if m.worktreeForm != nil {
		t.Fatal("esc should dismiss worktreeForm")
	}
	m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil {
		m, _ = m.Update(cmd())
	}
	if m.worktreeMgr != nil {
		t.Fatal("second esc should dismiss worktreeMgr")
	}

	// On non-git project: does not open modal, emits warning toast.
	m.cursor = 1
	m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	if m.worktreeMgr != nil || m.worktreeForm != nil {
		t.Fatal("non-git project should not open worktree modal")
	}
	if cmd == nil {
		t.Fatal("expected toast cmd for non-git project")
	}
	if toast, ok := cmd().(toastMsg); !ok || toast.Kind != toastWarning {
		t.Fatalf("expected warning toast, got %+v", toast)
	}
}

func TestRenderSessionLine_ShowsWorktreeBadge(t *testing.T) {
	st := styles.Default()
	row := renderSessionLine(st, daemon.SessionState{
		Name:  "c-ccmux-feat-auth",
		Host:  "local",
		State: "active",
		Path:  "/Users/demo/Projects/ccmux/.worktrees/feat-auth",
	}, 90)
	if !strings.Contains(row, "⎇ feat-auth") {
		t.Errorf("worktree session row missing branch badge: %q", row)
	}
}

func TestRemoteProject_WorktreeAndAgentSwitch(t *testing.T) {
	var gotAgentReq daemon.SetProjectAgentRequest
	var gotWTReq daemon.CreateWorktreeRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/projects/agent":
			_ = json.NewDecoder(r.Body).Decode(&gotAgentReq)
			_ = json.NewEncoder(w).Encode(daemon.SetProjectAgentResponse{
				Project: gotAgentReq.Project,
				Path:    "/home/dev/Projects/" + gotAgentReq.Project,
				Agent:   gotAgentReq.Agent,
				Host:    "mini",
			})
		case "/v1/worktrees":
			_ = json.NewDecoder(r.Body).Decode(&gotWTReq)
			_ = json.NewEncoder(w).Encode(daemon.CreateWorktreeResponse{
				Worktree: daemon.WorktreeInfo{Path: "/home/dev/Projects/repo/.worktrees/feat-x", Branch: gotWTReq.Branch},
				Session:  "c-repo-feat-x",
				Agent:    gotWTReq.Agent,
				Host:     "mini",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	addr := strings.TrimPrefix(srv.URL, "http://")
	hosts := []hostStatus{{Name: "mini", Address: addr, DialHost: "mini.ts.net", User: "dev", SSHPort: 2222, Mosh: true, OK: true}}

	st := styles.Default()
	m := newProjects(st, DefaultKeymap())
	m.SetHosts(hosts)
	m.SetProjects([]project.Project{
		{Name: "repo", Host: "mini", HostKey: "mini", Path: "/home/dev/Projects/repo", HasGit: true, Agent: agent.IDClaude},
	})

	// `a` on remote project dispatches POST /v1/projects/agent and returns projectAgentSwitchedMsg with Host="mini".
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	if cmd == nil {
		t.Fatal("expected remote agent switch cmd")
	}
	msgs := drainCmd(cmd)
	var switched *projectAgentSwitchedMsg
	for _, msg := range msgs {
		if s, ok := msg.(projectAgentSwitchedMsg); ok {
			switched = &s
		}
	}
	if switched == nil {
		t.Fatalf("expected projectAgentSwitchedMsg, got %#v", msgs)
	}
	if gotAgentReq.Project != "repo" || switched.Host != "mini" || switched.Agent == agent.IDClaude {
		t.Fatalf("remote agent switch mismatch: req=%+v msg=%+v", gotAgentReq, switched)
	}
	m.SetProjectAgent(switched.Host, switched.Path, switched.Agent)
	if m.projects[0].Agent != switched.Agent {
		t.Errorf("SetProjectAgent did not update remote project agent: got %q, want %q", m.projects[0].Agent, switched.Agent)
	}

	// `w` on remote git project opens worktree manager tagged with @mini; `n` opens create form.
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	if m.worktreeMgr == nil {
		t.Fatal("expected worktreeMgr for remote git project")
	}
	if !strings.Contains(m.worktreeMgr.View(80, 24), "@mini") {
		t.Errorf("remote worktree manager should display @mini badge: %s", m.worktreeMgr.View(80, 24))
	}
	m, newCmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	if newCmd != nil {
		m, _ = m.Update(newCmd())
	}
	if m.worktreeForm == nil {
		t.Fatal("expected worktreeForm after pressing n in remote worktreeMgr")
	}
	if !strings.Contains(m.worktreeForm.View(80), "@mini") {
		t.Errorf("remote worktree modal should display @mini badge: %s", m.worktreeForm.View(80))
	}
	m.worktreeForm.branch.SetValue("feat/x")
	m, submitCmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if submitCmd == nil {
		t.Fatal("expected submit cmd")
	}
	sub, ok := submitCmd().(newWorktreeSubmitMsg)
	if !ok || sub.Host != "mini" || sub.Address != addr || sub.DialHost != "mini.ts.net" || !sub.Mosh {
		t.Fatalf("unexpected remote worktree submit msg: %+v", sub)
	}
	resMsg := createWorktreeSessionCmd(sub, config.Defaults())()
	started, ok := resMsg.(remoteSessionStartedMsg)
	if !ok {
		t.Fatalf("expected remoteSessionStartedMsg, got %T (%+v)", resMsg, resMsg)
	}
	if started.SessionName != "c-repo-feat-x" || started.DialHost != "mini.ts.net" || started.User != "dev" || started.SSHPort != 2222 || !started.Mosh {
		t.Fatalf("unexpected remoteSessionStartedMsg: %+v", started)
	}
	if gotWTReq.Project != "repo" || gotWTReq.Branch != "feat/x" {
		t.Errorf("unexpected remote CreateWorktreeRequest: %+v", gotWTReq)
	}
}
