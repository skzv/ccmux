package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/skzv/ccmux/internal/daemon"
)

// handleListSessions returns daemon.Sessions verbatim. The result is
// already in a clean JSON shape the agent can consume directly.
func (s *Server) handleListSessions(ctx context.Context, _ json.RawMessage) (any, error) {
	out, err := s.client.Sessions(ctx)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	if out == nil {
		out = []daemon.SessionState{}
	}
	return out, nil
}

type readPaneArgs struct {
	Name  string `json:"name"`
	Lines int    `json:"lines,omitempty"`
}

func (s *Server) handleReadPane(ctx context.Context, raw json.RawMessage) (any, error) {
	var a readPaneArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &invalidArgs{msg: "read_pane: " + err.Error()}
	}
	if a.Name == "" {
		return nil, &invalidArgs{msg: "read_pane: 'name' is required"}
	}
	if a.Lines < 0 {
		return nil, &invalidArgs{msg: "read_pane: 'lines' must be >= 0"}
	}
	if a.Lines > 500 {
		// Cap so a malicious or buggy agent can't drag down the
		// daemon by asking for the full scrollback every call.
		a.Lines = 500
	}
	out, err := s.client.Preview(ctx, a.Name, a.Lines)
	if err != nil {
		return nil, fmt.Errorf("read pane %q: %w", a.Name, err)
	}
	return out, nil
}

func (s *Server) handleListProjects(ctx context.Context, _ json.RawMessage) (any, error) {
	out, err := s.client.Projects(ctx)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	if out == nil {
		out = []daemon.ProjectInfo{}
	}
	return out, nil
}

func (s *Server) handleListConversations(ctx context.Context, _ json.RawMessage) (any, error) {
	out, err := s.client.Conversations(ctx)
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	if out == nil {
		out = []daemon.Conversation{}
	}
	return out, nil
}

type readConversationArgs struct {
	ID    string `json:"id"`
	Agent string `json:"agent,omitempty"`
	Limit int    `json:"limit,omitempty"`
}

func (s *Server) handleReadConversation(ctx context.Context, raw json.RawMessage) (any, error) {
	var a readConversationArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &invalidArgs{msg: "read_conversation: " + err.Error()}
	}
	if a.ID == "" {
		return nil, &invalidArgs{msg: "read_conversation: 'id' is required"}
	}
	if a.Limit < 0 {
		return nil, &invalidArgs{msg: "read_conversation: 'limit' must be >= 0"}
	}
	if a.Limit > 200 {
		a.Limit = 200
	}
	out, err := s.client.ConversationMessages(ctx, a.ID, a.Agent, a.Limit)
	if err != nil {
		return nil, fmt.Errorf("read conversation %q: %w", a.ID, err)
	}
	if out.Messages == nil {
		out.Messages = []daemon.ConversationMessage{}
	}
	return out, nil
}

func (s *Server) handleListWorktrees(ctx context.Context, raw json.RawMessage) (any, error) {
	var a projectArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &invalidArgs{msg: "list_worktrees: " + err.Error()}
	}
	if a.Project == "" {
		return nil, &invalidArgs{msg: "list_worktrees: 'project' is required"}
	}
	out, err := s.client.ListWorktrees(ctx, a.Project)
	if err != nil {
		return nil, fmt.Errorf("list worktrees %q: %w", a.Project, err)
	}
	if out == nil {
		out = []daemon.WorktreeInfo{}
	}
	return out, nil
}

// handleGetUsage reports the daemon's default rolling window (5 hours;
// window_seconds in each summary), and Claude's current session block
// (claude_block) as the daemon reports it. It takes no window argument, but a
// "rolling window" invites one and unknown arguments are tolerated, so
// "window":"-5h", "0s" and "24h" alike used to return five hours of
// data as if asked for. A window is refused instead of silently
// ignored.
func (s *Server) handleGetUsage(ctx context.Context, raw json.RawMessage) (any, error) {
	var a struct {
		Window json.RawMessage `json:"window"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &invalidArgs{msg: "get_usage: " + err.Error()}
	}
	if len(a.Window) > 0 && string(a.Window) != "null" {
		return nil, &invalidArgs{msg: `get_usage: "window" is not supported — usage always covers the daemon's rolling 5-hour window (window_seconds in the result); call it with no arguments`}
	}
	out, err := s.client.Usage(ctx)
	if err != nil {
		return nil, fmt.Errorf("get usage: %w", err)
	}
	return out, nil
}

