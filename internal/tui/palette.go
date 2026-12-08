package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/skzv/ccmux/internal/agent"
	"github.com/skzv/ccmux/internal/ccusage"
	"github.com/skzv/ccmux/internal/config"
	"github.com/skzv/ccmux/internal/daemon"
	"github.com/skzv/ccmux/internal/project"
	"github.com/skzv/ccmux/internal/tui/components"
	"github.com/skzv/ccmux/internal/tui/styles"
	"github.com/skzv/ccmux/internal/worktree"
)

type paletteItemKind int

const (
	paletteSession paletteItemKind = iota
	paletteProject
	paletteCommand
)

type paletteActionID string

const (
	paletteActNewSession    paletteActionID = "new_session"
	paletteActNewProject    paletteActionID = "new_project"
	paletteActSwitchTheme   paletteActionID = "switch_theme"
	paletteActTogglePreview paletteActionID = "toggle_preview"
	paletteActUsage         paletteActionID = "usage"
	paletteActPair          paletteActionID = "pair"
	paletteActRefresh       paletteActionID = "refresh"
	paletteActHelp          paletteActionID = "help"
)

type paletteItem struct {
	kind    paletteItemKind
	label   string
	sub     string
	search  string // lowercase searchable text
	session daemon.SessionState
	project project.Project
	action  paletteActionID
}

type palettePickMsg struct {
	item paletteItem
}

type paletteCloseMsg struct{}

// paletteModel is the global Ctrl-P quick-jump / command palette overlay.
// Fuzzy-filters live sessions, projects across all hosts, and common actions.
type paletteModel struct {
	open   bool
	st     styles.Styles
	hosts  []hostStatus
	input  textinput.Model
	items  []paletteItem
	cursor int
}

func newPalette(st styles.Styles) paletteModel {
	ti := textinput.New()
	ti.Placeholder = tr("jump to session, project, or action…")
	ti.Prompt = "> "
	ti.CharLimit = 96
	ti.Width = 56
	return paletteModel{st: st, input: ti}
}

func (m paletteModel) IsOpen() bool { return m.open }

func (m *paletteModel) Close() {
	m.open = false
	m.input.Blur()
	m.input.SetValue("")
	m.cursor = 0
}

func (m *paletteModel) Open(st styles.Styles, sessions []daemon.SessionState, projects []project.Project, hosts []hostStatus) tea.Cmd {
	if m.input.Prompt == "" {
		*m = newPalette(st)
	}
	m.st = st
	m.open = true
	m.hosts = append([]hostStatus(nil), hosts...)
	m.input.Placeholder = tr("jump to session, project, or action…")
	m.input.SetValue("")
	m.input.Focus()
	m.cursor = 0
	m.items = buildPaletteItems(sessions, projects, hosts)
	return textinput.Blink
}

func buildPaletteItems(sessions []daemon.SessionState, projects []project.Project, hosts []hostStatus) []paletteItem {
	sorted := append([]daemon.SessionState(nil), sessions...)
	sortByAttention(sorted)

	items := make([]paletteItem, 0, len(sorted)+len(projects)+8)
	for _, s := range sorted {
		host := sessionHostLabel(s)
		hLabel := hostLabel(host, hosts)
		subParts := []string{}
		if s.Project != "" && s.Project != s.Name {
			subParts = append(subParts, s.Project)
		}
		if branch, ok := worktree.BranchFromPath(s.Path); ok {
			subParts = append(subParts, "⎇ "+branch)
		}
		if s.Agent != "" {
			subParts = append(subParts, s.Agent)
		}
		if !isLocalSessionHost(host) {
			subParts = append(subParts, "@"+hLabel)
		}
		sub := strings.Join(subParts, " · ")
		search := strings.ToLower(strings.Join([]string{s.Name, s.Project, hLabel, s.Agent, s.State, s.Path}, " "))
		items = append(items, paletteItem{
			kind:    paletteSession,
			label:   s.Name,
			sub:     sub,
			search:  search,
			session: s,
		})
	}
	for _, p := range projects {
		host := projectHost(p)
		hLabel := hostLabel(host, hosts)
		subParts := []string{agent.ByID(p.Agent).DisplayName()}
		if host != "local" {
			subParts = append(subParts, "@"+hLabel)
		}
		sub := strings.Join(subParts, " · ")
		search := strings.ToLower(strings.Join([]string{p.Name, string(p.Agent), agent.ByID(p.Agent).DisplayName(), hLabel, p.Path}, " "))
		items = append(items, paletteItem{
			kind:    paletteProject,
			label:   p.Name,
			sub:     sub,
			search:  search,
			project: p,
		})
	}

	cmds := []struct {
		id    paletteActionID
		label string
		alias string
	}{
		{paletteActNewSession, tr("New session"), "new session spawn bare shell"},
		{paletteActNewProject, tr("New project"), "new project scaffold create"},
		{paletteActSwitchTheme, tr("Switch theme"), "switch theme color light dark catppuccin tokyo dracula nord gruvbox"},
		{paletteActTogglePreview, tr("Toggle preview"), "toggle preview live pane ansi"},
		{paletteActUsage, tr("Usage breakdown"), "usage tokens cost quota"},
		{paletteActPair, tr("Pair mobile"), "pair mobile qr phone ios"},
		{paletteActRefresh, tr("Refresh all"), "refresh reload sync"},
		{paletteActHelp, tr("Help"), "help keys bindings shortcuts"},
	}
	for _, c := range cmds {
		items = append(items, paletteItem{
			kind:   paletteCommand,
			label:  c.label,
			search: strings.ToLower(c.label + " " + c.alias),
			action: c.id,
		})
	}
	return items
}

