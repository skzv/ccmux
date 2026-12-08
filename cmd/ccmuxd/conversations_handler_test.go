package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skzv/ccmux/internal/config"
	"github.com/skzv/ccmux/internal/daemon"
)

func writeFakeClaudeTranscript(t *testing.T, claudeDir, projSlug, id, userText, assistantText string) {
	t.Helper()
	dir := filepath.Join(claudeDir, "projects", projSlug)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`{"type":"user","cwd":"/Users/demo/Projects/app","timestamp":"2026-12-08T00:00:01Z","message":{"role":"user","content":"` + userText + `"}}`,
		`{"type":"assistant","timestamp":"2026-12-08T00:00:02Z","message":{"role":"assistant","content":[{"type":"text","text":"` + assistantText + `"}]}}`,
	}
	if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestHandleConversationItem_ReadPrefixAmbiguousAndValidation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	claudeDir := filepath.Join(home, ".claude")
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("CURSOR_HOME", filepath.Join(home, ".cursor"))
	t.Setenv("ANTIGRAVITY_HOME", filepath.Join(home, ".gemini", "antigravity-cli"))

	writeFakeClaudeTranscript(t, claudeDir, "-Users-demo-Projects-app", "abc11111-0000-0000-0000-000000000001", "hello one", "reply one")
	writeFakeClaudeTranscript(t, claudeDir, "-Users-demo-Projects-app", "abc22222-0000-0000-0000-000000000002", "hello two", "reply two")

	s := newServer(config.Defaults())
	mux := http.NewServeMux()
	s.routes(mux)

	// 1. Exact ID match returns conversation + messages.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/conversations/abc11111-0000-0000-0000-000000000001?limit=10", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("exact status = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var got daemon.ConversationMessagesResponse
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Conversation.ID != "abc11111-0000-0000-0000-000000000001" || len(got.Messages) != 2 || got.Messages[0].Content != "hello one" {
		t.Fatalf("unexpected response: %+v", got)
	}

	// 2. Unique prefix match works.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/conversations/abc2?agent=claude", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("prefix status = %d (%s), want 200", rec.Code, rec.Body.String())
	}

	// 3. Ambiguous prefix returns 409.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/conversations/abc", nil))
	if rec.Code != http.StatusConflict {
		t.Errorf("ambiguous prefix status = %d, want 409", rec.Code)
	}

	// 4. Unknown ID returns 404.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/conversations/zzzzz", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("unknown id status = %d, want 404", rec.Code)
	}

	// 5. Path traversal / bad agent rejected with 400.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/conversations/..secret", nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("traversal status = %d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/conversations/abc1?agent=bogus", nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("bad agent status = %d, want 400", rec.Code)
	}
}