func (s *Server) handleListMachines(ctx context.Context, _ json.RawMessage) (any, error) {
	out, err := s.client.Peers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list machines: %w", err)
	}
	if out == nil {
		out = []daemon.PeerInfo{}
	}
	return out, nil
}

type projectArgs struct {
	Project string `json:"project"`
}

func (s *Server) handleListNotes(ctx context.Context, raw json.RawMessage) (any, error) {
	var a projectArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &invalidArgs{msg: "list_notes: " + err.Error()}
	}
	if a.Project == "" {
		return nil, &invalidArgs{msg: "list_notes: 'project' is required"}
	}
	out, err := s.client.Notes(ctx, a.Project)
	if err != nil {
		return nil, fmt.Errorf("list notes %q: %w", a.Project, err)
	}
	if out == nil {
		out = []daemon.NoteEntry{}
	}
	return out, nil
}

type readNoteArgs struct {
	Project string `json:"project"`
	Path    string `json:"path"`
}

func (s *Server) handleReadNote(ctx context.Context, raw json.RawMessage) (any, error) {
	var a readNoteArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &invalidArgs{msg: "read_note: " + err.Error()}
	}
	if a.Project == "" || a.Path == "" {
		return nil, &invalidArgs{msg: "read_note: 'project' and 'path' are required"}
	}
	out, err := s.client.NoteContent(ctx, a.Project, a.Path)
	if err != nil {
		return nil, fmt.Errorf("read note %q/%q: %w", a.Project, a.Path, err)
	}
	return out, nil
}

type searchNotesArgs struct {
	Project string `json:"project"`
	Query   string `json:"query"`
}

func (s *Server) handleSearchNotes(ctx context.Context, raw json.RawMessage) (any, error) {
	var a searchNotesArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &invalidArgs{msg: "search_notes: " + err.Error()}
	}
	if a.Project == "" || a.Query == "" {
		return nil, &invalidArgs{msg: "search_notes: 'project' and 'query' are required"}
	}
	out, err := s.client.SearchNotes(ctx, a.Project, a.Query)
	if err != nil {
		return nil, fmt.Errorf("search notes %q (%q): %w", a.Project, a.Query, err)
	}
	if out == nil {
		out = []daemon.SearchHit{}
	}
	return out, nil
}

func (s *Server) handleGetHealth(ctx context.Context, _ json.RawMessage) (any, error) {
	out, err := s.client.Health(ctx)
	if err != nil {
		return nil, fmt.Errorf("daemon health: %w", err)
	}
	return out, nil
}

// --- mutating handlers (only registered when --allow-mutate) ---------

type spawnSessionArgs struct {
	Project  string `json:"project"`
	Path     string `json:"path,omitempty"`
	Agent    string `json:"agent,omitempty"`
	Continue bool   `json:"continue,omitempty"`
	Name     string `json:"name,omitempty"`
}

func (s *Server) handleSpawnSession(ctx context.Context, raw json.RawMessage) (any, error) {
	var a spawnSessionArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &invalidArgs{msg: "spawn_session: " + err.Error()}
	}
	if a.Project == "" {
		return nil, &invalidArgs{msg: "spawn_session: 'project' is required"}
	}
	out, err := s.client.NewSession(ctx, daemon.NewSessionRequest{
		Project:  a.Project,
		Path:     a.Path,
		Agent:    a.Agent,
		Continue: a.Continue,
		Name:     a.Name,
	})
	if err != nil {
		return nil, fmt.Errorf("spawn session in %q: %w", a.Project, err)
	}
	return out, nil
}

type spawnBareArgs struct {
	Name  string `json:"name,omitempty"`
	Path  string `json:"path,omitempty"`
	Agent string `json:"agent,omitempty"`
}

func (s *Server) handleSpawnBareSession(ctx context.Context, raw json.RawMessage) (any, error) {
	var a spawnBareArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &invalidArgs{msg: "spawn_bare_session: " + err.Error()}
	}
	out, err := s.client.NewBareSession(ctx, daemon.NewBareSessionRequest{
		Name:  a.Name,
		Path:  a.Path,
		Agent: a.Agent,
	})
	if err != nil {
		return nil, fmt.Errorf("spawn bare session: %w", err)
	}
	return out, nil
}

type sendKeysArgs struct {
	Name string `json:"name"`
	Keys string `json:"keys"`
}

