package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// toLegend climbs from the rows with ↑ until focus is on the load
// chart's legend, failing if it never gets there.
func (d *driver) toLegend() {
	d.t.Helper()
	for range 10 {
		if d.m.focus() == focusLegend {
			return
		}
		d.key("up")
	}
	d.t.Fatalf("↑ never reached the legend; focus %v", d.m.focus())
}

// loadLegend is the load chart's legend line as drawn, colour kept: the
// line holding the fixture's first wait.
func loadLegend(v string) string { return rawLine(v, "■ CPU") }

func TestUpFromTheTopRowFocusesTheLegend(t *testing.T) {
	for _, size := range [][2]int{{120, 40}, {80, 24}} {
		d := open(t, fakeWith(viewInst()))
		d.resize(size[0], size[1])
		d.toLegend()
		d.key("up") // nothing above it
		if d.m.focus() != focusLegend {
			t.Fatalf("%v: ↑ on the legend moved focus to %v", size, d.m.focus())
		}
		if l := plain(loadLegend(d.view())); !strings.HasPrefix(l, "›") {
			t.Errorf("%v: focused legend %q, want › in place of the box's edge", size, l)
		}
		if row, _ := d.m.topRow(); strings.HasPrefix(plain(row), "›") {
			t.Errorf("%v: the top row keeps its › with the legend focused: %q", size, plain(row))
		}
	}
}

func TestUpOnTheTopRowStaysWithoutALegend(t *testing.T) {
	piOff := viewInst()
	piOff.PIEnabled = false
	for name, f := range map[string]*awstest.Fake{
		"PI off": fakeWith(piOff),
		"failed": func() *awstest.Fake {
			f := fakeWith(viewInst())
			f.Errs = map[string]error{"Load": &aws.Error{Kind: aws.KindThrottled, Op: "pi:GetResourceMetrics"}}
			return f
		}(),
		"no load": func() *awstest.Fake { f := fakeWith(viewInst()); f.LoadResult = aws.Load{}; return f }(),
	} {
		d := openConfig(t, f, func(*Config) {})
		d.m.setFocus(focusTop)
		d.key("up")
		if d.m.focus() != focusTop {
			t.Errorf("%s: ↑ on the top row moved focus to %v with no legend", name, d.m.focus())
		}
		if bar := plain(lastLine(d.view())); strings.Contains(bar, "waits") {
			t.Errorf("%s: bar %q offers the legend with none drawn", name, bar)
		}
	}
}

func TestUpOntoTheLegendChoosesTheFirstWait(t *testing.T) {
	// As a tab row's focus highlights a tab, the legend's shows a wait:
	// the first, shown alone, as w would choose it.
	d := open(t, fakeWith(viewInst()))
	d.toLegend()
	_, labels := seriesOf(&d.m.view.chartState)
	if got := d.m.view.only; got != labels[0] {
		t.Errorf("↑ onto the legend chose %q, want the first wait, %q", got, labels[0])
	}
	w := open(t, fakeWith(viewInst()))
	w.key("w")
	if w.m.view.only != d.m.view.only {
		t.Errorf("↑ onto the legend and w differ: only %q vs %q", d.m.view.only, w.m.view.only)
	}
}

func TestUpOntoTheLegendKeepsAChosenWait(t *testing.T) {
	d := open(t, fakeWith(viewInst()))
	d.key("w")
	d.key("w")
	chosen := d.m.view.only
	d.toLegend()
	if d.m.view.only != chosen {
		t.Errorf("↑ onto the legend changed the chosen wait %q to %q", chosen, d.m.view.only)
	}
}

func TestSideArrowsOnTheLegendStopAtItsEnds(t *testing.T) {
	d := open(t, fakeWith(viewInst()))
	d.toLegend()
	_, labels := seriesOf(&d.m.view.chartState)
	d.key("right")
	if got := d.m.view.only; got != labels[1] {
		t.Fatalf("→ on the legend chose %q, want the second wait, %q", got, labels[1])
	}
	for range len(labels) + 1 {
		d.key("right")
	}
	if got := d.m.view.only; got != labels[len(labels)-1] {
		t.Errorf("→ past the last wait chose %q, want it to stay on the last, %q", got, labels[len(labels)-1])
	}
	for range len(labels) + 1 {
		d.key("left")
	}
	if got := d.m.view.only; got != labels[0] {
		t.Errorf("← past the first wait chose %q, want it to stay on the first, %q", got, labels[0])
	}
	if d.m.focus() != focusLegend {
		t.Errorf("choosing a wait moved focus to %v", d.m.focus())
	}
}

