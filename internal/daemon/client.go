package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/skzv/ccmux/internal/claudemodels"
)

// Tunables for the cached transports built by LocalClient / RemoteClient.
// The motivating bug: a fresh *http.Client (and *http.Transport) was being
// constructed per refresh tick (every 2s on the TUI's dashboard refresh).
// Each Transport defaults to IdleConnTimeout=0 ("no timeout"), so its
// keep-alive Unix-socket conns sat in the idle pool forever, holding fds
// on BOTH the client process AND the ccmuxd server process. Over hours
// this exhausted kern.maxfiles and the daemon's accept loop spammed
// "too many open files in system" to ccmuxd.stderr.log.
//
// The fix is two-layered: (1) memoize so callers reuse one Client per
// target, and (2) cap idle conns + idle-conn lifetime as defense in
// depth in case a future caller bypasses the cache.
const (
	idleConnTimeout     = 30 * time.Second
	maxIdleConns        = 4
	maxIdleConnsPerHost = 2
	// backstopTimeout is a defensive ceiling applied ONLY to requests
	// whose context carries no deadline of its own. The per-call
	// context is the real budget — every caller passes a WithTimeout
	// context sized to the operation (a few seconds for a poll, up to
	// 90s for a remote project create). We deliberately do NOT set
	// http.Client.Timeout, because that is a whole-request ceiling the
	// caller's longer context cannot extend: it silently truncated
	// slow remote creates at 5s, surfacing a client-side error while
	// the daemon ran to completion and left an orphan session. The
	// backstop only catches a future caller that forgets a deadline,
	// so it's generous.
	backstopTimeout = 120 * time.Second
	// maxResponseBytes caps how much JSON the client will read from a
	// daemon response. The daemon already caps INBOUND bodies at 64KiB
	// so a peer can't OOM it; this is the symmetric protection on the
	// client side, since RemoteClient decodes responses from a separate
	// trust boundary (a ccmuxd on another tailnet host that could be
	// compromised, buggy, or version-mismatched). Generous vs. the
	// daemon's inbound cap because legitimate list responses (many
	// sessions / conversations) are bigger than any single request.
	maxResponseBytes = 16 << 20 // 16 MiB
)

// Client speaks the ccmuxd JSON protocol. One Client = one ccmuxd, whether
// local (via Unix socket) or remote (via HTTP on the tailnet).
type Client struct {
	hc     *http.Client
	base   string // base URL ("http://unix" for sockets, "http://host:port" for HTTP)
	scheme string
	addr   string // for diagnostics
}

// localClientCache memoizes the singleton LocalClient. One ccmuxd socket
// per user means one Client per process is the right cardinality. sync.Once
// gives us race-free lazy init without locking on the hot path.
var (
	localClientOnce sync.Once
	localClientVal  *Client
	localClientErr  error
)

// remoteClientCache memoizes RemoteClient(addr) by addr. sync.Map is
// the right shape for a read-heavy "look up by addr, occasionally insert"
// pattern — every refresh tick reads, only first-touch writes.
var remoteClientCache sync.Map // map[string]*Client

// LocalClient returns a process-wide Client targeting the local ccmuxd's
// Unix socket at ~/.local/state/ccmux/ccmuxd.sock. The Client (and its
// underlying *http.Transport) is constructed exactly once per process and
// reused on every subsequent call — see the package-level fd-leak comment
// above for why per-call construction is the wrong default here.
//
// The socket path is resolved INSIDE DialContext on every dial, not
// captured once at construction. In production this is a no-op (HOME
// doesn't change after process start), but it makes the singleton
// robust to `t.Setenv("HOME", ...)` between e2e tests — each test
// spawns its own daemon in a per-test temp HOME, and the cached client
// must follow. The Transport's keep-alive logic evicts the previous
// test's now-dead idle conn on first reuse and dials fresh against the
// new HOME's socket.
func LocalClient() (*Client, error) {
	localClientOnce.Do(func() {
		// Resolve once eagerly too, so a misconfigured environment
		// (no HOME) surfaces as an error from LocalClient() the same
		// way the pre-fix code did, instead of deferring to first dial.
		path, err := localSocketPath()
		if err != nil {
			localClientErr = err
			return
		}
		hc := &http.Client{
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					// Re-resolve per dial. localSocketPath is a cheap
					// os.UserHomeDir + filepath.Join; the alternative
					// (capturing `path` from the outer scope) pins the
					// singleton to whichever HOME was set at first call,
					// which breaks the e2e harness's per-test sandbox.
					p, err := localSocketPath()
					if err != nil {
						return nil, err
					}
					var d net.Dialer
					return d.DialContext(ctx, "unix", p)
				},
				IdleConnTimeout:     idleConnTimeout,
				MaxIdleConns:        maxIdleConns,
				MaxIdleConnsPerHost: maxIdleConnsPerHost,
			},
			// No whole-request Timeout — per-call context is the budget
			// (see backstopTimeout). A global Timeout here truncated
			// long-running creates at 5s and orphaned remote sessions.
		}
		localClientVal = &Client{hc: hc, base: "http://unix", scheme: "unix", addr: path}
	})
	return localClientVal, localClientErr
}

