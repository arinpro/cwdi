package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// boxRows finds the help box in v: its first and last line and its left
// column, by its top border's title.
func boxRows(t *testing.T, v string) (top, bottom, x int) {
	t.Helper()
	lines := strings.Split(plain(v), "\n")
	top = -1
	for i, l := range lines {
		if before, _, ok := strings.Cut(l, "╭─ Keys"); top < 0 && ok {
			top, x = i, lipgloss.Width(before)
		}
		if top >= 0 && strings.Contains(l, "esc or ? closes") {
			return top, i + 1, x // the bottom border
		}
	}
	t.Fatalf("no help box in:\n%s", v)
	return 0, 0, 0
}

func TestHelpBoxOverlaysTheScreen(t *testing.T) {
	d := open(t, fakeDetail())
	d.resize(120, 40)
	base := strings.Split(plain(d.view()), "\n")
	d.send(press("?"))
	v := d.view()
	lines := strings.Split(plain(v), "\n")
	if len(lines) != len(base) {
		t.Fatalf("help changed the screen's height: %d lines, want %d", len(lines), len(base))
	}
	top, bottom, x := boxRows(t, v)
	if top < 3 || bottom > len(base)-3 || x < 10 {
		t.Errorf("box at rows %d–%d, column %d: want it over the middle of the screen", top, bottom, x)
	}
	for i, l := range lines {
		if i < top || i > bottom {
			if l != base[i] {
				t.Errorf("line %d outside the box changed:\n%q\nwas\n%q", i, l, base[i])
			}
			continue
		}
		if left, was := ansi.Truncate(l, x, ""), ansi.Truncate(base[i], x, ""); left != was {
			t.Errorf("line %d left of the box changed: %q, was %q", i, left, was)
		}
		end := x + helpWidth
		// The top row (T29) is blank past its two tabs.
		blank := strings.TrimSpace(ansi.TruncateLeft(base[i], end, "")) == "" && strings.Contains(base[i], "DB Load Analysis")
		if right, was := ansi.TruncateLeft(l, end, ""), ansi.TruncateLeft(base[i], end, ""); right != was || (strings.TrimSpace(was) == "" && !blank) {
			t.Errorf("line %d right of the box: %q, was %q (want it kept, and not blank)", i, right, was)
		}
		if w, was := lipgloss.Width(l), lipgloss.Width(base[i]); w != was {
			t.Errorf("line %d is %d wide with the box, %d without", i, w, was)
		}
	}
	raw := strings.Split(v, "\n")
	// Over the chart the cut falls inside a bar's colour run, which the
	// reset must close before the box starts.
	for i, b := range d.m.helpBox() {
		if !strings.Contains(raw[top+i], ansi.ResetStyle+b) {
			t.Errorf("box line %d: %q, want a reset right before the box", i, raw[top+i])
		}
	}
	box := strings.Join(lines[top:bottom+1], "\n")
	for _, want := range []string{"Move", "Time", "App", "↑↓", "g/G", "first / last", "t", "range", "z", "q", "quit", "instance view", "Chart", "cursor", "w/W"} {
		if !strings.Contains(box, want) {
			t.Errorf("help box lacks %q:\n%s", want, box)
		}
	}
	for _, k := range []string{"enter", "r", "esc"} {
		d.send(press(k))
		if k == "esc" {
			break
		}
		if d.quit || d.m.screen != screenInstance || !strings.Contains(plain(d.view()), "╭─ Keys") {
			t.Fatalf("%s acted with the help open (quit %v, screen %v)", k, d.quit, d.m.screen)
		}
	}
	if d.m.screen != screenInstance || strings.Contains(plain(d.view()), "╭─ Keys") {
		t.Errorf("esc didn't just close the help (screen %v)", d.m.screen)
	}
	d.send(press("?"))
	d.send(press("?"))
	if got := strings.Split(plain(d.view()), "\n"); strings.Join(got, "\n") != strings.Join(base, "\n") {
		t.Error("? twice didn't give back the screen")
	}
}

func TestHelpBoxFitsAt80Columns(t *testing.T) {
	for name, d := range map[string]*driver{"instance": open(t, fakeDetail()), "detail": openDetail(t, fakeDetail(), func(*Config) {})} {
		d.resize(80, 24)
		d.send(press("?"))
		v := d.view()
		lines := strings.Split(v, "\n")
		if len(lines) != 24 {
			t.Errorf("%s: %d lines, want 24", name, len(lines))
		}
		for i, l := range lines {
			if w := lipgloss.Width(l); w > 80 {
				t.Errorf("%s: line %d is %d wide, over 80", name, i, w)
			}
		}
		top, bottom, _ := boxRows(t, v)
		box := plain(strings.Join(lines[top:bottom+1], "\n"))
		if !strings.Contains(box, "quit") || strings.Contains(box, "…") {
			t.Errorf("%s: the 80-column help box cut a key:\n%s", name, box)
		}
	}
}

func TestQuitKeysWorkFromTheHelp(t *testing.T) {
	for _, k := range []string{"q", "ctrl+c"} {
		d := open(t, hourFake())
		d.send(press("?"))
		d.send(press(k))
		if !d.quit {
			t.Errorf("%s with the help open didn't quit: the box lists it, and q quits everywhere (AC18)", k)
		}
	}
}

func TestOverlayClosesTheLeftSidesStyle(t *testing.T) {
	base := []string{"\x1b[1mbold text that runs under the box\x1b[m"}
	got := overlay(base, []string{"BOX"}, 4, 0)[0]
	if !strings.Contains(got, "\x1b[1mbold"+ansi.ResetStyle+"BOX") {
		t.Errorf("overlay = %q, want the bold run reset before the box", got)
	}
	if plain(got) != "boldBOXxt that runs under the box" {
		t.Errorf("overlay text = %q", plain(got))
	}
}

func TestHelpStatesCloudWatchCount(t *testing.T) {
	const line = "Telemetry asks CloudWatch for 8 metrics a fetch; CloudWatch bills each."
	d := open(t, telemetryFake()) // PostgreSQL: 8 CloudWatch metrics
	d.key("?")
	if v := strings.Join(strings.Fields(strings.ReplaceAll(plain(d.view()), "│", " ")), " "); !strings.Contains(v, line) {
		t.Errorf("? on an instance, want %q (R3 spec T15):\n%s", line, plain(d.view()))
	}
	d.key("?")
	d.key("esc") // back to the list, the instance seen before
	if d.m.screen != screenList {
		t.Fatalf("esc from the instance, screen %v, want the list", d.m.screen)
	}
	d.key("?")
	if v := plain(d.view()); strings.Contains(v, "CloudWatch") {
		t.Errorf("? on the list names a CloudWatch count, want none: no instance is open:\n%s", v)
	}
}

func TestCloudWatchCountText(t *testing.T) {
	for n, want := range map[int]string{
		0: "",
		1: "Telemetry asks CloudWatch for 1 metric a fetch; CloudWatch bills each.",
		3: "Telemetry asks CloudWatch for 3 metrics a fetch; CloudWatch bills each.",
	} {
		if got := cloudWatchCountText(n); got != want {
			t.Errorf("cloudWatchCountText(%d) = %q, want %q", n, got, want)
		}
	}
}