func TestEscOnTheLegendShowsAllAndReturnsToTheTopRow(t *testing.T) {
	// The legend never has focus with nothing highlighted: esc shows all
	// waits and takes focus down to the top row.
	d := open(t, fakeWith(viewInst()))
	d.toLegend()
	d.key("esc")
	if d.m.view.only != "" || d.m.focus() != focusTop || d.m.screen != screenInstance {
		t.Errorf("esc on the legend: only %q, focus %v, screen %v; want all waits, the top row, the view kept",
			d.m.view.only, d.m.focus(), d.m.screen)
	}
}

func TestSideArrowsOnTheLegendChooseWaitsWhileTheCursorShows(t *testing.T) {
	d := open(t, fakeWith(viewInst()))
	d.key("c")
	at := d.m.view.cursorAt
	d.toLegend()
	d.key("right")
	if d.m.view.only == "" || d.m.focus() != focusLegend {
		t.Errorf("→ on the legend with the cursor shown: only %q, focus %v; want a wait chosen there", d.m.view.only, d.m.focus())
	}
	if !d.m.view.cursorOn || d.m.view.cursorAt != at {
		t.Errorf("→ on the legend moved the cursor: on %v, at %v, want %v", d.m.view.cursorOn, d.m.view.cursorAt, at)
	}
}

func TestLegendHighlightsTheChosenWait(t *testing.T) {
	for _, size := range [][2]int{{120, 40}, {80, 24}} {
		d := open(t, fakeWith(viewInst()))
		d.resize(size[0], size[1])
		d.toLegend()
		if l := loadLegend(d.view()); !strings.Contains(l, d.m.st.focusPill.Render("CPU")) {
			t.Errorf("%v: legend %q, want the chosen CPU in the focus pill", size, l)
		}
		d.key("down")
		if l := loadLegend(d.view()); strings.Contains(l, d.m.st.focusPill.Render("CPU")) {
			t.Errorf("%v: legend %q keeps the pill with focus gone from it", size, l)
		}
	}
}

func TestDownFromTheLegendGoesToTheTopRow(t *testing.T) {
	d := open(t, fakeWith(viewInst()))
	d.toLegend()
	d.key("down")
	if d.m.focus() != focusTop {
		t.Errorf("↓ on the legend moved focus to %v, want the top row", d.m.focus())
	}
}

func TestEscClearsTheChosenWaitBeforeTheFilter(t *testing.T) {
	for _, from := range []string{"rows", "top row", "legend"} {
		d := open(t, fakeWith(viewInst()))
		d.key("/")
		d.typeText("SELECT")
		d.key("enter")
		d.key("w")
		switch from {
		case "top row":
			d.m.setFocus(focusTop)
		case "legend":
			d.toLegend()
		}
		d.key("esc")
		if d.m.screen != screenInstance || d.m.view.only != "" || d.m.view.filter == "" {
			t.Errorf("from the %s, esc: screen %v, only %q, filter %q; want the wait cleared, the filter kept",
				from, d.m.screen, d.m.view.only, d.m.view.filter)
		}
		d.key("esc")
		if d.m.screen != screenInstance || d.m.view.filter != "" {
			t.Errorf("from the %s, a second esc: screen %v, filter %q; want the filter cleared", from, d.m.screen, d.m.view.filter)
		}
	}
}