// RemoteClient returns a process-wide Client for the given tailnet
// `addr` ("host:port", e.g. "mini.tail-xxxxx.ts.net:7474"). Successive
// calls with the same addr return the same *Client; different addrs
// each get their own.
func RemoteClient(addr string) *Client {
	if v, ok := remoteClientCache.Load(addr); ok {
		return v.(*Client)
	}
	cli := &Client{
		hc: &http.Client{
			Transport: &http.Transport{
				IdleConnTimeout:     idleConnTimeout,
				MaxIdleConns:        maxIdleConns,
				MaxIdleConnsPerHost: maxIdleConnsPerHost,
			},
			// No whole-request Timeout — per-call context is the budget
			// (see backstopTimeout). A global Timeout here truncated
			// long-running creates at 5s and orphaned remote sessions.
		},
		base:   "http://" + addr,
		scheme: "http",
		addr:   addr,
	}
	// LoadOrStore handles the rare race where two goroutines miss the
	// initial Load and both construct: only one wins, the other is GC'd
	// without ever holding a connection.
	actual, _ := remoteClientCache.LoadOrStore(addr, cli)
	return actual.(*Client)
}

// localSocketPath returns the canonical Unix-socket path for ccmuxd.
func localSocketPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "ccmux", "ccmuxd.sock"), nil
}

// SocketPath is the public version of localSocketPath, used by the daemon
// to know where to bind.
func SocketPath() (string, error) { return localSocketPath() }

