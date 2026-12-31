package tui

import "charm.land/bubbles/v2/key"

// keyMap holds the UI's bindings (spec section 4, Keys). ShortHelp orders
// the key bar and helpGroups the ? help. syncKeys enables each only where
// it acts, so neither offers a key that does nothing.
type keyMap struct {
	Quit, Help, Back, Refresh key.Binding
	// Auto turns auto refresh on and off (B20); Refresh's help names it.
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
	// Left and Right move along a focused tab row (T29), between the
	// Metrics grid's widgets (T4), or the chart's cursor while c shows it
	// (B18, ADR 0020 amended); they never show it. Left's help names
	// both. Wait and WaitBack step through the waits the chart shows
	// alone (B19); Wait's help names both.
	Left, Right, Wait, WaitBack key.Binding
	// TabNum opens a tab by its fixed number (spec D5), shown only in the
	// ? help: the fast path beside ←→ on the tab rows (ADR 0021, amended).
	TabNum key.Binding
	// Slice and SliceBack step the chart's slice (spec D1).
	Slice, SliceBack key.Binding
	// Expand opens the highlighted digest into its statements (+), or
	// closes it (-) (D13).
	Expand key.Binding
	// PanelTab opens Telemetry's tabs by number: 8 Metrics, 9 Events (R3
	// spec T1, ADR 0020). It shows only in the ? help, as TabNum does;
	// the top tab row switches the panels (ADR 0021).
	PanelTab key.Binding
	// Cursor shows the chart's cursor on its newest bar, or hides it: the
	// only key that shows it, on every panel with a load chart (ADR 0020,
	// amended).
	Cursor key.Binding
	// tabRow says focus is on one of the panel's tab rows, where the bar
	// shows only ←→ along it, how to move between rows, c (a view opens
	// on a tab row, and ←→ there don't move the cursor), esc, ? and q
	// (T29).
	tabRow bool
	// scopes is set where enter scopes the chart, on the rows of a tab
	// other than Top SQL's, rather than opening (D9, amended).
	scopes bool
	// detail is set on the SQL detail, whose own key, y, the bar keeps
	// past its chart's w/W.
	detail bool
}

func newKeyMap() keyMap {
	return keyMap{
		Quit:      key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
		Help:      key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		Back:      key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		Refresh:   key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh")),
		Auto:      key.NewBinding(key.WithKeys("a"), key.WithDisabled()),
		Up:        key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑↓", "move")),
		Down:      key.NewBinding(key.WithKeys("down", "j")),
		Sort:      key.NewBinding(key.WithKeys("s"), key.WithHelp("s/S", "sort"), key.WithDisabled()),
		SortBack:  key.NewBinding(key.WithKeys("S"), key.WithDisabled()),
		Top:       key.NewBinding(key.WithKeys("g", "home"), key.WithHelp("g/G", "first / last")),
		Bottom:    key.NewBinding(key.WithKeys("G", "end")),
		Filter:    key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter")),
		Open:      key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open")),
		Return:    key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back"), key.WithDisabled()),
		Window:    key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "range"), key.WithDisabled()),
		PageUp:    key.NewBinding(key.WithKeys("pgup"), key.WithHelp("pgup/pgdn", "page"), key.WithDisabled()),
		PageDown:  key.NewBinding(key.WithKeys("pgdown"), key.WithDisabled()),
		Copy:      key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "copy SQL"), key.WithDisabled()),
		Zone:      key.NewBinding(key.WithKeys("z"), key.WithHelp("z", "local/UTC")),
		Left:      key.NewBinding(key.WithKeys("left", "h"), key.WithHelp("←→", "cursor"), key.WithDisabled()),
		Right:     key.NewBinding(key.WithKeys("right", "l"), key.WithDisabled()),
		Wait:      key.NewBinding(key.WithKeys("w"), key.WithHelp("w/W", "wait"), key.WithDisabled()),
		WaitBack:  key.NewBinding(key.WithKeys("W"), key.WithDisabled()),
		TabNum:    key.NewBinding(key.WithKeys("1", "2", "3", "4", "5", "6", "7"), key.WithHelp("1–7", "a tab"), key.WithDisabled()),
		Slice:     key.NewBinding(key.WithKeys("b"), key.WithHelp("b/B", "slice"), key.WithDisabled()),
		SliceBack: key.NewBinding(key.WithKeys("B"), key.WithDisabled()),
		Expand:    key.NewBinding(key.WithKeys("+", "-"), key.WithHelp("+/-", "expand"), key.WithDisabled()),
		PanelTab:  key.NewBinding(key.WithKeys("8", "9"), key.WithHelp("8/9", "metrics/events"), key.WithDisabled()),
		Cursor:    key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "cursor"), key.WithDisabled()),
	}
}

