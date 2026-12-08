package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/skzv/ccmux/internal/agent"
	"github.com/skzv/ccmux/internal/config"
	"github.com/skzv/ccmux/internal/daemon"
	"github.com/skzv/ccmux/internal/project"
	"github.com/skzv/ccmux/internal/tui/styles"
)

func buildPaletteTestApp(t *testing.T) App {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	st := styles.Default()
	km := DefaultKeymap()
	cfg := config.Defaults()
	a := App{
		cfg:            cfg,
		styles:         st,
		keys:           km,
		version:        "v0.0.0-test",
		screen:         ScreenNotes, // open from a non-Sessions screen
		width:          140,
		height:         40,
		dashboard:      newDashboard(st, km),
		sessionsM:      newSessions(st, km),
		projectsM:      newProjects(st, km),
		conversationsM: newConversations(st, km),
		notes:          newNotes(st, km),
		agentsM:        newAgents(st, km),
		settings:       newSettings(st, km, cfg, "v0.0.0-test"),
		network:        newNetwork(st, km),
		palette:        newPalette(st),
		tour:           newTour(st),
	}
	a.hosts = []hostStatus{
		{Name: "local", Local: true, OK: true},
		{Name: "mini", Address: "100.64.0.9:7474", DialHost: "mini", OK: true},
	}
	a.sessions = []daemon.SessionState{
		{Name: "c-api", Host: "mini", HostKey: "mini", Project: "api", State: "needs_input", Agent: "codex"},
		{Name: "c-web", Host: "local", Project: "web", State: "active", Agent: "claude"},
	}
	a.sessionsM.SetSessions(a.sessions)
	a.sessionsM.SetHosts(a.hosts)
	a.projects = []project.Project{
		{Name: "ccmux", Path: "/tmp/ccmux", Agent: agent.IDClaude},
		{Name: "api", Host: "mini", HostKey: "mini", Path: "/home/dev/Projects/api", Agent: agent.IDCodex},
	}
	a.projectsM.SetProjects(a.projects)
	a.projectsM.SetHosts(a.hosts)
	return a
}

func TestPalette_OpenFuzzyFilterAndDispatch(t *testing.T) {
	a := buildPaletteTestApp(t)

	// Ctrl-P opens palette from ScreenNotes and captures text.
	a, _ = updateApp(t, a, tea.KeyMsg{Type: tea.KeyCtrlP})
	if !a.palette.IsOpen() || !a.modalCapturingText() {
		t.Fatal("Ctrl-P did not open palette or report modalCapturingText")
	}
	view := a.View()
	if !strings.Contains(view, "Quick jump") || !strings.Contains(view, "c-api") || !strings.Contains(view, "ccmux") {
		t.Fatalf("palette view missing expected entries:\n%s", view)
	}

	// Token + fuzzy filter "mini api" ranks the remote c-api session first.
	for _, r := range "mini api" {
		a, _ = updateApp(t, a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	vis := a.palette.filtered()
	if len(vis) == 0 || vis[0].kind != paletteSession || vis[0].session.Name != "c-api" {
		t.Fatalf("filtered('mini api') = %+v, want c-api session first", vis)
	}

	// Esc closes palette cleanly.
	a, cmd := updateApp(t, a, tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil {
		a, _ = updateApp(t, a, cmd())
	}
	if a.palette.IsOpen() {
		t.Fatal("Esc did not close palette")
	}

	// Reopen and pick "Switch theme" command — cycles theme live.
	origTheme := a.cfg.Theme
	a, _ = updateApp(t, a, tea.KeyMsg{Type: tea.KeyCtrlP})
	for _, r := range "swthm" {
		a, _ = updateApp(t, a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	vis = a.palette.filtered()
	if len(vis) == 0 || vis[0].action != paletteActSwitchTheme {
		t.Fatalf("fuzzy 'swthm' = %+v, want Switch theme", vis)
	}
	a, cmd = updateApp(t, a, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected palettePickMsg cmd on Enter")
	}
	a, _ = updateApp(t, a, cmd())
	if a.palette.IsOpen() {
		t.Fatal("palette should close after Enter")
	}
	if a.cfg.Theme == origTheme {
		t.Errorf("Switch theme command did not cycle theme (still %q)", a.cfg.Theme)
	}
}

func TestPalette_DoesNotHijackWhenModalCapturingText(t *testing.T) {
	a := buildPaletteTestApp(t)
	a.helpOpen = true
	a, _ = updateApp(t, a, tea.KeyMsg{Type: tea.KeyCtrlP})
	if a.palette.IsOpen() {
		t.Fatal("Ctrl-P must not open over an active help overlay")
	}

	a.helpOpen = false
	a.screen = ScreenProjects
	f := newNewProjectForm(a.styles, a.hosts, "", agent.Commands{})
	a.projectsM.form = &f
	a, _ = updateApp(t, a, tea.KeyMsg{Type: tea.KeyCtrlP})
	if a.palette.IsOpen() {
		t.Fatal("Ctrl-P must not open while a text-capturing form is focused")
	}
}

func TestPalette_RendersOnNarrowTerminal(t *testing.T) {
	a := buildPaletteTestApp(t)
	a.width, a.height = 48, 22
	a, _ = updateApp(t, a, tea.KeyMsg{Type: tea.KeyCtrlP})
	out := a.View()
	if !strings.Contains(out, "Quick jump") {
		t.Fatalf("narrow palette view failed to render:\n%s", out)
	}
}
