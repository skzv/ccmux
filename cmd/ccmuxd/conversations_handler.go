package main

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/skzv/ccmux/internal/agent"
	"github.com/skzv/ccmux/internal/conversations"
	"github.com/skzv/ccmux/internal/daemon"
)

const (
	defaultConversationMessagesLimit = 30
	maxConversationMessagesLimit     = 200
)

// handleConversations returns past agent transcripts (Claude, Codex,
// Cursor, Antigravity) from the daemon's home directory. Sorted most-recent
// first; clients can do their own filtering. Headless / SDK runs are
// excluded by default — they pile up fast in automation and aren't
// usually what a user means by "my conversations".
func (s *server) handleConversations(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	convos, err := conversations.All(conversations.Options{ExcludeHeadless: true})
	if err != nil {
		// Best-effort: even if one walker failed, others may have
		// returned rows. conversations.All only errors when ALL walkers
		// failed, which usually means home dir resolution broke.
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	out := make([]daemon.Conversation, 0, len(convos))
	for _, c := range convos {
		out = append(out, daemon.Conversation{
			ID: c.ID, Agent: string(c.Agent), Project: c.Project,
			Path: c.Path, Preview: c.Preview, Modified: c.LastActivity,
		})
	}
	writeJSON(w, out)
}

// handleConversationItem handles GET /v1/conversations/{id}[?agent=...&limit=30]:
// resolves the conversation strictly from conversations.All (never accepting
// arbitrary filesystem paths) and returns its recent user/assistant turns.
func (s *server) handleConversationItem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/v1/conversations/"))
	if id == "" || strings.Contains(id, "/") || strings.Contains(id, "\\") || strings.Contains(id, "..") {
		http.Error(w, "valid conversation id required", http.StatusBadRequest)
		return
	}

	var agentFilter agent.ID
	if rawAgent := strings.TrimSpace(r.URL.Query().Get("agent")); rawAgent != "" {
		parsed, ok := agent.ParseID(rawAgent)
		if !ok {
			http.Error(w, "unknown agent: "+rawAgent, http.StatusBadRequest)
			return
		}
		agentFilter = parsed
	}

	limit := defaultConversationMessagesLimit
	if q := r.URL.Query().Get("limit"); q != "" {
		var n int
		if _, err := fmt.Sscanf(q, "%d", &n); err == nil && n > 0 {
			limit = min(n, maxConversationMessagesLimit)
		}
	}

	all, err := conversations.All(conversations.Options{ExcludeHeadless: false})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var exact []conversations.Conversation
	var prefix []conversations.Conversation
	for _, c := range all {
		if agentFilter != "" && c.Agent != agentFilter {
			continue
		}
		if c.ID == id {
			exact = append(exact, c)
		} else if strings.HasPrefix(c.ID, id) {
			prefix = append(prefix, c)
		}
	}

	var match conversations.Conversation
	switch {
	case len(exact) == 1:
		match = exact[0]
	case len(exact) > 1:
		http.Error(w, "multiple conversations share that id — pass ?agent= to disambiguate", http.StatusConflict)
		return
	case len(prefix) == 1:
		match = prefix[0]
	case len(prefix) > 1:
		http.Error(w, "ambiguous conversation id prefix — provide more characters or ?agent=", http.StatusConflict)
		return
	default:
		http.Error(w, "conversation not found: "+id, http.StatusNotFound)
		return
	}

	msgs, err := conversations.RecentMessages(match, limit)
	if err != nil {
		http.Error(w, "read conversation: "+err.Error(), http.StatusInternalServerError)
		return
	}
	wireMsgs := make([]daemon.ConversationMessage, 0, len(msgs))
	for _, m := range msgs {
		wireMsgs = append(wireMsgs, daemon.ConversationMessage{
			Role:      m.Role,
			Content:   m.Content,
			Timestamp: m.Timestamp,
		})
	}
	writeJSON(w, daemon.ConversationMessagesResponse{
		Conversation: daemon.Conversation{
			ID:       match.ID,
			Agent:    string(match.Agent),
			Project:  match.Project,
			Path:     match.Path,
			Preview:  match.Preview,
			Modified: match.LastActivity,
		},
		Messages: wireMsgs,
	})
}
