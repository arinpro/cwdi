package tui

import "charm.land/bubbles/v2/key"

// keyMap holds the UI's bindings (spec section 4, Keys). ShortHelp orders
// the key bar and helpGroups the ? help. syncKeys enables each only where
// it acts, so neither offers a key that does nothing.
type keyMap struct {
	Quit, Help, Back, Refresh key.Binding
	// Auto turns auto refresh on and off (B20); its help says which.
	Auto                   key.Binding
	Up, Down, Filter, Open key.Binding
	// Sort moves top SQL's sort to the next column and SortBack reverses
	// it; Sort's help names both keys.
	Sort, SortBack key.Binding
	// Top and Bottom jump to the first and last row, or the text's ends;
	// Top's help names both keys, so Bottom has none of its own.
	Top, Bottom key.Binding
	// Return is Esc off the list, where going back is all it does.
	// Window opens the range picker (ADR 0015).
	Return, Window key.Binding
	// PageUp, PageDown and Copy act in the SQL detail.
	PageUp, PageDown, Copy key.Binding
	// Zone switches times between the local zone and UTC (R1b B9).
	Zone key.Binding
	// Left and Right move the chart's cursor (B18); Left's help names
	// both. Wait and WaitBack step through the waits the chart shows
	// alone (B19); Wait's help names both.
	Left, Right, Wait, WaitBack key.Binding
}

func newKeyMap() keyMap {
	return keyMap{
		Quit:     key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
		Help:     key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		Back:     key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		Refresh:  key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh")),
		Auto:     key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "auto"), key.WithDisabled()),
		Up:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑↓", "move")),
		Down:     key.NewBinding(key.WithKeys("down", "j")),
		Sort:     key.NewBinding(key.WithKeys("s"), key.WithHelp("s/S", "sort"), key.WithDisabled()),
		SortBack: key.NewBinding(key.WithKeys("S"), key.WithDisabled()),
		Top:      key.NewBinding(key.WithKeys("g", "home"), key.WithHelp("g/G", "first / last")),
		Bottom:   key.NewBinding(key.WithKeys("G", "end")),
		Filter:   key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter")),
		Open:     key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open")),
		Return:   key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back"), key.WithDisabled()),
		Window:   key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "range"), key.WithDisabled()),
		PageUp:   key.NewBinding(key.WithKeys("pgup"), key.WithHelp("pgup/pgdn", "page"), key.WithDisabled()),
		PageDown: key.NewBinding(key.WithKeys("pgdown"), key.WithDisabled()),
		Copy:     key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "copy SQL"), key.WithDisabled()),
		Zone:     key.NewBinding(key.WithKeys("z"), key.WithHelp("z", "local/UTC")),
		Left:     key.NewBinding(key.WithKeys("left", "h"), key.WithHelp("←→", "cursor"), key.WithDisabled()),
		Right:    key.NewBinding(key.WithKeys("right", "l"), key.WithDisabled()),
		Wait:     key.NewBinding(key.WithKeys("w"), key.WithHelp("w/W", "wait"), key.WithDisabled()),
		WaitBack: key.NewBinding(key.WithKeys("W"), key.WithDisabled()),
	}
}

// ShortHelp is the key bar, in the order it shows them: the screen's
// own keys first, then the ones every screen has. Up's help names Down
// too, as Top's names Bottom and PageUp's PageDown; g and G show only in
// the ? help.
func (k keyMap) ShortHelp() []key.Binding {
	return []key.Binding{
		k.Up, k.Open, k.Left, k.Wait, k.Sort, k.Filter, k.Window, k.Zone, k.Copy,
		k.Refresh, k.Auto, k.Return, k.Back, k.Help, k.Quit,
	}
}

// narrowDrops are the bar's keys in the order a narrow terminal drops
// them, until the rest fits beside "? more": each stays in the ? help.
func (k keyMap) narrowDrops() []key.Binding {
	return []key.Binding{k.Zone, k.Auto, k.Back, k.Refresh, k.Copy, k.Wait, k.Return, k.Left, k.Sort, k.Filter, k.Window, k.Open, k.Up}
}
