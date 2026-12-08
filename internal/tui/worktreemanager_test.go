package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/skzv/ccmux/internal/agent"
	"github.com/skzv/ccmux/internal/config"
	"github.com/skzv/ccmux/internal/daemon"
	"github.com/skzv/ccmux/internal/project"
	"github.com/skzv/ccmux/internal/tui/styles"
)

func TestWorktreeManager_ListAttachDoubleConfirmRemove(t *testing.T) {
	origLoad := loadWorktreesCmd
	origRemove := removeWorktreeCmd
	t.Cleanup(func() {
		loadWorktreesCmd = origLoad
		removeWorktreeCmd = origRemove
	})

	loadWorktreesCmd = func(host, _addr, projName, projPath string, _ []daemon.SessionState) tea.Cmd {
		return func() tea.Msg {
			return worktreesLoadedMsg{
				Host:        host,
				Project:     projName,
				ProjectPath: projPath,
				Worktrees: []daemon.WorktreeInfo{
					{Path: projPath, Branch: "main", Main: true, Session: "c-repo", SessionState: "active"},
					{Path: projPath + "/.worktrees/feat-ui", Branch: "feat/ui", Session: "c-repo-feat-ui", SessionState: "needs_input"},
				},
			}
		}
	}
	removedBranch := ""
	removeWorktreeCmd = func(host, _addr, projName, _projPath, branch string) tea.Cmd {
		removedBranch = branch
		return func() tea.Msg {
			return worktreeRemovedMsg{Host: host, Project: projName, Branch: branch}
		}
	}

	st := styles.Default()
	p := project.Project{Name: "repo", Path: "/tmp/repo", HasGit: true, Agent: agent.IDClaude}
	wm, initCmd := newWorktreeManager(st, p, nil, nil)

	// Deliver initial load.
	for _, msg := range drainCmd(initCmd) {
		if lm, ok := msg.(worktreesLoadedMsg); ok {
			wm, _ = wm.Update(lm)
		}
	}
	if wm.loading {
		t.Fatal("worktreeManager still loading after worktreesLoadedMsg")
	}
	// Idle spinner must not re-arm once loaded.
	if _, cmd := wm.Update(spinner.TickMsg{}); cmd != nil {
		t.Fatal("idle worktreeManager re-armed spinner tick after loading finished")
	}

	view := wm.View(80, 24)
	if !strings.Contains(view, "⎇ main") || !strings.Contains(view, "[main]") || !strings.Contains(view, "⎇ feat/ui") || !strings.Contains(view, "c-repo-feat-ui") {
		t.Fatalf("unexpected manager view:\n%s", view)
	}

	// Pressing `x` on main checkout refuses removal with inline error.
	wm, cmd := wm.Update(keyMsg("x"))
	if cmd != nil || !strings.Contains(wm.err, "main") {
		t.Fatalf("expected inline error removing main checkout, got err=%q cmd=%v", wm.err, cmd)
	}

	// Move down to feat/ui.
	wm, _ = wm.Update(keyMsg("j"))
	if sel := wm.selected(); sel == nil || sel.Branch != "feat/ui" {
		t.Fatalf("cursor did not move to feat/ui: %+v", sel)
	}

	// Enter emits worktreeAttachMsg for feat/ui with its running session.
	wm, attachCmd := wm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if attachCmd == nil {
		t.Fatal("expected attach cmd on Enter")
	}
	att, ok := attachCmd().(worktreeAttachMsg)
	if !ok || att.Branch != "feat/ui" || att.Session != "c-repo-feat-ui" || att.Main {
		t.Fatalf("unexpected worktreeAttachMsg: %+v", att)
	}

	// First `x` arms confirmBranch without deleting yet.
	wm, cmd = wm.Update(keyMsg("x"))
	if cmd != nil || wm.confirmBranch != "feat/ui" || removedBranch != "" {
		t.Fatalf("first x should arm confirmation only: confirm=%q removed=%q cmd=%v", wm.confirmBranch, removedBranch, cmd)
	}
	if !strings.Contains(wm.View(80, 24), "press x again to remove feat/ui") {
		t.Errorf("confirm banner missing from view:\n%s", wm.View(80, 24))
	}

	// Second `x` dispatches removeWorktreeCmd.
	wm, rmCmd := wm.Update(keyMsg("x"))
	if !wm.removing || rmCmd == nil {
		t.Fatalf("second x should start removal: removing=%v cmd=%v", wm.removing, rmCmd)
	}
	msgs := drainCmd(rmCmd)
	if removedBranch != "feat/ui" {
		t.Fatalf("removedBranch = %q, want feat/ui", removedBranch)
	}
	for _, msg := range msgs {
		if rm, ok := msg.(worktreeRemovedMsg); ok {
			wm, _ = wm.Update(rm)
		}
	}
	if wm.removing {
		t.Fatal("removing flag still true after worktreeRemovedMsg")
	}
}

func TestWorktreeManager_RemoteListRemoveAndAttach(t *testing.T) {
	var sawRemoved daemon.RemoveWorktreeRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/worktrees":
			_ = json.NewEncoder(w).Encode([]daemon.WorktreeInfo{
				{Path: "/home/dev/Projects/api", Branch: "main", Main: true},
				{Path: "/home/dev/Projects/api/.worktrees/fix-1", Branch: "fix/1", Session: "c-api-fix-1", SessionState: "idle"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/worktrees/remove":
			_ = json.NewDecoder(r.Body).Decode(&sawRemoved)
			_ = json.NewEncoder(w).Encode(daemon.RemoveWorktreeResponse{
				Worktree:      daemon.WorktreeInfo{Branch: sawRemoved.Branch},
				KilledSession: "c-api-fix-1",
				Host:          "mini",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	addr := strings.TrimPrefix(srv.URL, "http://")

	// Remote list via realLoadWorktreesCmd.
	loaded, ok := realLoadWorktreesCmd("mini", addr, "api", "/home/dev/Projects/api", nil)().(worktreesLoadedMsg)
	if !ok || loaded.Err != nil || len(loaded.Worktrees) != 2 {
		t.Fatalf("realLoadWorktreesCmd remote = %+v", loaded)
	}

	// Remote attach when session is already running returns remoteSessionStartedMsg directly.
	attMsg := realAttachWorktreeCmd(worktreeAttachMsg{
		Project:  "api",
		Branch:   "fix/1",
		Session:  "c-api-fix-1",
		Host:     "mini",
		Address:  addr,
		DialHost: "mini.ts.net",
		User:     "dev",
		SSHPort:  2222,
		Mosh:     true,
	}, config.Defaults())()
	started, ok := attMsg.(remoteSessionStartedMsg)
	if !ok || started.SessionName != "c-api-fix-1" || started.DialHost != "mini.ts.net" || !started.Mosh {
		t.Fatalf("unexpected remote attach msg: %+v", attMsg)
	}

	// Remote remove via realRemoveWorktreeCmd.
	rmMsg, ok := realRemoveWorktreeCmd("mini", addr, "api", "/home/dev/Projects/api", "fix/1")().(worktreeRemovedMsg)
	if !ok || rmMsg.Err != nil || sawRemoved.Project != "api" || sawRemoved.Branch != "fix/1" {
		t.Fatalf("realRemoveWorktreeCmd remote = %+v, sawRemoved=%+v", rmMsg, sawRemoved)
	}
}
