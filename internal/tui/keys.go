package tui

import "github.com/charmbracelet/bubbles/key"

// Keymap is the complete set of bindings used across the TUI.
// Screen-specific bindings live alongside the screen; this is the global set.
type Keymap struct {
	// Navigation between screens. Order matches the tab bar:
	// Sessions (1) → Projects (2) → Conversations (3) → Notes (4) →
	// Agents (5) → Settings (6) → Network (7).
	Sessions      key.Binding
	Projects      key.Binding
	Conversations key.Binding
	Notes         key.Binding
	Claude        key.Binding
	Settings      key.Binding
	Network       key.Binding

	// In-screen
	Up      key.Binding
	Down    key.Binding
	Left    key.Binding
	Right   key.Binding
	Enter   key.Binding
	Back    key.Binding
	Help    key.Binding
	Palette key.Binding
	Quit    key.Binding
	Refresh key.Binding

	// Session actions
	NewItem  key.Binding
	Kill     key.Binding
	Rename   key.Binding
	EditInEd key.Binding
	// Preview toggles the side-by-side pane preview on the Sessions
	// screen: a read-only view of the selected session's recent pane
	// content, refreshed each second. Off by default so the keystroke
	// list stays short for users who don't want it.
	Preview    key.Binding
	QuickReply key.Binding
	Mute       key.Binding

	// Conversations-screen actions
	ToggleHeadless key.Binding
}

// DefaultKeymap returns ccmux's canonical bindings. Vim-style and arrow keys
// both work. F-keys jump between screens.
func DefaultKeymap() Keymap {
	return Keymap{
		Sessions:      key.NewBinding(key.WithKeys("1", "f1"), key.WithHelp("1", tr("sessions"))),
		Projects:      key.NewBinding(key.WithKeys("2", "f2"), key.WithHelp("2", tr("projects"))),
		Conversations: key.NewBinding(key.WithKeys("3", "f3"), key.WithHelp("3", tr("conversations"))),
		Notes:         key.NewBinding(key.WithKeys("4", "f4"), key.WithHelp("4", tr("notes"))),
		Claude:        key.NewBinding(key.WithKeys("5", "f5"), key.WithHelp("5", "claude")),
		Settings:      key.NewBinding(key.WithKeys("6", "f6"), key.WithHelp("6", tr("settings"))),
		Network:       key.NewBinding(key.WithKeys("7", "f7"), key.WithHelp("7", tr("network (ssh)"))),

		Up:      key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", tr("up"))),
		Down:    key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", tr("down"))),
		Left:    key.NewBinding(key.WithKeys("left", "h"), key.WithHelp("←/h", tr("left"))),
		Right:   key.NewBinding(key.WithKeys("right", "l"), key.WithHelp("→/l", tr("right"))),
		Enter:   key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", tr("select"))),
		Back:    key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", tr("back"))),
		Help:    key.NewBinding(key.WithKeys("?"), key.WithHelp("?", tr("help"))),
		Palette: key.NewBinding(key.WithKeys("ctrl+p"), key.WithHelp("Ctrl-p", tr("quick jump"))),
		Quit:    key.NewBinding(key.WithKeys("ctrl+c", "q"), key.WithHelp("q", tr("quit"))),
		Refresh: key.NewBinding(key.WithKeys("r"), key.WithHelp("r", tr("refresh"))),

		NewItem:    key.NewBinding(key.WithKeys("n"), key.WithHelp("n", tr("new"))),
		Kill:       key.NewBinding(key.WithKeys("x"), key.WithHelp("x", tr("kill"))),
		Rename:     key.NewBinding(key.WithKeys("R"), key.WithHelp("R", tr("rename"))),
		EditInEd:   key.NewBinding(key.WithKeys("e"), key.WithHelp("e", tr("edit"))),
		Preview:    key.NewBinding(key.WithKeys("p"), key.WithHelp("p", tr("preview"))),
		QuickReply: key.NewBinding(key.WithKeys("i"), key.WithHelp("i", tr("reply"))),
		Mute:       key.NewBinding(key.WithKeys("m"), key.WithHelp("m", tr("mute"))),

		ToggleHeadless: key.NewBinding(key.WithKeys("H"), key.WithHelp("H", tr("toggle headless"))),
	}
}