func (m paletteModel) filtered() []paletteItem {
	q := strings.TrimSpace(strings.ToLower(m.input.Value()))
	if q == "" {
		return m.items
	}
	tokens := strings.Fields(q)
	type scored struct {
		item  paletteItem
		score int
		idx   int
	}
	var hits []scored
	for i, it := range m.items {
		if sc, ok := paletteScore(it, tokens); ok {
			hits = append(hits, scored{item: it, score: sc, idx: i})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].idx < hits[j].idx
	})
	out := make([]paletteItem, len(hits))
	for i, h := range hits {
		out[i] = h.item
	}
	return out
}

// paletteScore scores item against whitespace-separated lowercase query tokens.
// Every token must match either as a substring (higher score, with prefix/word
// boundary bonuses) or as an ordered character subsequence (fuzzy match).
func paletteScore(it paletteItem, tokens []string) (int, bool) {
	labelLow := strings.ToLower(it.label)
	total := 0
	for _, tok := range tokens {
		if idx := strings.Index(labelLow, tok); idx >= 0 {
			score := 120 - min(idx, 60)
			if idx == 0 {
				score += 40
			} else if labelLow[idx-1] == '-' || labelLow[idx-1] == '_' || labelLow[idx-1] == '/' || labelLow[idx-1] == ' ' {
				score += 35
			}
			total += score
			continue
		}
		if idx := strings.Index(it.search, tok); idx >= 0 {
			total += 70 - min(idx, 40)
			continue
		}
		if subScore, ok := fuzzySubseqScore(it.search, tok); ok {
			total += subScore
			continue
		}
		return 0, false
	}
	// Prefer live sessions over project entries when both match equally
	// (e.g. "api" matching both running session `c-api` and project `api`).
	if it.kind == paletteSession {
		total += 25
		if it.session.State == string(agent.StateNeedsInput) {
			total += 10
		}
	}
	return total, true
}

func fuzzySubseqScore(haystack, needle string) (int, bool) {
	if needle == "" {
		return 0, true
	}
	h := []rune(haystack)
	n := []rune(needle)
	ni := 0
	score := 0
	prevMatch := -2
	for hi, r := range h {
		if r == n[ni] {
			score += 8
			if hi == prevMatch+1 {
				score += 6 // consecutive match bonus
			}
			if hi == 0 || h[hi-1] == ' ' || h[hi-1] == '-' || h[hi-1] == '_' || h[hi-1] == '/' {
				score += 4 // word-boundary bonus
			}
			prevMatch = hi
			ni++
			if ni == len(n) {
				return score, true
			}
		}
	}
	return 0, false
}

