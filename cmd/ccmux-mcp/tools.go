package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/skzv/ccmux/internal/daemon"
)

// DaemonClient is the subset of internal/daemon.Client that ccmux-mcp
// uses. Defining it as an interface keeps tests independent of the
// real daemon — handler_test.go drops in a fake that records calls
// and returns canned data.
type DaemonClient interface {
	Sessions(ctx context.Context) ([]daemon.SessionState, error)
	Preview(ctx context.Context, name string, lines int) (daemon.PreviewResponse, error)
	Projects(ctx context.Context) ([]daemon.ProjectInfo, error)
	Conversations(ctx context.Context) ([]daemon.Conversation, error)
	ConversationMessages(ctx context.Context, id, agentID string, limit int) (daemon.ConversationMessagesResponse, error)
	ListWorktrees(ctx context.Context, project string) ([]daemon.WorktreeInfo, error)
	Usage(ctx context.Context) (daemon.AgentUsage, error)
	Peers(ctx context.Context) ([]daemon.PeerInfo, error)
	Notes(ctx context.Context, project string) ([]daemon.NoteEntry, error)
	NoteContent(ctx context.Context, project, rel string) (daemon.NoteContent, error)
	SearchNotes(ctx context.Context, project, query string) ([]daemon.SearchHit, error)
	Health(ctx context.Context) (daemon.HealthInfo, error)

	NewSession(ctx context.Context, req daemon.NewSessionRequest) (daemon.SessionState, error)
	NewBareSession(ctx context.Context, req daemon.NewBareSessionRequest) (daemon.NewBareSessionResponse, error)
	SendKeys(ctx context.Context, name, keys string) error
	Kill(ctx context.Context, name string) error
	SetMuted(ctx context.Context, name string, muted bool) error
	SetProjectAgent(ctx context.Context, req daemon.SetProjectAgentRequest) (daemon.SetProjectAgentResponse, error)
	CreateWorktree(ctx context.Context, req daemon.CreateWorktreeRequest) (daemon.CreateWorktreeResponse, error)
	RemoveWorktree(ctx context.Context, req daemon.RemoveWorktreeRequest) (daemon.RemoveWorktreeResponse, error)
}

// Tool describes one MCP tool — its name (registry key), one-line
// description shown to the agent, JSON Schema for its arguments, and
// the handler that runs it.
type Tool struct {
	Description string
	InputSchema map[string]any
	Handler     ToolHandler
	// Mutating tools change state (spawn, type, kill). The dispatcher
	// runs them exclusively, in wire order, relative to every other
	// call — see dispatch.go.
	Mutating bool
	// Timeout overrides defaultToolTimeout for this tool; zero keeps
	// the default.
	Timeout time.Duration
}

// healthTimeout is get_daemon_health's budget. It's the "is the daemon
// alive?" first probe, so it must answer fast — against a hung daemon
// the 30s default made it the slowest way to find out. A var only so
// tests can shrink it.
var healthTimeout = 5 * time.Second

// ToolHandler is the unified shape every tool handler implements.
// Receives raw JSON args (validate inside) and returns a serializable
// result. Return an *invalidArgs error for bad arguments — the
// dispatcher converts it to a JSON-RPC -32602.
type ToolHandler func(ctx context.Context, raw json.RawMessage) (any, error)

