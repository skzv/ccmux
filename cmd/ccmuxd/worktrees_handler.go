package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/skzv/ccmux/internal/agent"
	"github.com/skzv/ccmux/internal/daemon"
	"github.com/skzv/ccmux/internal/project"
	"github.com/skzv/ccmux/internal/tmux"
	"github.com/skzv/ccmux/internal/worktree"
)

// handleWorktrees routes /v1/worktrees:
//
//	GET ?project=<name> — list Git worktrees for a managed project,
//	                      enriched with running tmux session names & states.
//	POST                — create (or reuse) a Git worktree at
//	                      <project>/.worktrees/<branch> and start its
//	                      agent tmux session.
func (s *server) handleWorktrees(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet, "":
		s.listWorktrees(w, r)
	case http.MethodPost:
		s.createWorktree(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *server) resolveManagedProjectDir(w http.ResponseWriter, raw string) (string, string, bool) {
	name := strings.TrimSpace(raw)
	if name == "" {
		http.Error(w, "project required", http.StatusBadRequest)
		return "", "", false
	}
	if err := project.ValidateName(name); err != nil {
		http.Error(w, "project must be a single non-hidden path segment: "+err.Error(), http.StatusBadRequest)
		return "", "", false
	}
	dir := filepath.Join(project.ResolveRoot(s.cfg.Projects.Root), name)
	if !requireDir(w, dir, "project") {
		return "", "", false
	}
	return name, dir, true
}

func (s *server) listWorktrees(w http.ResponseWriter, r *http.Request) {
	projName, dir, ok := s.resolveManagedProjectDir(w, r.URL.Query().Get("project"))
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	wts, err := worktree.List(ctx, dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Best-effort enrichment with live tmux sessions + daemon states.
	var live []tmux.Session
	if s.list != nil {
		live, _ = s.list(ctx)
	}
	states := map[string]string{}
	s.mu.Lock()
	for name, t := range s.seen {
		if t != nil {
			states[name] = string(t.state)
		}
	}
	s.mu.Unlock()

	out := make([]daemon.WorktreeInfo, 0, len(wts))
	for _, wt := range wts {
		info := daemon.WorktreeInfo{
			Path:   wt.Path,
			Branch: wt.Branch,
			Head:   wt.Head,
			Main:   wt.Main,
		}
		wantName := ""
		if !wt.Main && wt.Branch != "" {
			wantName = worktree.SessionName(projName, wt.Branch)
		}
		for _, ts := range live {
			if (wantName != "" && ts.Name == wantName) || tmux.SamePath(ts.Path, wt.Path) {
				info.Session = ts.Name
				info.SessionState = states[ts.Name]
				if info.SessionState == "" {
					info.SessionState = string(agent.StateUnknown)
				}
				break
			}
		}
		out = append(out, info)
	}
	writeJSON(w, out)
}

func (s *server) createWorktree(w http.ResponseWriter, r *http.Request) {
	var req daemon.CreateWorktreeRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		http.Error(w, "decode: "+err.Error(), http.StatusBadRequest)
		return
	}
	projName, dir, ok := s.resolveManagedProjectDir(w, req.Project)
	if !ok {
		return
	}
	branch := strings.TrimSpace(req.Branch)
	if err := worktree.ValidateBranch(branch); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	chosenAgent, err := requestAgent(req.Agent)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if chosenAgent == "" {
		chosenAgent = project.ReadAgent(dir)
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	wt, err := worktree.Create(ctx, dir, branch, strings.TrimSpace(req.From))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	_ = project.SetAgent(wt.Path, chosenAgent)

	session := worktree.SessionName(projName, wt.Branch)
	hasFn := s.has
	if hasFn == nil {
		hasFn = tmux.Has
	}
	has, err := hasFn(ctx, session)
	if err != nil {
		http.Error(w, "tmux has-session: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if !has {
		launch := agent.LaunchCmd(chosenAgent, false, s.freshCommands())
		newFn := s.newWithAgent
		if newFn == nil {
			newFn = tmux.NewWithAgent
		}
		if err := newFn(ctx, session, wt.Path, launch, string(chosenAgent)); err != nil {
			http.Error(w, "tmux new-session: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if s.startGrace > 0 && !s.confirmStarted(ctx, w, session, agent.ByID(chosenAgent).Binary()) {
			return
		}
		s.applyChrome(ctx, session, projName+" ("+wt.Branch+")")
	}

	host, _ := os.Hostname()
	writeJSON(w, daemon.CreateWorktreeResponse{
		Worktree: daemon.WorktreeInfo{
			Path:    wt.Path,
			Branch:  wt.Branch,
			Head:    wt.Head,
			Main:    wt.Main,
			Session: session,
		},
		Session: session,
		Agent:   string(chosenAgent),
		Host:    host,
	})
}

// handleWorktreesRemove handles POST /v1/worktrees/remove: removes a
// linked worktree under <project>/.worktrees/<slug> and kills its
// matching tmux session unless KeepSession is set.
func (s *server) handleWorktreesRemove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req daemon.RemoveWorktreeRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		http.Error(w, "decode: "+err.Error(), http.StatusBadRequest)
		return
	}
	projName, dir, ok := s.resolveManagedProjectDir(w, req.Project)
	if !ok {
		return
	}
	branch := strings.TrimSpace(req.Branch)
	if err := worktree.ValidateBranch(branch); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	removed, err := worktree.Remove(ctx, dir, branch, req.Force)
	if err != nil {
		if strings.Contains(err.Error(), "no worktree found") {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	killedSession := ""
	if !req.KeepSession {
		session := worktree.SessionName(projName, removed.Branch)
		hasFn := s.has
		if hasFn == nil {
			hasFn = tmux.Has
		}
		if has, _ := hasFn(ctx, session); has {
			killFn := s.kill
			if killFn == nil {
				killFn = tmux.Kill
			}
			if err := killFn(ctx, session); err == nil {
				killedSession = session
				last := s.forgetKilled(session)
				if s.events != nil {
					s.events.Publish(daemon.SessionEvent{At: time.Now(), Kind: "killed", Session: last})
				}
			}
		}
	}

	host, _ := os.Hostname()
	writeJSON(w, daemon.RemoveWorktreeResponse{
		Worktree: daemon.WorktreeInfo{
			Path:   removed.Path,
			Branch: removed.Branch,
			Head:   removed.Head,
			Main:   removed.Main,
		},
		KilledSession: killedSession,
		Host:          host,
	})
}
