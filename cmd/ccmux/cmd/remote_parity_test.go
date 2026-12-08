package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/skzv/ccmux/internal/config"
	"github.com/skzv/ccmux/internal/daemon"
)

func setupRemoteHostConfig(t *testing.T, srvURL string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	u, err := url.Parse(srvURL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Defaults()
	cfg.Hosts = []config.Host{{Name: "mini", Address: u.Hostname(), Port: port}}
	if err := config.Save(cfg); err != nil {
		t.Fatalf("save config: %v", err)
	}
}

func TestCLI_RemoteProjectSetAgentAndWorktrees(t *testing.T) {
	var sawAgent daemon.SetProjectAgentRequest
	var sawCreate daemon.CreateWorktreeRequest
	var sawRemove daemon.RemoveWorktreeRequest
	var sawListProject string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/projects/agent":
			_ = json.NewDecoder(r.Body).Decode(&sawAgent)
			_ = json.NewEncoder(w).Encode(daemon.SetProjectAgentResponse{
				Project: sawAgent.Project,
				Path:    "/home/dev/Projects/" + sawAgent.Project,
				Agent:   sawAgent.Agent,
				Host:    "mini",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/worktrees":
			_ = json.NewDecoder(r.Body).Decode(&sawCreate)
			_ = json.NewEncoder(w).Encode(daemon.CreateWorktreeResponse{
				Worktree: daemon.WorktreeInfo{Path: "/home/dev/Projects/ccmux/.worktrees/feat-x", Branch: sawCreate.Branch},
				Session:  "c-ccmux-feat-x",
				Agent:    "codex",
				Host:     "mini",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/worktrees":
			sawListProject = r.URL.Query().Get("project")
			_ = json.NewEncoder(w).Encode([]daemon.WorktreeInfo{
				{Path: "/home/dev/Projects/ccmux", Branch: "main", Main: true},
				{Path: "/home/dev/Projects/ccmux/.worktrees/feat-x", Branch: "feat/x", Session: "c-ccmux-feat-x", SessionState: "active"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/worktrees/remove":
			_ = json.NewDecoder(r.Body).Decode(&sawRemove)
			_ = json.NewEncoder(w).Encode(daemon.RemoveWorktreeResponse{
				Worktree:      daemon.WorktreeInfo{Path: "/home/dev/Projects/ccmux/.worktrees/feat-x", Branch: sawRemove.Branch},
				KilledSession: "c-ccmux-feat-x",
				Host:          "mini",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	setupRemoteHostConfig(t, srv.URL)

	// 1. ccmux project set-agent ccmux codex --host mini
	cmd := newProjectSetAgentCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"ccmux", "codex", "--host", "mini"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("project set-agent --host failed: %v", err)
	}
	if sawAgent.Project != "ccmux" || sawAgent.Agent != "codex" {
		t.Fatalf("unexpected SetProjectAgentRequest: %+v", sawAgent)
	}
	if !strings.Contains(out.String(), "ccmux (mini): agent → codex") {
		t.Errorf("unexpected stdout: %q", out.String())
	}

	// 2. ccmux worktree new ccmux feat/x --agent codex --no-attach --host mini
	out.Reset()
	wtNew := newWorktreeNewCmd()
	wtNew.SetOut(&out)
	wtNew.SetArgs([]string{"ccmux", "feat/x", "--agent", "codex", "--no-attach", "--host", "mini"})
	if err := wtNew.Execute(); err != nil {
		t.Fatalf("worktree new --host failed: %v", err)
	}
	if sawCreate.Project != "ccmux" || sawCreate.Branch != "feat/x" || sawCreate.Agent != "codex" {
		t.Fatalf("unexpected CreateWorktreeRequest: %+v", sawCreate)
	}
	if !strings.Contains(out.String(), "c-ccmux-feat-x") || !strings.Contains(out.String(), "host mini") {
		t.Errorf("unexpected stdout: %q", out.String())
	}

	// 3. ccmux worktree list ccmux --host mini
	out.Reset()
	wtList := newWorktreeListCmd()
	wtList.SetOut(&out)
	wtList.SetArgs([]string{"ccmux", "--host", "mini"})
	if err := wtList.Execute(); err != nil {
		t.Fatalf("worktree list --host failed: %v", err)
	}
	if sawListProject != "ccmux" || !strings.Contains(out.String(), "c-ccmux-feat-x") {
		t.Errorf("unexpected list: project=%q out=%q", sawListProject, out.String())
	}

	// 4. ccmux worktree remove ccmux feat/x --force --host mini
	out.Reset()
	wtRm := newWorktreeRemoveCmd()
	wtRm.SetOut(&out)
	wtRm.SetArgs([]string{"ccmux", "feat/x", "--force", "--host", "mini"})
	if err := wtRm.Execute(); err != nil {
		t.Fatalf("worktree remove --host failed: %v", err)
	}
	if sawRemove.Project != "ccmux" || sawRemove.Branch != "feat/x" || !sawRemove.Force {
		t.Fatalf("unexpected RemoveWorktreeRequest: %+v", sawRemove)
	}
	if !strings.Contains(out.String(), "on mini") {
		t.Errorf("unexpected remove stdout: %q", out.String())
	}
}