func TestEscClearsTheChosenWaitBeforeLeaving(t *testing.T) {
	d := open(t, fakeWith(viewInst()))
	d.key("w")
	if h := d.m.keys.Return.Help(); h.Desc != "all waits" {
		t.Errorf("esc's help %q, want it to say it shows all waits", h.Desc)
	}
	d.key("esc")
	if d.m.screen != screenInstance || d.m.view.only != "" {
		t.Errorf("esc with a wait chosen: screen %v, only %q; want the view kept, all waits shown", d.m.screen, d.m.view.only)
	}
	d.key("esc")
	if d.m.screen != screenList {
		t.Errorf("a second esc stayed on screen %v, want the list", d.m.screen)
	}
}

func TestEscClearsTheChosenWaitBeforeLeavingTelemetry(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("w")
	d.key("esc")
	if !d.m.view.telemetry || d.m.view.only != "" {
		t.Errorf("esc with a wait chosen on Telemetry: telemetry %v, only %q; want Telemetry kept, all waits", d.m.view.telemetry, d.m.view.only)
	}
}

func TestLegendFocusWorksWithTelemetryOpen(t *testing.T) {
	d, _ := openTelemetry(t)
	d.toLegend()
	d.key("right")
	if d.m.view.only == "" || !d.m.view.telemetry {
		t.Errorf("→ on the legend over Telemetry: only %q, telemetry %v", d.m.view.only, d.m.view.telemetry)
	}
}

func TestLegendFocusActsAsTheTopRowWhileTheLegendIsGone(t *testing.T) {
	f := fakeWith(viewInst())
	d := open(t, f)
	d.toLegend()
	f.LoadResult = aws.Load{}
	d.key("r")
	d.settleAll()
	if d.m.focus() != focusTop {
		t.Errorf("legend gone: focus %v, want the top row", d.m.focus())
	}
	if l := plain(loadLegend(d.view())); strings.HasPrefix(l, "›") {
		t.Errorf("a › marks a legend that's gone: %q", l)
	}
}

func TestKeyBarOnTheLegendSaysWhereKeysGo(t *testing.T) {
	d := open(t, fakeWith(viewInst()))
	d.m.setFocus(focusTop)
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "↑ waits") {
		t.Errorf("top row's bar %q, want ↑ waits", bar)
	}
	d.key("up")
	bar := plain(lastLine(d.view()))
	for _, w := range []string{"←→ waits", "↓ tabs", "esc all waits"} {
		if !strings.Contains(bar, w) {
			t.Errorf("legend's bar %q lacks %q", bar, w)
		}
	}
	if strings.Contains(bar, "↑ ") {
		t.Errorf("legend's bar %q offers ↑ with nothing above", bar)
	}
}

func TestDownFromTheLegendRestoresWhatShowedBefore(t *testing.T) {
	// The legend's highlight is a hover, as the console's: leaving it
	// shows what showed before ↑, all waits or the one w chose.
	d := open(t, fakeWith(viewInst()))
	d.toLegend()
	d.key("right")
	d.key("down")
	if d.m.view.only != "" || d.m.focus() != focusTop {
		t.Errorf("↓ off the legend entered with all waits: only %q, focus %v; want all waits, the top row", d.m.view.only, d.m.focus())
	}
	d = open(t, fakeWith(viewInst()))
	_, labels := seriesOf(&d.m.view.chartState)
	d.key("w")
	d.key("w")
	d.toLegend()
	d.key("right")
	d.key("down")
	if d.m.view.only != labels[1] {
		t.Errorf("↓ off the legend entered with w's %q chose %q, want w's back", labels[1], d.m.view.only)
	}
}

func TestEnterOnTheLegendKeepsTheWait(t *testing.T) {
	d := open(t, fakeWith(viewInst()))
	d.toLegend()
	d.key("right")
	chosen := d.m.view.only
	d.key("enter")
	if d.m.view.only != chosen || d.m.focus() != focusRows {
		t.Errorf("enter on the legend: only %q, focus %v; want %q kept, focus on the rows", d.m.view.only, d.m.focus(), chosen)
	}
	d.toLegend()
	d.key("down")
	if d.m.view.only != chosen {
		t.Errorf("↓ off the legend after enter kept %q: only %q, want it still chosen", chosen, d.m.view.only)
	}
}