// buildTools is the tool registry. The mutating tools are only added
// when Server.allowMutate is true.
func buildTools(s *Server) map[string]Tool {
	t := map[string]Tool{
		"list_sessions": {
			Description: "List every ccmux/tmux session known to the local ccmuxd, with state (active / idle / needs_input / error), agent, project, host, and last-change time. Use this to answer 'what's running' across all your projects and machines.",
			InputSchema: emptySchema(),
			Handler:     wrap(s.handleListSessions),
		},
		"read_pane": {
			Description: "Return the last N lines of a session's agent pane — the pane its agent runs in, even when another window is active (default 24, max 500). Lets you inspect a session's current screen content without attaching. Useful for 'what is this session doing right now?'",
			InputSchema: object(map[string]any{
				"name": stringSchema("tmux session name (from list_sessions[].name)", true),
				"lines": numberSchema(
					"how many trailing lines to capture (default 24, max 500)",
					false,
				),
			}, []string{"name"}),
			Handler: wrap(s.handleReadPane),
		},
		"list_projects": {
			Description: "List every project ccmux knows about (every directory under the configured projects root with CLAUDE.md or a .git directory). Includes agent assignment, last-modified time, and whether it has a docs/ tree or CLAUDE.md.",
			InputSchema: emptySchema(),
			Handler:     wrap(s.handleListProjects),
		},
		"list_conversations": {
			Description: "List past coding-agent conversations (Claude / Codex / Antigravity / Cursor / Pi / Grok) sorted by recency. Each entry has the resumable agent ID, the project, the working directory, and a preview of the first user message.",
			InputSchema: emptySchema(),
			Handler:     wrap(s.handleListConversations),
		},
		"read_conversation": {
			Description: "Read recent user and assistant turns from a past coding-agent conversation identified by ID (or unique ID prefix from list_conversations[].id).",
			InputSchema: object(map[string]any{
				"id":    stringSchema("conversation ID or unique prefix (from list_conversations[].id)", true),
				"agent": stringSchema("optional agent filter (claude | codex | antigravity | cursor | …) to disambiguate colliding IDs", false),
				"limit": numberSchema("maximum number of recent turns to return (default 30, max 200)", false),
			}, []string{"id"}),
			Handler: wrap(s.handleReadConversation),
		},
		"list_worktrees": {
			Description: "List Git worktrees for a managed project under the daemon's projects root, enriched with any matching running tmux session and state.",
			InputSchema: object(map[string]any{
				"project": stringSchema("project name (from list_projects[].name)", true),
			}, []string{"project"}),
			Handler: wrap(s.handleListWorktrees),
		},
		"get_usage": {
			Description: "Get aggregated per-agent token + estimated cost over the daemon's rolling 5-hour window (fixed: takes no arguments). Returns per-agent prompt counts, input/output tokens, and a USD estimate from published API rates, plus claude_block: Claude's current 5-hour subscription session block as the ccmux dashboard's quota bar counts it (active, start, reset_at, prompts, tokens, estimated_cost). Use claude_block for 'how much of my Claude quota is used / when does it reset'.",
			InputSchema: emptySchema(),
			Handler:     wrap(s.handleGetUsage),
		},
		"list_machines": {
			Description: "List every tailnet peer the daemon can see, with whether each runs ccmuxd. Use this to discover other machines that can host sessions.",
			InputSchema: emptySchema(),
			Handler:     wrap(s.handleListMachines),
		},
		"list_notes": {
			Description: "List every markdown note in the named project's tree, grouped by directory. Returns per-note relative path, display label, and mtime.",
			InputSchema: object(map[string]any{
				"project": stringSchema("project name (from list_projects[].name)", true),
			}, []string{"project"}),
			Handler: wrap(s.handleListNotes),
		},
		"read_note": {
			Description: "Read one markdown note's full contents.",
			InputSchema: object(map[string]any{
				"project": stringSchema("project name (from list_projects[].name)", true),
				"path":    stringSchema("project-relative slash-separated path (from list_notes[].rel)", true),
			}, []string{"project", "path"}),
			Handler: wrap(s.handleReadNote),
		},
		"search_notes": {
			Description: "Case-insensitive literal search across a project's notes tree. Returns matching file path, line number, and the matching line trimmed.",
			InputSchema: object(map[string]any{
				"project": stringSchema("project name (from list_projects[].name)", true),
				"query":   stringSchema("literal substring to find (case-insensitive)", true),
			}, []string{"project", "query"}),
			Handler: wrap(s.handleSearchNotes),
		},
		"get_daemon_health": {
			Description: "Return ccmuxd health: hostname, version, session count, and sleep-prevention mode. Useful as a first probe to confirm the daemon is alive.",
			InputSchema: emptySchema(),
			Handler:     wrap(s.handleGetHealth),
			Timeout:     healthTimeout,
		},
	}
	if s.allowMutate {
		t["spawn_session"] = Tool{
			Description: "Spawn a new agent session in an existing project. Equivalent to opening the Projects tab in the TUI and hitting 'n'. Returns the new tmux session name. Requires ccmux-mcp --allow-mutate.",
			InputSchema: object(map[string]any{
				"project":  stringSchema("project name (from list_projects[].name)", true),
				"path":     stringSchema("working directory; defaults to the project's path on the daemon's host", false),
				"agent":    stringSchema("agent to launch (claude | codex | antigravity | cursor | pi | grok). Empty = project's recorded default.", false),
				"continue": boolSchema("resume the latest session in this project instead of starting fresh", false),
				"name":     stringSchema("explicit tmux session name. Empty = derived from project path.", false),
			}, []string{"project"}),
			Handler:  wrap(s.handleSpawnSession),
			Mutating: true,
		}
		t["spawn_bare_session"] = Tool{
			Description: "Spawn a bare (project-less) agent session. Just a tmux session running the picked agent (or $SHELL) at the given path. Requires ccmux-mcp --allow-mutate.",
			InputSchema: object(map[string]any{
				"name":  stringSchema("explicit tmux session name. Empty = daemon picks one.", false),
				"path":  stringSchema("working directory on the daemon's host. Empty = $HOME on the daemon.", false),
				"agent": stringSchema("agent to launch, or 'shell' for no agent. Empty = daemon default.", false),
			}, nil),
			Handler:  wrap(s.handleSpawnBareSession),
			Mutating: true,
		}
		t["send_keys"] = Tool{
			Description: "Send keystrokes into the pane a session's agent runs in (even when the user has another window active) — the same as typing into the user's session, so use with care. `keys` is one tmux send-keys argument: if the whole string is a tmux key name (Enter, C-c, Escape, Up, Tab, …) that key is pressed; anything else is typed literally, so 'ls Enter' types those eight characters and presses nothing. To type text and submit it, call send_keys twice: first the text, then 'Enter'. Requires ccmux-mcp --allow-mutate.",
			InputSchema: object(map[string]any{
				"name": stringSchema("tmux session name (from list_sessions[].name)", true),
				"keys": stringSchema("either literal text to type (e.g. 'hello') or exactly one tmux key name (e.g. 'Enter', 'C-c', 'Escape') — not both in one call", true),
			}, []string{"name", "keys"}),
			Handler:  wrap(s.handleSendKeys),
			Mutating: true,
		}
		t["kill_session"] = Tool{
			Description: "Terminate a tmux session. The agent process inside is SIGKILLed by tmux. Requires ccmux-mcp --allow-mutate.",
			InputSchema: object(map[string]any{
				"name": stringSchema("tmux session name (from list_sessions[].name)", true),
			}, []string{"name"}),
			Handler:  wrap(s.handleKillSession),
			Mutating: true,
		}
		t["mute_session"] = Tool{
			Description: "Silence or re-enable terminal bells and push notifications (Moshi/APNs/FCM) for a session while keeping dashboard state live. Requires ccmux-mcp --allow-mutate.",
			InputSchema: object(map[string]any{
				"name":  stringSchema("tmux session name (from list_sessions[].name)", true),
				"muted": boolSchema("true to mute notifications, false to unmute", true),
			}, []string{"name", "muted"}),
			Handler:  wrap(s.handleMuteSession),
			Mutating: true,
		}
		t["set_project_agent"] = Tool{
			Description: "Set the coding agent recorded in <project>/.ccmux/agent for future sessions in that project. Requires ccmux-mcp --allow-mutate.",
			InputSchema: object(map[string]any{
				"project": stringSchema("project name (from list_projects[].name)", true),
				"agent":   stringSchema("agent ID (claude | codex | antigravity | cursor | …)", true),
			}, []string{"project", "agent"}),
			Handler:  wrap(s.handleSetProjectAgent),
			Mutating: true,
		}
		t["create_worktree"] = Tool{
			Description: "Create (or reuse) a Git worktree at <project>/.worktrees/<branch> and start an isolated coding-agent tmux session inside it. Requires ccmux-mcp --allow-mutate.",
			InputSchema: object(map[string]any{
				"project": stringSchema("project name (from list_projects[].name)", true),
				"branch":  stringSchema("Git branch name to create or check out", true),
				"agent":   stringSchema("optional agent override (defaults to project's recorded agent)", false),
				"from":    stringSchema("optional base ref/commit when creating a new branch", false),
			}, []string{"project", "branch"}),
			Handler:  wrap(s.handleCreateWorktree),
			Mutating: true,
		}
		t["remove_worktree"] = Tool{
			Description: "Remove a linked Git worktree under <project>/.worktrees/ and kill its matching tmux session (unless keep_session is true). Never removes the primary checkout. Requires ccmux-mcp --allow-mutate.",
			InputSchema: object(map[string]any{
				"project":      stringSchema("project name (from list_projects[].name)", true),
				"branch":       stringSchema("branch name of the linked worktree to remove", true),
				"force":        boolSchema("force removal even with uncommitted changes", false),
				"keep_session": boolSchema("leave any matching tmux session running", false),
			}, []string{"project", "branch"}),
			Handler:  wrap(s.handleRemoveWorktree),
			Mutating: true,
		}
	}
	return t
}

// wrap converts a strongly-typed handler-like function into the
// generic ToolHandler shape. Kept thin so handlers.go can write
// idiomatic Go signatures without every one re-doing JSON plumbing.
func wrap(fn ToolHandler) ToolHandler { return fn }

// JSON Schema helpers — building blocks for tool argument schemas.
// These are deliberately small; MCP clients only need name/type/
// description/required for sensible UIs, not the full Draft 2020-12
// spec surface.

func emptySchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           map[string]any{},
		"additionalProperties": false,
	}
}

func object(properties map[string]any, required []string) map[string]any {
	s := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func stringSchema(description string, _ bool) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func numberSchema(description string, _ bool) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func boolSchema(description string, _ bool) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}
