package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/arinpro/cwdi/internal/aws"
)

// helpGroup is one heading of the ? help and its keys.
type helpGroup struct {
	name string
	keys []key.Binding
}

// helpGroups are the ? help's headings, each with the keys this screen
// offers; a heading with none is left out.
func (m *Model) helpGroups() []helpGroup {
	k := m.keys
	// The bar folds ←→ into ↑↓'s item; the help says what they do.
	if k.Left.Enabled() && k.Left.Help().Key == "" {
		k.Left.SetHelp("←→", "cursor; on Metrics, charts")
	}
	if k.Cursor.Enabled() && k.Cursor.Help().Key == "" {
		k.Cursor.SetHelp("c", "cursor")
	}
	if k.Cursor.Enabled() {
		k.Cursor.SetHelp("c", "cursor; then ←→ move it")
	}
	// The tab rows: how ↑ reaches them and that ←→ move along them; on
	// one, ←→ are its, not the chart's (T29).
	var arrows, climb key.Binding
	if m.screen == screenInstance && m.tabRowsLive() {
		arrows = key.NewBinding(key.WithKeys("left"), key.WithHelp("←→", "tabs, on a tab row"))
		climb = key.NewBinding(key.WithKeys("up"), key.WithHelp("↑ first", "to the tab rows"))
		if k.tabRow {
			k.Left.SetHelp("", "")
		}
	}
	all := []helpGroup{
		{"Move", []key.Binding{k.Up, k.Top, k.PageUp, k.Open, k.Expand, k.Return, k.Back}},
		{"Find", []key.Binding{k.Sort, k.Filter}},
		{"Tabs", []key.Binding{arrows, climb, k.TabNum, k.PanelTab}},
		{"Chart", []key.Binding{k.Left, k.Cursor, k.Wait, k.Slice, k.Scope}},
		{"Statement", []key.Binding{k.Copy}},
		{"Time", []key.Binding{k.Window, k.Zone, k.Refresh}},
		{"App", []key.Binding{k.Help, k.Quit}},
	}
	out := all[:0]
	for _, g := range all {
		g.keys = slices.DeleteFunc(g.keys, func(b key.Binding) bool { return !offered(b) })
		if len(g.keys) > 0 {
			out = append(out, g)
		}
	}
	return out
}

// helpWidth is the help box's width when the terminal has room.
const helpWidth = 84

// helpBox draws the ? help: a box titled Keys, naming the screen, with
// the groups in two columns of about the same height.
func (m *Model) helpBox() []string {
	width := min(helpWidth, m.width)
	col := (width - 4) / 2 // inside the border and its padding
	// The groups split where the taller column is shortest.
	groups := m.helpGroups()
	total := 0
	for _, g := range groups {
		total += len(g.keys) + 2 // the heading and a blank line after
	}
	half, best := len(groups), total
	for k, lines := 0, 0; k < len(groups); k++ {
		lines += len(groups[k].keys) + 2
		if tall := max(lines, total-lines); tall < best {
			half, best = k+1, tall
		}
	}
	left, right := m.helpColumn(groups[:half], col), m.helpColumn(groups[half:], col)
	body := make([]string, 1, max(len(left), len(right))+2) // a blank line first
	for i := range max(len(left), len(right)) {
		var l, r string
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		body = append(body, l+strings.Repeat(" ", max(0, col-lipgloss.Width(l)))+r)
	}
	if m.screen == screenInstance {
		// What Telemetry costs, on the open instance (R3 spec T15).
		n := len(cloudWatchMetrics(aws.WidgetsFor(m.view.inst.Engine)))
		if text := cloudWatchCountText(n); text != "" {
			for _, l := range strings.Split(ansi.Wrap(text, width-4, ""), "\n") {
				body = append(body, m.st.dim.Render(l))
			}
		}
	}
	body = append(body, m.st.dim.Render("esc or ? closes"))
	title := lipgloss.NewStyle().Bold(true).Render("Keys")
	return m.st.box(width, min(len(body)+2, m.height), title, m.st.dim.Render(m.screenName()), body, true)
}

// cloudWatchCountText says how many metrics one Telemetry fetch asks
// CloudWatch for, which bills each (T15); "" for none.
func cloudWatchCountText(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "Telemetry asks CloudWatch for 1 metric a fetch; CloudWatch bills each."
	}
	return fmt.Sprintf("Telemetry asks CloudWatch for %d metrics a fetch; CloudWatch bills each.", n)
}

// helpColumn lays out groups one under another, each key in the accent
// before what it does, every line cut to width.
func (m *Model) helpColumn(groups []helpGroup, width int) []string {
	var out []string
	for _, g := range groups {
		out = append(out, lipgloss.NewStyle().Bold(true).Render(g.name))
		for _, b := range g.keys {
			h := b.Help()
			k := m.st.accent.Bold(true).Render(h.Key + strings.Repeat(" ", max(1, 11-lipgloss.Width(h.Key))))
			out = append(out, truncate(k+m.st.dim.Render(h.Desc), width))
		}
		out = append(out, "")
	}
	return out
}

// screenName is how the ? help names the screen it's over.
func (m *Model) screenName() string {
	switch m.screen {
	case screenInstance:
		return "instance view"
	case screenSQL:
		return "SQL detail"
	case screenList: // listed for the exhaustive linter; named below
	}
	return "instances"
}

// overlay draws box over base with its top-left corner at column x, row
// y. What's left and right of the box on each line stays drawn: both
// sides are cut at cell positions, keeping their colour codes. Truncate
// ends the left side with a reset, so its colours can't run into the
// box, and TruncateLeft opens the right side's again.
func overlay(base, box []string, x, y int) []string {
	out := slices.Clone(base)
	for i, b := range box {
		r := y + i
		if r < 0 || r >= len(out) {
			continue
		}
		left := ansi.Truncate(out[r], x, "")
		if pad := x - lipgloss.Width(left); pad > 0 {
			left += strings.Repeat(" ", pad)
		}
		out[r] = left + b + ansi.TruncateLeft(out[r], x+lipgloss.Width(b), "")
	}
	return out
}