func TestLegendNeverKeepsFocusWithNothingHighlighted(t *testing.T) {
	// Whatever shows every series again hands the legend's focus to the
	// top row, as esc does: w or W past the end, b, a click on the
	// highlighted name.
	d := open(t, fakeWith(viewInst()))
	d.toLegend()
	_, labels := seriesOf(&d.m.view.chartState)
	for range labels {
		d.key("w")
	}
	if d.m.view.only != "" || d.m.focus() != focusTop {
		t.Errorf("w past the last wait on the legend: only %q, focus %v; want all, the top row", d.m.view.only, d.m.focus())
	}

	d = open(t, fakeWith(viewInst()))
	d.toLegend()
	d.m.view.toggleOnly(d.m.view.only) // a click on the highlighted name
	d.resize(120, 40)                  // any message
	if d.m.focus() != focusTop {
		t.Errorf("the highlighted name clicked off: focus %v, want the top row", d.m.focus())
	}

	d, _ = openSlices(t, aws.GroupUsers)
	d.toLegend()
	for range 10 {
		if d.m.view.slice == aws.GroupUsers {
			break
		}
		d.key("b")
		d.settleAll()
	}
	if d.m.view.slice != aws.GroupUsers {
		t.Fatalf("b never reached the users slice")
	}
	if d.m.view.only != "" || d.m.focus() != focusTop {
		t.Errorf("b on the legend: only %q, focus %v; want all of the new slice, the top row", d.m.view.only, d.m.focus())
	}
	d.key("up")
	d.key("down")
	if d.m.view.only != "" {
		t.Errorf("↑ then ↓ after b chose %q, want all series of the new slice", d.m.view.only)
	}
}

func TestRowKeysFromTheLegendKeepTheWait(t *testing.T) {
	// As enter does, a key that acts on the rows keeps what the screen
	// shows: only ↓ ends the hover.
	d := open(t, fakeWith(viewInst()))
	d.toLegend()
	chosen := d.m.view.only
	d.key("/")
	if d.m.view.only != chosen || d.m.focus() != focusRows {
		t.Errorf("/ on the legend: only %q, focus %v; want %q kept, focus on the rows", d.m.view.only, d.m.focus(), chosen)
	}
}

func TestEscHidesTheCursorBeforeClearingTheWait(t *testing.T) {
	d := open(t, fakeWith(viewInst()))
	d.key("w")
	d.key("c")
	d.key("esc")
	if d.m.view.cursorOn || d.m.view.only == "" {
		t.Errorf("first esc: cursor %v, only %q; want the cursor hidden, the wait kept", d.m.view.cursorOn, d.m.view.only)
	}
	d.key("esc")
	if d.m.view.only != "" {
		t.Errorf("second esc: only %q, want all waits", d.m.view.only)
	}
}

func TestUpOnTheTopRowStaysWhenTheSliceNamesNoSeries(t *testing.T) {
	// A slice with load but no series of its own draws "no user data",
	// not a legend: there's nothing for focus to highlight.
	d, f := openSlices(t, aws.GroupUsers)
	f.LoadBySlice[aws.GroupUsers] = aws.Load{Total: someLoad().Total}
	for range 10 {
		if d.m.view.slice == aws.GroupUsers {
			break
		}
		d.key("b")
		d.settleAll()
	}
	if d.m.view.slice != aws.GroupUsers || !strings.Contains(plain(d.view()), "no user data") {
		t.Fatalf("the users slice without series isn't drawn:\n%s", plain(d.view()))
	}
	d.m.setFocus(focusTop)
	d.key("up")
	if d.m.focus() != focusTop || d.m.view.only != "" {
		t.Errorf("↑ with no legend drawn: focus %v, only %q; want the top row, all", d.m.focus(), d.m.view.only)
	}
}

func TestUpReachesALegendOfOtherAlone(t *testing.T) {
	// Waits always draw a legend, "other" alone when no wait is named.
	f := fakeWith(viewInst())
	f.LoadResult = aws.Load{Total: someLoad().Total}
	d := open(t, f)
	d.toLegend()
	if d.m.view.only != "other" {
		t.Errorf("legend of other alone: only %q, want other highlighted", d.m.view.only)
	}
}