// ShortHelp is the key bar, in the order it shows them: the screen's
// own keys first, then the ones every screen has. Up's help names Down
// too, as Top's names Bottom and PageUp's PageDown; g and G show only in
// the ? help.
func (k keyMap) ShortHelp() []key.Binding {
	if k.tabRow {
		return []key.Binding{k.Left, k.Up, k.Down, k.Cursor, k.Return, k.Help, k.Quit}
	}
	if k.scopes { // a tab row's bar is above
		// enter scoping sits where space, which scoped until 0.2.0, did.
		return []key.Binding{
			k.Up, k.Left, k.Cursor, k.Wait, k.Sort, k.Filter, k.Slice, k.Open, k.Expand, k.Window, k.Zone, k.Copy,
			k.Refresh, k.Return, k.Back, k.Help, k.Quit,
		}
	}
	return []key.Binding{
		k.Up, k.Open, k.Left, k.Cursor, k.Wait, k.Sort, k.Filter, k.Slice, k.Expand, k.Window, k.Zone, k.Copy,
		k.Refresh, k.Return, k.Back, k.Help, k.Quit,
	}
}

// narrowDrops are the bar's keys in the order a narrow terminal drops
// them, until the rest fits beside "? more": each stays in the ? help.
// In Telemetry, enter (a widget full size, or to an event) goes early
// (R3 spec T1, T6). With ←→ no longer showing the chart's cursor, an
// 80-column bar keeps the key that does, c, past s; and while the
// cursor shows, ←→, which move it, past t (ADR 0020, amended). On a tab
// row, c goes first and ←→ along it last (T29).
func (k keyMap) narrowDrops(telemetry bool) []key.Binding {
	// Scoping, enter on a tab other than Top SQL's, drops where space,
	// which scoped until 0.2.0, did: second (D9, amended).
	if k.scopes && !k.tabRow {
		return []key.Binding{k.Expand, k.Open, k.Slice, k.Zone, k.Back, k.Refresh, k.Copy, k.Wait, k.Return, k.Sort, k.Cursor, k.Filter, k.Window, k.Left, k.Up}
	}
	switch {
	case k.tabRow:
		return []key.Binding{k.Cursor, k.Return, k.Up, k.Down, k.Left}
	case k.detail:
		return []key.Binding{k.Expand, k.Slice, k.Zone, k.Back, k.Refresh, k.Wait, k.Copy, k.Return, k.Sort, k.Cursor, k.Filter, k.Window, k.Left, k.Open, k.Up}
	case telemetry:
		return []key.Binding{k.Expand, k.Open, k.Slice, k.Zone, k.Back, k.Refresh, k.Copy, k.Wait, k.Return, k.Sort, k.Cursor, k.Filter, k.Window, k.Left, k.Up}
	}
	return []key.Binding{k.Expand, k.Slice, k.Zone, k.Back, k.Refresh, k.Copy, k.Wait, k.Return, k.Sort, k.Cursor, k.Filter, k.Window, k.Left, k.Open, k.Up}
}
