package tui

import "charm.land/bubbles/v2/key"

// keyMap holds the UI's bindings (spec section 4, Keys). It implements
// help.KeyMap for the footer and the ? help. syncKeys enables each only
// where it acts, so the footer and ? offer nothing that does nothing.
type keyMap struct {
	Quit, Help, Back, Refresh key.Binding
	Up, Down, Filter, Open    key.Binding
	// Return is Esc off the list, where going back is all it does.
	Return, Window, WindowBack key.Binding
	// Focus moves between the chart and top SQL; PageUp, PageDown and
	// Copy act in the SQL detail.
	Focus, PageUp, PageDown, Copy key.Binding
	// Zone switches times between the local zone and UTC (R1b B9), and
	// Custom opens the range picker (B4).
	Zone, Custom key.Binding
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
		// Window's help names both keys, so WindowBack has none of its own.
		Window:     key.NewBinding(key.WithKeys("t"), key.WithHelp("t/T", "window"), key.WithDisabled()),
		WindowBack: key.NewBinding(key.WithKeys("T"), key.WithDisabled()),
		Focus:      key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "focus"), key.WithDisabled()),
		PageUp:     key.NewBinding(key.WithKeys("pgup"), key.WithHelp("pgup", "page up"), key.WithDisabled()),
		PageDown:   key.NewBinding(key.WithKeys("pgdown"), key.WithHelp("pgdn", "page down"), key.WithDisabled()),
		Copy:       key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "copy"), key.WithDisabled()),
		Zone:       key.NewBinding(key.WithKeys("z"), key.WithHelp("z", "local/UTC")),
		Custom:     key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "custom range"), key.WithDisabled()),
	}
}

// ShortHelp is the one-line footer.
func (k keyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Return, k.Filter, k.Open, k.Focus, k.Window, k.Copy, k.Refresh, k.Help, k.Quit}
}

// FullHelp is what ? shows.
func (k keyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Open, k.Filter},
		{k.Focus, k.Window, k.Custom, k.Zone, k.Return, k.Refresh}, // Window's help names T too
		{k.PageUp, k.PageDown, k.Copy},
		{k.Back, k.Help, k.Quit},
	}
}