func TestDownFromTheLegendAfterARefreshDropsTheFirstChoice(t *testing.T) {
	// A refresh can drop the wait w chose while the legend highlights
	// another: ↓ then shows all, not a series the chart doesn't draw.
	f := fakeWith(viewInst())
	d := open(t, f)
	d.key("w") // CPU
	d.toLegend()
	d.key("right") // IO:DataFileRead
	l := someLoad()
	l.BySlice = l.BySlice[1:] // CPU gone
	f.LoadResult = l
	d.key("r")
	d.settleAll()
	if d.m.view.only != "IO:DataFileRead" || d.m.focus() != focusLegend {
		t.Fatalf("after the refresh: only %q, focus %v; want IO:DataFileRead on the legend", d.m.view.only, d.m.focus())
	}
	d.key("down")
	if d.m.view.only != "" {
		t.Errorf("↓ after a refresh dropped w's CPU chose %q, want all waits", d.m.view.only)
	}
}

// legendNameClick is a click on label's name in the load chart's
// legend, where loadLegendClick looks: two lines under its tick line.
func legendNameClick(t *testing.T, d *driver, label string) tea.MouseClickMsg {
	t.Helper()
	lines := strings.Split(plain(d.view()), "\n")
	axis := -1
	for i, l := range lines {
		if strings.Contains(l, "Database load") {
			for j := i + 1; j < len(lines) && axis < 0; j++ {
				if strings.Contains(lines[j], "┬") {
					axis = j
				}
			}
			break
		}
	}
	for _, s := range d.m.view.legendAt {
		if s.label == label && axis >= 0 {
			return clickAt(s.from+2, axis+2)
		}
	}
	t.Fatalf("no %q in the legend", label)
	return tea.MouseClickMsg{}
}

func TestClickOnTheLegendKeepsTheWaitAsEnterDoes(t *testing.T) {
	d := open(t, fakeWith(viewInst()))
	d.toLegend()
	d.send(legendNameClick(t, d, "IO:DataFileRead"))
	if d.m.view.only != "IO:DataFileRead" || d.m.focus() != focusRows {
		t.Fatalf("a click on IO:DataFileRead from the legend: only %q, focus %v; want it kept, focus on the rows", d.m.view.only, d.m.focus())
	}
	d.toLegend()
	d.key("down")
	if d.m.view.only != "IO:DataFileRead" {
		t.Errorf("↓ after the click undid it: only %q", d.m.view.only)
	}
}

func TestNarrowKeyBarKeepsEscWhileAWaitIsChosen(t *testing.T) {
	d := open(t, fakeWith(viewInst()))
	d.resize(80, 24)
	d.key("w")
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc all waits") {
		t.Errorf("80-column bar %q, want esc all waits: esc no longer goes back", bar)
	}
}

func TestClickOnTheHighlightedNameKeepsIt(t *testing.T) {
	// From the legend a click sets the series, as enter keeps it; off the
	// legend a click on the one shown alone still shows them all.
	d := open(t, fakeWith(viewInst()))
	d.toLegend()
	d.send(legendNameClick(t, d, "CPU"))
	if d.m.view.only != "CPU" || d.m.focus() != focusRows {
		t.Errorf("a click on the highlighted CPU: only %q, focus %v; want CPU kept, focus on the rows", d.m.view.only, d.m.focus())
	}
	d.send(legendNameClick(t, d, "CPU"))
	if d.m.view.only != "" {
		t.Errorf("a click on CPU shown alone, from the rows: only %q, want all", d.m.view.only)
	}
}

func TestDownFromTheLegendRestoresTheSelectedRow(t *testing.T) {
	// A hover filters the rows and may move the cursor off its row; ↓
	// puts back the row selected before ↑, as it puts back the waits.
	d := open(t, fakeWith(viewInst()))
	d.key("down") // s2, which has no CPU load
	want := d.m.cursorRow()
	d.m.setFocus(focusTop) // as a click on a tab puts it
	d.toLegend()           // CPU: s2 filtered out
	d.key("down")
	if got := d.m.cursorRow(); got != want {
		t.Errorf("↓ off the legend left the cursor on %q, want %q, selected before ↑", got, want)
	}
}