func (m *paletteModel) clampCursor(n int) {
	if m.cursor >= n {
		m.cursor = max0(n - 1)
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

func (m paletteModel) Update(msg tea.Msg) (paletteModel, tea.Cmd) {
	km, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	switch km.String() {
	case "esc", "ctrl+p":
		m.Close()
		return m, func() tea.Msg { return paletteCloseMsg{} }
	case "up", "ctrl+k":
		if m.cursor > 0 {
			m.cursor--
		}
		return m, nil
	case "down", "ctrl+j":
		vis := m.filtered()
		if m.cursor < len(vis)-1 {
			m.cursor++
		}
		return m, nil
	case "enter":
		vis := m.filtered()
		if m.cursor >= 0 && m.cursor < len(vis) {
			picked := vis[m.cursor]
			m.Close()
			return m, func() tea.Msg { return palettePickMsg{item: picked} }
		}
		return m, nil
	}
	before := m.input.Value()
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if m.input.Value() != before {
		m.cursor = 0
	}
	m.clampCursor(len(m.filtered()))
	return m, cmd
}

func (m paletteModel) View(width, height int) string {
	st := m.st
	modalW := minInt(84, width-4)
	if modalW < 30 {
		modalW = max(24, width-2)
	}
	rowW := max(20, modalW-4)
	m.input.Width = max(16, rowW-4)

	vis := m.filtered()
	head := []string{
		st.Emphasis.Render(tr("Quick jump")) + "  " + st.Muted.Render(fmt.Sprintf("(%d)", len(vis))),
		m.input.View(),
		"",
	}
	footer := []string{"", st.Muted.Render(truncate(tr("↑/↓: select   enter: run   esc: close"), rowW))}

	var body []string
	if len(vis) == 0 {
		body = []string{st.Muted.Render(tr("No matches."))}
	} else {
		var rows []string
		var isHeader []bool
		cursorRow := 0
		lastKind := paletteItemKind(-1)
		showSections := strings.TrimSpace(m.input.Value()) == ""
		for i, it := range vis {
			if showSections && it.kind != lastKind {
				rows = append(rows, st.Subtitle.Render(paletteSectionHeader(it.kind)))
				isHeader = append(isHeader, true)
				lastKind = it.kind
			}
			if i == m.cursor {
				cursorRow = len(rows)
			}
			rows = append(rows, components.RenderListRow(st, m.renderRow(it, rowW-2), i == m.cursor, rowW))
			isHeader = append(isHeader, false)
		}
		budget := minInt(16, height-4-len(head)-len(footer))
		if budget < 3 {
			budget = 3
		}
		start, end := windowAroundCursor(cursorRow, len(rows), budget)
		if start > 0 && start == cursorRow && isHeader[start-1] && end-1 > cursorRow {
			start--
			end--
		}
		body = rows[start:end]
	}

	lines := append(append(head, body...), footer...)
	modal := st.PaneFocused.Width(modalW - 2).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, modal)
}

func paletteSectionHeader(k paletteItemKind) string {
	switch k {
	case paletteSession:
		return tr("Sessions")
	case paletteProject:
		return tr("Projects")
	default:
		return tr("Commands")
	}
}

func (m paletteModel) renderRow(it paletteItem, maxW int) string {
	st := m.st
	var prefix string
	switch it.kind {
	case paletteSession:
		prefix = stateGlyph(st, it.session.State) + " "
	case paletteProject:
		prefix = st.AgentAccent(it.project.Agent).Render("•") + " "
	default:
		prefix = st.Key.Render("›") + " "
	}
	line := prefix + st.Emphasis.Render(it.label)
	if it.sub != "" {
		line += "   " + st.Muted.Render(it.sub)
	}
	return truncate(line, maxW)
}

// dispatchPalettePick executes the item chosen from the Ctrl-P palette.
func (a App) dispatchPalettePick(it paletteItem) (App, tea.Cmd) {
	switch it.kind {
	case paletteSession:
		return a.attachSession(it.session)
	case paletteProject:
		return a.attachOrCreateProject(it.project)
	case paletteCommand:
		switch it.action {
		case paletteActNewSession:
			a.screen = ScreenSessions
			f := newNewSessionForm(a.styles, a.hosts, a.sessionsM.defaultDir, a.sessionsM.defaultAgent, a.sessionsM.agentCommands)
			a.sessionsM.form = &f
			return a, textInputBlink()
		case paletteActNewProject:
			a.screen = ScreenProjects
			f := newNewProjectForm(a.styles, a.hosts, a.projectsM.defaultAgent, a.projectsM.agentCommands)
			a.projectsM.form = &f
			return a, textInputBlink()
		case paletteActSwitchTheme:
			themes := styles.ThemeNames()
			cur := a.cfg.Theme
			if cur == "" && len(themes) > 0 {
				cur = themes[0]
			}
			next := themes[0]
			for i, name := range themes {
				if name == cur {
					next = themes[(i+1)%len(themes)]
					break
				}
			}
			a.cfg.Theme = next
			a.applyStyles(styles.ForTheme(next))
			a.settings.SetConfig(a.cfg)
			_ = config.Save(a.cfg)
			a.toasts.Set(toastSuccess, fmt.Sprintf(tr("Theme → %s"), next), 3*time.Second)
			return a, nil
		case paletteActTogglePreview:
			a.screen = ScreenSessions
			var cmd tea.Cmd
			a.sessionsM, cmd = a.sessionsM.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
			return a, cmd
		case paletteActUsage:
			a.usageOpen = true
			return a, nil
		case paletteActPair:
			return a, a.pair.Open()
		case paletteActRefresh:
			ccusage.InvalidateCache()
			return a, tea.Batch(a.refreshSessionsCmd(), a.refreshProjectsCmd())
		case paletteActHelp:
			a.helpOpen = true
			a.helpScroll = 0
			return a, nil
		}
	}
	return a, nil
}