func (s *Server) handleSendKeys(ctx context.Context, raw json.RawMessage) (any, error) {
	var a sendKeysArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &invalidArgs{msg: "send_keys: " + err.Error()}
	}
	if a.Name == "" || a.Keys == "" {
		return nil, &invalidArgs{msg: "send_keys: 'name' and 'keys' are required"}
	}
	if err := s.client.SendKeys(ctx, a.Name, a.Keys); err != nil {
		return nil, fmt.Errorf("send keys to %q: %w", a.Name, err)
	}
	return map[string]string{"status": "sent", "name": a.Name}, nil
}

type killArgs struct {
	Name string `json:"name"`
}

func (s *Server) handleKillSession(ctx context.Context, raw json.RawMessage) (any, error) {
	var a killArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &invalidArgs{msg: "kill_session: " + err.Error()}
	}
	if a.Name == "" {
		return nil, &invalidArgs{msg: "kill_session: 'name' is required"}
	}
	if err := s.client.Kill(ctx, a.Name); err != nil {
		return nil, fmt.Errorf("kill %q: %w", a.Name, err)
	}
	return map[string]string{"status": "killed", "name": a.Name}, nil
}

type muteSessionArgs struct {
	Name  string `json:"name"`
	Muted *bool  `json:"muted"`
}

func (s *Server) handleMuteSession(ctx context.Context, raw json.RawMessage) (any, error) {
	var a muteSessionArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &invalidArgs{msg: "mute_session: " + err.Error()}
	}
	if a.Name == "" || a.Muted == nil {
		return nil, &invalidArgs{msg: "mute_session: 'name' and 'muted' are required"}
	}
	if err := s.client.SetMuted(ctx, a.Name, *a.Muted); err != nil {
		return nil, fmt.Errorf("mute session %q: %w", a.Name, err)
	}
	return map[string]any{"name": a.Name, "muted": *a.Muted}, nil
}

type setProjectAgentArgs struct {
	Project string `json:"project"`
	Agent   string `json:"agent"`
}

func (s *Server) handleSetProjectAgent(ctx context.Context, raw json.RawMessage) (any, error) {
	var a setProjectAgentArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &invalidArgs{msg: "set_project_agent: " + err.Error()}
	}
	if a.Project == "" || a.Agent == "" {
		return nil, &invalidArgs{msg: "set_project_agent: 'project' and 'agent' are required"}
	}
	out, err := s.client.SetProjectAgent(ctx, daemon.SetProjectAgentRequest{
		Project: a.Project,
		Agent:   a.Agent,
	})
	if err != nil {
		return nil, fmt.Errorf("set project agent %q: %w", a.Project, err)
	}
	return out, nil
}

type createWorktreeArgs struct {
	Project string `json:"project"`
	Branch  string `json:"branch"`
	Agent   string `json:"agent,omitempty"`
	From    string `json:"from,omitempty"`
}

func (s *Server) handleCreateWorktree(ctx context.Context, raw json.RawMessage) (any, error) {
	var a createWorktreeArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &invalidArgs{msg: "create_worktree: " + err.Error()}
	}
	if a.Project == "" || a.Branch == "" {
		return nil, &invalidArgs{msg: "create_worktree: 'project' and 'branch' are required"}
	}
	out, err := s.client.CreateWorktree(ctx, daemon.CreateWorktreeRequest{
		Project: a.Project,
		Branch:  a.Branch,
		Agent:   a.Agent,
		From:    a.From,
	})
	if err != nil {
		return nil, fmt.Errorf("create worktree %q/%q: %w", a.Project, a.Branch, err)
	}
	return out, nil
}

type removeWorktreeArgs struct {
	Project     string `json:"project"`
	Branch      string `json:"branch"`
	Force       bool   `json:"force,omitempty"`
	KeepSession bool   `json:"keep_session,omitempty"`
}

func (s *Server) handleRemoveWorktree(ctx context.Context, raw json.RawMessage) (any, error) {
	var a removeWorktreeArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &invalidArgs{msg: "remove_worktree: " + err.Error()}
	}
	if a.Project == "" || a.Branch == "" {
		return nil, &invalidArgs{msg: "remove_worktree: 'project' and 'branch' are required"}
	}
	out, err := s.client.RemoveWorktree(ctx, daemon.RemoveWorktreeRequest{
		Project:     a.Project,
		Branch:      a.Branch,
		Force:       a.Force,
		KeepSession: a.KeepSession,
	})
	if err != nil {
		return nil, fmt.Errorf("remove worktree %q/%q: %w", a.Project, a.Branch, err)
	}
	return out, nil
}