// Sessions returns every session known to this ccmuxd.
func (c *Client) Sessions(ctx context.Context) ([]SessionState, error) {
	var out []SessionState
	if err := c.getJSON(ctx, "/v1/sessions", &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Health pings the daemon. Used to decide if a remote host is reachable
// for the dashboard's grey-out behavior.
func (c *Client) Health(ctx context.Context) (HealthInfo, error) {
	var out HealthInfo
	if err := c.getJSON(ctx, "/v1/health", &out); err != nil {
		return out, err
	}
	return out, nil
}

// Models returns the daemon's Claude model catalog — discovered via
// the Anthropic Models API when an API key is set on the daemon's
// environment, merged with a curated in-binary fallback list. Used
// by the TUI's model picker and by `ccmux agents models`. Pass
// refresh=true to force a synchronous re-fetch on the daemon side.
func (c *Client) Models(ctx context.Context, refresh bool) (claudemodels.Catalog, error) {
	path := "/v1/models"
	if refresh {
		path += "?refresh=true"
	}
	var out claudemodels.Catalog
	if err := c.getJSON(ctx, path, &out); err != nil {
		return out, err
	}
	return out, nil
}

// Projects returns the list of projects discovered by this daemon
// under its configured projects root. Each entry is tagged with the
// daemon's hostname so callers merging across hosts can attribute
// rows back to origin.
func (c *Client) Projects(ctx context.Context) ([]ProjectInfo, error) {
	var out []ProjectInfo
	if err := c.getJSON(ctx, "/v1/projects", &out); err != nil {
		return nil, err
	}
	return out, nil
}

// NewSession asks the daemon to spawn a fresh session.
func (c *Client) NewSession(ctx context.Context, req NewSessionRequest) (SessionState, error) {
	var out SessionState
	if err := c.post(ctx, "/v1/sessions", req, &out); err != nil {
		return out, err
	}
	return out, nil
}

// NewBareSession asks the daemon for a shell-only tmux session, no
// scaffold, no agent, no project association. Used by the Sessions
// tab's "new session" form for ad-hoc shells on the local host or
// any tailnet peer.
func (c *Client) NewBareSession(ctx context.Context, req NewBareSessionRequest) (NewBareSessionResponse, error) {
	var out NewBareSessionResponse
	if err := c.post(ctx, "/v1/sessions/bare", req, &out); err != nil {
		return out, err
	}
	return out, nil
}

// NewProject asks the daemon to scaffold a brand-new project on its
// host (under that daemon's configured Projects.Root) and start a
// Claude session inside it. Used by the Projects screen's "create on
// <host>" flow.
func (c *Client) NewProject(ctx context.Context, req NewProjectRequest) (NewProjectResponse, error) {
	var out NewProjectResponse
	if err := c.post(ctx, "/v1/projects", req, &out); err != nil {
		return out, err
	}
	return out, nil
}

// CreatePairToken asks the daemon to generate a one-time pairing token.
// Only succeeds over the Unix socket (unix-socket-only endpoint).
func (c *Client) CreatePairToken(ctx context.Context) (PairTokenResponse, error) {
	var out PairTokenResponse
	if err := c.post(ctx, "/v1/pair-token", nil, &out); err != nil {
		return out, err
	}
	return out, nil
}

// Notes lists the markdown files in the named project's vault on this
// client's daemon (local socket or remote tailnet peer). The call site
// is identical for local and remote — the Client encapsulates the target.
func (c *Client) Notes(ctx context.Context, project string) ([]NoteEntry, error) {
	q := url.Values{"project": {project}}
	var out []NoteEntry
	if err := c.getJSON(ctx, "/v1/notes?"+q.Encode(), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// NoteContent reads the body of one markdown file (project-relative,
// slash-separated path) from this client's daemon.
func (c *Client) NoteContent(ctx context.Context, project, rel string) (NoteContent, error) {
	q := url.Values{"project": {project}, "file": {rel}}
	var out NoteContent
	if err := c.getJSON(ctx, "/v1/notes?"+q.Encode(), &out); err != nil {
		return out, err
	}
	return out, nil
}

// SearchNotes runs a search across the named project's vault on this
// client's daemon. Older daemons that predate /v1/notes/search return a
// 404, surfaced here as an error so callers can report "search
// unavailable on this device" rather than silently showing no hits.
func (c *Client) SearchNotes(ctx context.Context, project, query string) ([]SearchHit, error) {
	q := url.Values{"project": {project}, "q": {query}}
	var out []SearchHit
	if err := c.getJSON(ctx, "/v1/notes/search?"+q.Encode(), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Preview returns the last `lines` lines of the named session's active
// pane. Empty lines arg defaults daemon-side. Used by mobile clients to
// render a session card without a full attach, and by ccmux-mcp for the
// `read_pane` tool.
func (c *Client) Preview(ctx context.Context, name string, lines int) (PreviewResponse, error) {
	return c.preview(ctx, name, lines, false)
}

// PreviewANSI is Preview with `?ansi=1`, requesting tmux ANSI SGR color
// escape sequences for the TUI's scrollable remote preview pane. Older
// daemons that ignore the query parameter still return plain text.
func (c *Client) PreviewANSI(ctx context.Context, name string, lines int) (PreviewResponse, error) {
	return c.preview(ctx, name, lines, true)
}

func (c *Client) preview(ctx context.Context, name string, lines int, wantANSI bool) (PreviewResponse, error) {
	q := url.Values{}
	if lines > 0 {
		q.Set("lines", strconv.Itoa(lines))
	}
	if wantANSI {
		q.Set("ansi", "1")
	}
	path := "/v1/sessions/" + url.PathEscape(name) + "/preview"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out PreviewResponse
	if err := c.getJSON(ctx, path, &out); err != nil {
		return out, err
	}
	return out, nil
}

// Conversations returns past agent transcripts (Claude / Codex /
// Antigravity / Cursor / Pi / Grok) sorted by most-recent. Powers the
// Conversations screen and the `list_conversations` MCP tool.
func (c *Client) Conversations(ctx context.Context) ([]Conversation, error) {
	var out []Conversation
	if err := c.getJSON(ctx, "/v1/conversations", &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ConversationMessages reads the most recent turns from one past agent
// conversation identified by ID (or unique prefix). Powers the
// `read_conversation` MCP tool and remote transcript inspection.
func (c *Client) ConversationMessages(ctx context.Context, id, agentID string, limit int) (ConversationMessagesResponse, error) {
	q := url.Values{}
	if agentID != "" {
		q.Set("agent", agentID)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := "/v1/conversations/" + url.PathEscape(id)
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out ConversationMessagesResponse
	if err := c.getJSON(ctx, path, &out); err != nil {
		return out, err
	}
	return out, nil
}

// Usage returns per-agent token + cost activity over a rolling window.
// Powers the dashboard's usage panel and the `get_usage` MCP tool.
func (c *Client) Usage(ctx context.Context) (AgentUsage, error) {
	var out AgentUsage
	if err := c.getJSON(ctx, "/v1/usage", &out); err != nil {
		return out, err
	}
	return out, nil
}

// Peers returns every tailnet peer plus whether each runs ccmuxd.
// Powers the Network screen and the `list_machines` MCP tool.
func (c *Client) Peers(ctx context.Context) ([]PeerInfo, error) {
	var out []PeerInfo
	if err := c.getJSON(ctx, "/v1/peers", &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SendKeys types the literal string `keys` into the named session's
// active pane. tmux interprets common tokens (Enter, C-c, …) — see
// internal/tmux/tmux.go for the exact escapes. Used by the MCP server's
// mutating `send_keys` tool when --allow-mutate is on.
func (c *Client) SendKeys(ctx context.Context, name, keys string) error {
	path := "/v1/sessions/" + url.PathEscape(name) + "/send-keys"
	return c.post(ctx, path, SendKeysRequest{Keys: keys}, nil)
}

// Kill terminates the named tmux session. Used by the MCP server's
// mutating `kill_session` tool when --allow-mutate is on.
func (c *Client) Kill(ctx context.Context, name string) error {
	path := "/v1/sessions/" + url.PathEscape(name) + "/kill"
	return c.post(ctx, path, nil, nil)
}

// Rename renames the named tmux session on this daemon's machine. Used
// by the TUI's Sessions-screen `R` on a row that lives on a remote
// host — a local tmux rename there would target the wrong server.
func (c *Client) Rename(ctx context.Context, name, newName string) error {
	path := "/v1/sessions/" + url.PathEscape(name) + "/rename"
	return c.post(ctx, path, RenameRequest{Name: newName}, nil)
}

// SetMuted toggles notification muting (terminal bell + push alerts)
// for the named session on this daemon's machine.
func (c *Client) SetMuted(ctx context.Context, name string, muted bool) error {
	path := "/v1/sessions/" + url.PathEscape(name) + "/mute"
	return c.post(ctx, path, MuteRequest{Muted: muted}, nil)
}

// SetProjectAgent updates <project>/.ccmux/agent on this daemon's host.
func (c *Client) SetProjectAgent(ctx context.Context, req SetProjectAgentRequest) (SetProjectAgentResponse, error) {
	var out SetProjectAgentResponse
	if err := c.post(ctx, "/v1/projects/agent", req, &out); err != nil {
		return out, err
	}
	return out, nil
}

// ListWorktrees returns every Git worktree for the named project on this
// daemon's host, enriched with any matching running tmux session.
func (c *Client) ListWorktrees(ctx context.Context, project string) ([]WorktreeInfo, error) {
	q := url.Values{"project": {project}}
	var out []WorktreeInfo
	if err := c.getJSON(ctx, "/v1/worktrees?"+q.Encode(), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateWorktree creates (or reuses) a Git worktree at
// <project>/.worktrees/<branch> on this daemon's host and ensures its
// agent tmux session is running.
func (c *Client) CreateWorktree(ctx context.Context, req CreateWorktreeRequest) (CreateWorktreeResponse, error) {
	var out CreateWorktreeResponse
	if err := c.post(ctx, "/v1/worktrees", req, &out); err != nil {
		return out, err
	}
	return out, nil
}

// RemoveWorktree removes a linked Git worktree on this daemon's host
// and (unless KeepSession is true) kills its matching tmux session.
func (c *Client) RemoveWorktree(ctx context.Context, req RemoveWorktreeRequest) (RemoveWorktreeResponse, error) {
	var out RemoveWorktreeResponse
	if err := c.post(ctx, "/v1/worktrees/remove", req, &out); err != nil {
		return out, err
	}
	return out, nil
}

// Addr returns a human description of this client's target.
func (c *Client) Addr() string { return c.scheme + "://" + c.addr }

// ensureDeadline returns a context guaranteed to carry a deadline. If
// the caller already set one (the normal case — every client call
// wraps WithTimeout), it's used as-is. Only a deadline-less context
// gets the defensive backstop, so we never truncate a real per-call
// budget but also never hang forever on a forgotten deadline.
func ensureDeadline(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, backstopTimeout)
}

// decodeCapped decodes a JSON response body behind an io.LimitReader so
// an oversized or never-terminating response from a remote daemon can't
// drive the client to OOM. The whole-request context still bounds wall
// time; this bounds bytes. Drains up to 4 KiB of trailing bytes (e.g.
// json.Encoder's trailing newline / chunked EOF) so http.Transport can
// reuse keep-alive connections.
func decodeCapped(body io.Reader, out any) error {
	err := json.NewDecoder(io.LimitReader(body, maxResponseBytes)).Decode(out)
	if err == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(body, 4096))
	}
	return err
}

// maxErrorBodyBytes caps how much of an HTTP error response body is
// folded into the returned error. The daemon's handlers write short
// plain-text http.Error bodies ("session not found", "project
// required", …) — 1 KiB comfortably covers every legitimate message
// while keeping an error from a hostile or buggy peer bounded.
const maxErrorBodyBytes = 1024

// statusError builds the error for a >= 400 daemon response, appending
// up to maxErrorBodyBytes of the body. The handlers put the actual
// reason there; discarding it left TUI/CLI/MCP users staring at a bare
// "status N" with the explanation dropped on the floor.
func (c *Client) statusError(method, path string, resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
	return &StatusError{
		Addr: c.addr, Method: method, Path: path,
		Code: resp.StatusCode, Message: strings.TrimSpace(string(body)),
	}
}

// StatusError is the error a Client call returns when ccmuxd answers
// 400 or above: the status, and the handler's plain-text reason ("session
// not found", …). Callers that must tell a missing session (404) or a
// name clash (409) from other failures — `ccmux kill/rename --host` —
// read Code (see StatusCode) instead of matching the message.
type StatusError struct {
	Addr, Method, Path string
	Code               int
	Message            string // the response body, trimmed; "" when empty
}

func (e *StatusError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("ccmuxd %s %s %s: status %d: %s", e.Addr, e.Method, e.Path, e.Code, e.Message)
	}
	return fmt.Sprintf("ccmuxd %s %s %s: status %d", e.Addr, e.Method, e.Path, e.Code)
}

// StatusCode is the HTTP status of the StatusError in err's chain, or 0
// when the daemon never answered (unreachable, timed out) or err is nil.
func StatusCode(err error) int {
	var se *StatusError
	if errors.As(err, &se) {
		return se.Code
	}
	return 0
}

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	ctx, cancel := ensureDeadline(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("ccmuxd %s GET %s: %w", c.addr, path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return c.statusError(http.MethodGet, path, resp)
	}
	return decodeCapped(resp.Body, out)
}

func (c *Client) post(ctx context.Context, path string, body, out any) error {
	ctx, cancel := ensureDeadline(ctx)
	defer cancel()
	// Important: pass an untyped nil io.Reader when there's no body —
	// a typed-nil *bytes.Reader satisfies the interface and trips
	// net/http's "non-nil body" path, which then nil-dereferences in
	// Read. (Bare-POST endpoints like /kill hit this.)
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, rdr)
	if err != nil {
		return err
	}
	if rdr != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("ccmuxd %s POST %s: %w", c.addr, path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return c.statusError(http.MethodPost, path, resp)
	}
	if out != nil {
		return decodeCapped(resp.Body, out)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return nil
}
