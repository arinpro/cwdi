package tui

import "charm.land/bubbles/v2/key"

// keyMap holds the bindings every screen shares (spec section 4, Keys).
// It implements help.KeyMap for the footer and the ? help.
type keyMap struct {
	Quit, Help, Back key.Binding
}

func newKeyMap() keyMap {
	return keyMap{
		Quit: key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
		Help: key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		Back: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back, cancelling calls")),
	}
}

// ShortHelp is the one-line footer.
func (k keyMap) ShortHelp() []key.Binding { return []key.Binding{k.Help, k.Quit} }

// FullHelp is what ? shows.
func (k keyMap) FullHelp() [][]key.Binding { return [][]key.Binding{{k.Back, k.Help, k.Quit}} }
