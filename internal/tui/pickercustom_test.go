package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/arinpro/cwdi/internal/timerange"
)

// underCustom is the picker's line under its custom row.
func underCustom(v string) string {
	lines := strings.Split(plain(v), "\n")
	for i, l := range lines {
		if strings.Contains(l, "custom ") && i+1 < len(lines) {
			return strings.TrimSpace(unframe(lines[i+1]))
		}
	}
	return ""
}

func TestDownFromTheLastRowSelectsCustom(t *testing.T) {
	d := open(t, hourFake()) // 1h, on the hours row
	d.send(press("t"))
	for range 2 {
		d.send(press("down"))
	}
	if p := d.m.view.picker; p.custom || p.row != 3 {
		t.Fatalf("two rows down from hours: custom %v, row %d, want the weeks row", p.custom, p.row)
	}
	d.send(press("down"))
	v := d.view()
	if !d.m.view.picker.custom || !strings.Contains(line(v, "custom "), "[▏") {
		t.Fatalf("↓ from weeks: custom row %q, want it selected, bracketed with the caret", line(v, "custom "))
	}
	for _, row := range gridRows {
		if strings.Contains(line(v, row+" "), "[") {
			t.Errorf("grid row %q still marks a cell while custom is selected", line(v, row+" "))
		}
	}
	d.send(press("down")) // nothing below it
	d.send(press("up"))
	if p := d.m.view.picker; p.custom || p.row != 3 {
		t.Errorf("↑ from custom: custom %v, row %d, want back on the weeks row", p.custom, p.row)
	}
}

func TestCustomShowsNoCaretUnlessSelected(t *testing.T) {
	d := open(t, hourFake())
	d.send(press("t"))
	if l := line(d.view(), "custom "); strings.Contains(l, "▏") || strings.Contains(l, "[") || !strings.Contains(l, "e.g. 90m") {
		t.Errorf("custom row %q with the grid selected, want only the hint: no caret, no brackets", l)
	}
	d.typeText("9") // typing from the grid selects custom
	if l := line(d.view(), "custom "); !d.m.view.picker.custom || !strings.Contains(l, "[9▏") {
		t.Errorf("custom row %q after typing 9, want it selected with 9 and the caret", l)
	}
}

func TestTypedWindowIsReadBack(t *testing.T) {
	d := open(t, hourFake()) // 7 days' retention
	d.send(press("t"))
	if l := underCustom(d.view()); !strings.Contains(l, "1–9999 followed by m, h, d or w") {
		t.Errorf("under custom %q before typing, want the form", l)
	}
	for typed, want := range map[string]string{
		"90m": "90 minutes · enter applies it",
		"1h":  "1 hour · enter applies it",
		"2w":  "before this instance's retention",
		"36":  "isn't",
	} {
		for range 5 {
			d.send(backspace)
		}
		d.typeText(typed)
		v := d.view()
		if l := underCustom(v); !strings.Contains(l, want) {
			t.Errorf("under custom %q after %s, want %q", l, typed, want)
		}
		if n := strings.Count(plain(v), want); n != 1 {
			t.Errorf("after %s the view says %q %d times, want once, under custom", typed, want, n)
		}
	}
}

func TestEnterOnAnEmptyCustomRowSaysToType(t *testing.T) {
	fk := hourFake()
	d := open(t, fk)
	loads := fk.Calls("Load")
	d.send(press("t"))
	for range 4 {
		d.send(press("down"))
	}
	if strings.Contains(d.view(), "type a window") {
		t.Errorf("selecting custom already says to type:\n%s", plain(d.view()))
	}
	d.send(press("enter"))
	d.settleAll()
	if d.m.view.picker == nil || fk.Calls("Load") != loads {
		t.Fatalf("enter on an empty custom row applied the grid's cell")
	}
	if l := underCustom(d.view()); !strings.Contains(l, "type a window, such as 90m") {
		t.Errorf("under custom %q, want type a window, such as 90m", l)
	}
	d.typeText("90m")
	d.send(press("enter"))
	d.settleAll()
	if d.m.rng != timerange.Relative(90*time.Minute) {
		t.Errorf("range %v, want the 90m typed", d.m.rng)
	}
}

func TestPickerKeysOfferTypingOnCustom(t *testing.T) {
	d := open(t, hourFake())
	d.send(press("t"))
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "←↑↓→ move") || strings.Contains(bar, "type") {
		t.Errorf("key bar on the grid %q, want ←↑↓→ move and no typing", bar)
	}
	for range 3 {
		d.send(press("down"))
	}
	bar := plain(lastLine(d.view()))
	for _, want := range []string{"0-9 m h d w type", "↑ grid", "enter apply", "tab absolute", "esc cancel"} {
		if !strings.Contains(bar, want) {
			t.Errorf("key bar on custom %q lacks %q", bar, want)
		}
	}
	if strings.Contains(bar, "move") {
		t.Errorf("key bar on custom %q still offers ←↑↓→ move", bar)
	}
	d.typeText("9")
	if bar := plain(lastLine(d.view())); !strings.HasPrefix(strings.TrimSpace(bar), "⌫ delete") || strings.Contains(bar, " type") {
		t.Errorf("key bar after typing %q, want ⌫ delete first, in place of type", bar)
	}
}

// Reopened on a window typed before, the picker shows it, but typing
// starts a new one rather than adding to it, and ↑ goes to the grid's
// last row, as from a custom row reached with ↓.
func TestReopenedCustomWindowIsReplacedByTyping(t *testing.T) {
	d := openConfig(t, hourFake(), func(c *Config) { c.Range = timerange.Relative(90 * time.Minute) })
	d.send(press("t"))
	if l := line(d.view(), "custom "); !strings.Contains(l, "[90m▏]") {
		t.Fatalf("custom row %q, want the window shown, 90m", l)
	}
	d.typeText("3h")
	if got := d.m.view.picker.typed; got != "3h" {
		t.Errorf("typed %q after typing 3h over 90m, want 3h", got)
	}
	d.send(press("up"))
	if p := d.m.view.picker; p.custom || p.row != len(grid)-1 {
		t.Errorf("↑ from custom: custom %v, row %d, want the weeks row", p.custom, p.row)
	}
	// Deleting edits what's shown instead.
	d.send(press("esc"))
	d.send(press("t"))
	d.send(backspace)
	d.typeText("h")
	if got := d.m.view.picker.typed; got != "90h" {
		t.Errorf("typed %q after ⌫ and h over 90m, want 90h", got)
	}
}
