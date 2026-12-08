package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skzv/ccmux/internal/agent"
	"github.com/skzv/ccmux/internal/config"
	"github.com/skzv/ccmux/internal/daemon"
	"github.com/skzv/ccmux/internal/project"
	"github.com/skzv/ccmux/internal/tmux"
)

func initTestGitProject(t *testing.T, root, name string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(context.Background(), "git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "initial")
	return dir
}

func TestHandleProjectAgent_UpdatesSidecarAndValidatesBoundary(t *testing.T) {
	root := t.TempDir()
	projDir := filepath.Join(root, "alpha")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := config.Defaults()
	cfg.Projects.Root = root
	s := newServer(cfg)

	// Happy path: switch alpha to codex.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/projects/agent", strings.NewReader(`{"project":"alpha","agent":"codex"}`))
	s.handleProjectAgent(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var got daemon.SetProjectAgentResponse
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Project != "alpha" || got.Agent != "codex" {
		t.Fatalf("unexpected response: %+v", got)
	}
	if read := project.ReadAgent(projDir); read != agent.IDCodex {
		t.Errorf("ReadAgent = %q, want codex", read)
	}

	// Path traversal rejected with 400.
	rec = httptest.NewRecorder()
	s.handleProjectAgent(rec, httptest.NewRequest(http.MethodPost, "/v1/projects/agent", strings.NewReader(`{"project":"../escape","agent":"codex"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("traversal status = %d, want 400", rec.Code)
	}

	// Unknown agent rejected with 400.
	rec = httptest.NewRecorder()
	s.handleProjectAgent(rec, httptest.NewRequest(http.MethodPost, "/v1/projects/agent", strings.NewReader(`{"project":"alpha","agent":"bogus"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("bad agent status = %d, want 400", rec.Code)
	}

	// Missing project returns 404.
	rec = httptest.NewRecorder()
	s.handleProjectAgent(rec, httptest.NewRequest(http.MethodPost, "/v1/projects/agent", strings.NewReader(`{"project":"ghost","agent":"claude"}`)))
	if rec.Code != http.StatusNotFound {
		t.Errorf("missing project status = %d, want 404", rec.Code)
	}
}

func TestHandleWorktrees_FullLifecycle(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	root := t.TempDir()
	projDir := initTestGitProject(t, root, "demo")

	cfg := config.Defaults()
	cfg.Projects.Root = root
	s := newServer(cfg)
	s.startGrace = 0

	liveSessions := map[string]tmux.Session{}
	s.list = func(context.Context) ([]tmux.Session, error) {
		out := make([]tmux.Session, 0, len(liveSessions))
		for _, ts := range liveSessions {
			out = append(out, ts)
		}
		return out, nil
	}
	s.has = func(_ context.Context, name string) (bool, error) {
		_, ok := liveSessions[name]
		return ok, nil
	}
	s.newWithAgent = func(_ context.Context, name, dir, _cmd, _agentID string) error {
		liveSessions[name] = tmux.Session{Name: name, Path: dir}
		return nil
	}
	killed := ""
	s.kill = func(_ context.Context, name string) error {
		killed = name
		delete(liveSessions, name)
		return nil
	}

	mux := http.NewServeMux()
	s.routes(mux)

	// 1. Create worktree via POST /v1/worktrees.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/worktrees", strings.NewReader(`{"project":"demo","branch":"feat/api","agent":"codex"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("create status = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var created daemon.CreateWorktreeResponse
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if created.Session != "c-demo-feat-api" || created.Agent != "codex" || created.Worktree.Branch != "feat/api" {
		t.Fatalf("unexpected create response: %+v", created)
	}
	if got := project.ReadAgent(created.Worktree.Path); got != agent.IDCodex {
		t.Errorf("worktree sidecar agent = %q, want codex", got)
	}

	// Mark session active in daemon state so GET /v1/worktrees enriches SessionState.
	s.seen[created.Session] = &tracked{state: agent.StateActive, agentID: agent.IDCodex, seen: true}

	// 2. List worktrees via GET /v1/worktrees?project=demo.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/worktrees?project=demo", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var listed []daemon.WorktreeInfo
	if err := json.NewDecoder(rec.Body).Decode(&listed); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("expected 2 worktrees (main + feat/api), got %+v", listed)
	}
	foundLinked := false
	for _, w := range listed {
		if w.Branch == "feat/api" && !w.Main && w.Session == "c-demo-feat-api" && w.SessionState == "active" {
			foundLinked = true
		}
	}
	if !foundLinked {
		t.Errorf("linked worktree missing enriched session/state: %+v", listed)
	}

	// 3. Reject invalid startPoint flag injection.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/worktrees", strings.NewReader(`{"project":"demo","branch":"feat/bad","from":"--force"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("flag-injection from status = %d, want 400", rec.Code)
	}

	// 4. Refuse removing primary checkout.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/worktrees/remove", strings.NewReader(`{"project":"demo","branch":"main"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("remove main status = %d, want 400", rec.Code)
	}

	// 5. Remove linked worktree and kill its tmux session.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/worktrees/remove", strings.NewReader(`{"project":"demo","branch":"feat/api"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("remove status = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var removed daemon.RemoveWorktreeResponse
	if err := json.NewDecoder(rec.Body).Decode(&removed); err != nil {
		t.Fatalf("decode remove: %v", err)
	}
	if killed != "c-demo-feat-api" || removed.KilledSession != "c-demo-feat-api" {
		t.Errorf("expected session c-demo-feat-api killed, got killed=%q resp=%+v", killed, removed)
	}
	_ = projDir
}
