package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/skzv/ccmux/internal/claudeusage"
	"github.com/skzv/ccmux/internal/daemon"
	"github.com/skzv/ccmux/internal/tui/styles"
)

func TestSessionsPreview_MouseWheelScrollsThroughApp(t *testing.T) {
	var lines []string
	for i := 1; i <= 50; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	a := buildPreviewApp(t, strings.Join(lines, "\n")+"\n", nil)
	a, _ = updateApp(t, a, keyMsg("p"))
	a = feedCapture(t, a, strings.Join(lines, "\n")+"\n", nil)

	// Wheel up press scrolls preview up by 3 lines; release is ignored.
	a, _ = updateApp(t, a, tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})
	if a.sessionsM.previewScroll != 3 {
		t.Fatalf("after wheel up press: previewScroll = %d, want 3", a.sessionsM.previewScroll)
	}
	a, _ = updateApp(t, a, tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionRelease})
	if a.sessionsM.previewScroll != 3 {
		t.Fatalf("wheel release should not double-scroll: previewScroll = %d, want 3", a.sessionsM.previewScroll)
	}

	// Wheel down press scrolls back to 0.
	a, _ = updateApp(t, a, tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	if a.sessionsM.previewScroll != 0 {
		t.Fatalf("after wheel down press: previewScroll = %d, want 0", a.sessionsM.previewScroll)
	}
}

func TestSessionsDetail_ShowsMutedBadgeWideAndNarrow(t *testing.T) {
	withLang(t, "en")
	m := newSessions(styles.Default(), DefaultKeymap())
	m.SetSessions([]daemon.SessionState{{Name: "c-quiet", Host: "local", Project: "quiet", State: "active", Muted: true}})

	wide := m.renderDetail(80, false)
	if !strings.Contains(wide, "⊘ muted") {
		t.Errorf("wide detail missing muted badge:\n%s", wide)
	}
	narrow := m.renderDetail(50, true)
	if !strings.Contains(narrow, "⊘ muted") {
		t.Errorf("narrow detail missing muted badge:\n%s", narrow)
	}
}

func TestDashboardUsageSpinner_StopsAfterLoad(t *testing.T) {
	d := newDashboard(styles.Default(), DefaultKeymap())
	// While loading (usage == nil && ccusage == nil), spinner ticks.
	tick := d.Init()()
	d, cmd := d.Update(tick)
	if cmd == nil {
		t.Fatal("dashboard usage spinner did not advance while loading")
	}
	if !strings.Contains(d.usagePanel(60), "(loading transcripts…)") {
		t.Errorf("loading usage panel missing text:\n%s", d.usagePanel(60))
	}

	// Once usage arrives, spinner stops re-arming.
	d.SetUsage(&claudeusage.Aggregate{})
	_, cmd = d.Update(spinner.TickMsg{})
	if cmd != nil {
		t.Fatal("dashboard usage spinner must stop re-arming once usage is loaded")
	}
}
