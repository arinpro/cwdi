package tui

import "charm.land/bubbles/v2/key"

// keyMap holds the UI's bindings (spec section 4, Keys). It implements
// help.KeyMap for the footer and the ? help.
type keyMap struct {
	Quit, Help, Back, Refresh key.Binding
	Up, Down, Filter, Open    key.Binding
	// Return is Esc on the instance screen, where going back is all it
	// does; it, Window and WindowBack act only there (setScreen enables
	// them).
	Return, Window, WindowBack key.Binding
}

func newKeyMap() keyMap {
	return keyMap{
		Quit:    key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
		Help:    key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		Back:    key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back, cancelling calls")),
		Refresh: key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh")),
		Up:      key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
		Down:    key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
		Filter:  key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter")),
		Open:    key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open")),
		Return:  key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back"), key.WithDisabled()),
		// t/T name both in the footer; T has its own line in the ? help.
		Window:     key.NewBinding(key.WithKeys("t"), key.WithHelp("t/T", "window"), key.WithDisabled()),
		WindowBack: key.NewBinding(key.WithKeys("T"), key.WithHelp("T", "previous window"), key.WithDisabled()),
	}
}

// ShortHelp is the one-line footer.
func (k keyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Return, k.Filter, k.Open, k.Window, k.Refresh, k.Help, k.Quit}
}

// FullHelp is what ? shows.
func (k keyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Open, k.Filter},
		{k.Window, k.WindowBack, k.Return, k.Refresh},
		{k.Back, k.Help, k.Quit},
	}
}
