package tui

import (
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

func TestGJumpsToFirstAndLast(t *testing.T) {
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{inst("alpha", "mysql"), inst("beta", "mysql"), inst("gamma", "mysql")}}})
	d.settleAll()
	d.send(press("G"))
	if l := line(d.view(), "›"); !strings.Contains(l, "gamma") {
		t.Errorf("G on the list: cursor %q, want the last instance", l)
	}
	d.send(press("g"))
	if l := line(d.view(), "›"); !strings.Contains(l, "alpha") {
		t.Errorf("g on the list: cursor %q, want the first instance", l)
	}

	f := fakeDetail()
	f.SQLTexts["q1"] = aws.SQLText{Text: longText(200), Status: "AVAILABLE"}
	d = open(t, f)
	d.send(press("G"))
	if l := line(d.view(), "›"); !strings.Contains(l, "stock") {
		t.Errorf("G in top SQL: cursor %q, want the last statement", l)
	}
	d.send(press("g"))
	if l := line(d.view(), "›"); !strings.Contains(l, "orders") {
		t.Errorf("g in top SQL: cursor %q, want the first statement", l)
	}
	d.send(tea.KeyPressMsg{Code: tea.KeyEnd})
	if l := line(d.view(), "›"); !strings.Contains(l, "stock") {
		t.Errorf("End in top SQL: cursor %q, want the last statement", l)
	}
	d.send(tea.KeyPressMsg{Code: tea.KeyHome})
	if l := line(d.view(), "›"); !strings.Contains(l, "orders") {
		t.Errorf("Home in top SQL: cursor %q, want the first statement", l)
	}

	d.send(press("enter"))
	d.settleAll()
	d.send(press("G"))
	if !hasLine(d.view(), "line_200") {
		t.Errorf("G in the detail didn't reach the last line:\n%s", d.view())
	}
	d.send(press("g"))
	if !hasLine(d.view(), "line_1") {
		t.Errorf("g in the detail didn't return to the first line:\n%s", d.view())
	}
}

// lastLine is the screen's last line: the key bar.
func lastLine(v string) string {
	lines := strings.Split(v, "\n")
	return lines[len(lines)-1]
}

// resize sends the terminal's new size.
func (d *driver) resize(w, h int) { d.send(tea.WindowSizeMsg{Width: w, Height: h}) }

// barKeys are the bindings the key bar may show; g/G live in the help
// box, Bottom has no help of its own, and ←→ share ↑↓'s item.
func barKeys(k *keyMap) map[string]*key.Binding {
	return map[string]*key.Binding{
		"Quit": &k.Quit, "Help": &k.Help, "Back": &k.Back, "Refresh": &k.Refresh,
		"Up": &k.Up, "Filter": &k.Filter, "Open": &k.Open, "Return": &k.Return,
		"Window": &k.Window, "Copy": &k.Copy, "Zone": &k.Zone,
		"Cursor": &k.Cursor, "Wait": &k.Wait, "Tab": &k.Tab, "Slice": &k.Slice, "Scope": &k.Scope, "Expand": &k.Expand,
	}
}

func TestKeyBarListsEveryOfferedKey(t *testing.T) {
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{viewInst()}}})
	d.settleAll()
	screens := map[string]*driver{"list": d, "instance": open(t, fakeDetail()), "detail": openDetail(t, fakeDetail(), func(*Config) {})}
	for name, d := range screens {
		// Every key fits from 224 columns; the instance screen's chart
		// keys take it past 120 (B18), r/a past 150 (B20), tab past
		// 160 (R2 D20) and m past 210 (R3 T1).
		d.resize(224, 40)
		bar := plain(lastLine(d.view()))
		items := strings.Split(strings.TrimSpace(bar), "   ")
		for field, b := range barKeys(&d.m.keys) {
			h := b.Help()
			item := h.Key + " " + h.Desc
			if got := slices.Contains(items, item); got != offered(*b) {
				t.Errorf("%s: %s offered %v, but the key bar %q shows %q: %v", name, field, offered(*b), bar, item, got)
			}
		}
	}
}

func TestKeyBarFallsBackToMore(t *testing.T) {
	d := open(t, fakeDetail())
	d.resize(80, 24)
	bar := plain(lastLine(d.view()))
	if w := lipgloss.Width(bar); w != 80 {
		t.Errorf("key bar is %d wide, want 80", w)
	}
	for _, want := range []string{"↑↓←→ move", "enter open", "t range", "? more", "q quit"} {
		if !strings.Contains(bar, want) {
			t.Errorf("80-column key bar %q lacks %q", bar, want)
		}
	}
	if strings.Contains(bar, "? help") || strings.Contains(bar, "…") {
		t.Errorf("80-column key bar %q, want ? more and no cut", bar)
	}
	d.resize(224, 40)
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "? help") || strings.Contains(bar, "more") {
		t.Errorf("224-column key bar %q, want every key and ? help", bar)
	}
}

func TestPickerHintsNameItsKeys(t *testing.T) {
	d := open(t, fakeDetail())
	d.send(press("t"))
	v := plain(d.view())
	bar := lastLine(v)
	for _, want := range []string{"←↑↓→ move", "enter apply", "tab absolute", "esc cancel"} {
		if !strings.Contains(bar, want) {
			t.Errorf("picker key bar %q lacks %q", bar, want)
		}
	}
	for _, want := range []string{"Time range", "[Relative]", "minutes", "hours", "days", "weeks", "e.g. 90m, 36h, 2w", "1–9999 followed by m, h, d or w"} {
		if !strings.Contains(v, want) {
			t.Errorf("relative picker lacks %q:\n%s", want, v)
		}
	}
	d.send(press("tab"))
	v = plain(d.view())
	if bar := lastLine(v); !strings.Contains(bar, "tab relative") || !strings.Contains(bar, "←↑↓→ field") {
		t.Errorf("absolute picker key bar %q, want tab relative and ←↑↓→ field", bar)
	}
	if !strings.Contains(v, "[Absolute]") {
		t.Errorf("absolute picker doesn't mark its tab:\n%s", v)
	}
}
