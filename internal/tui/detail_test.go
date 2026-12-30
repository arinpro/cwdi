package tui

import (
	"context"
	"errors"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
	"github.com/arinpro/cwdi/internal/tui/clipboard"
)

// The window the fake's top SQL covers, as TopSQL reports it.
var (
	sqlStart = testNow.Add(-time.Hour)
	sqlEnd   = testNow
)

const fullText = "SELECT * FROM orders WHERE id = 42"

// fakeDetail is a fake whose heaviest digest, s1, leads to statement q1.
func fakeDetail() *awstest.Fake {
	f := fakeWith(viewInst())
	f.TopResult.Start, f.TopResult.End = sqlStart, sqlEnd
	f.Examples = map[string]string{"s1": "q1", "s2": "q2"}
	f.SQLTexts = map[string]aws.SQLText{
		"q1": {Text: fullText, Status: "AVAILABLE"},
		"q2": {Text: "UPDATE stock SET n = n - 3", Status: "AVAILABLE"},
	}
	return f
}

// copyTools is a fake clipboard environment: what's on PATH, what runs.
type copyTools struct {
	env   map[string]string
	found bool
	ran   []string // stdin of each run
	// stuck makes the tool run until its context ends, then send why.
	stuck chan error
}

func (c *copyTools) copier() clipboard.Copier {
	return clipboard.Copier{
		Env: func(k string) string { return c.env[k] },
		LookPath: func(name string) (string, error) {
			if c.found && name == "pbcopy" {
				return "/fake/pbcopy", nil
			}
			return "", errors.New("not found")
		},
		Run: func(ctx context.Context, _ string, _ []string, stdin string) error {
			if c.stuck != nil {
				<-ctx.Done()
				c.stuck <- ctx.Err()
				return ctx.Err()
			}
			c.ran = append(c.ran, stdin)
			return nil
		},
	}
}

// openDetail opens f's first instance, then the detail of its heaviest
// top-SQL row.
func openDetail(t *testing.T, f *awstest.Fake, change func(*Config)) *driver {
	t.Helper()
	d := openConfig(t, f, change)
	d.send(press("enter"))
	d.settleAll()
	return d
}

// drain hands the model what commands produce until nothing is in flight
// and nothing more arrives, and returns every message it handed over.
func (d *driver) drain() []tea.Msg {
	d.t.Helper()
	var got []tea.Msg
	for len(d.m.fetches) > 0 {
		got = append(got, d.next())
	}
	for {
		select {
		case msg := <-d.msgs:
			d.send(msg)
			got = append(got, msg)
		case <-time.After(100 * time.Millisecond):
			return got
		}
	}
}

// osc52 returns the text of the OSC 52 request among msgs: what
// tea.SetClipboard asks Bubble Tea to write.
func osc52(msgs []tea.Msg) (string, bool) {
	for _, msg := range msgs {
		if v := reflect.ValueOf(msg); v.Type().String() == "tea.setClipboardMsg" {
			return v.String(), true
		}
	}
	return "", false
}

func TestTabMovesBetweenTabsNotFocus(t *testing.T) {
	f := fakeDetail()
	d := open(t, f)
	if l := line(d.view(), "›"); !strings.Contains(l, "orders") {
		t.Fatalf("cursor line = %q, want the heaviest statement first", l)
	}
	d.send(press("j"))
	if l := line(d.view(), "›"); !strings.Contains(l, "stock") {
		t.Fatalf("cursor line after j = %q, want the next statement", l)
	}
	// → on the sub row opens the next tab and ← comes back, and ↓ lands
	// on the first row (spec D5, D21; T29).
	d.stepTab("right")
	d.settleAll()
	if d.m.view.tab != aws.GroupWaits {
		t.Fatalf("→ opened %v, want the waits tab", d.m.view.tab)
	}
	d.stepTab("left")
	d.settleAll()
	if l := line(d.view(), "›"); d.m.view.tab != aws.GroupSQL || !strings.Contains(l, "orders") {
		t.Fatalf("after → and ←: tab %v, cursor line %q; want SQL, on the heaviest", d.m.view.tab, l)
	}
	d.send(press("j"))
	d.send(press("k"))
	if l := line(d.view(), "›"); !strings.Contains(l, "orders") {
		t.Fatalf("cursor line after j and k = %q, want the heaviest again", l)
	}
	d.send(press("enter"))
	d.settleAll()
	if d.m.screen != screenSQL || f.Calls("ExampleSQL") != 1 {
		t.Errorf("Enter after Tab didn't open the statement (screen %v, %d calls)", d.m.screen, f.Calls("ExampleSQL"))
	}
}

func TestEnterOnSQLOpensDetailWithTwoCalls(t *testing.T) {
	f := fakeDetail()
	d := openDetail(t, f, func(*Config) {})
	if d.m.screen != screenSQL {
		t.Fatalf("screen = %v, want the SQL detail", d.m.screen)
	}
	if e, s := f.Calls("ExampleSQL"), f.Calls("SQLText"); e != 1 || s != 1 {
		t.Fatalf("%d ExampleSQL and %d SQLText calls, want 1 each (AC9)", e, s)
	}
	q := f.LastExampleQuery()
	if q.TokenizedID != "s1" || !q.Start.Equal(sqlStart) || !q.End.Equal(sqlEnd) || q.ResourceID != "db-RES1" {
		t.Errorf("ExampleSQL(%+v), want s1 in the rows' own window", q)
	}
	if q := f.LastSQLTextQuery(); q.SQLID != "q1" {
		t.Errorf("SQLText(%+v), want the example q1", q)
	}
	v := plain(d.view()) // the statement is highlighted
	for _, want := range []string{fullText, "statement with values"} {
		if !strings.Contains(v, want) {
			t.Errorf("detail lacks %q:\n%s", want, v)
		}
	}
}

func TestDetailFetchedOncePerStatementPerSession(t *testing.T) {
	f := fakeDetail()
	d := openDetail(t, f, func(*Config) {})
	d.send(press("esc"))
	if d.m.screen != screenInstance {
		t.Fatalf("Esc from the detail went to %v, want the instance view", d.m.screen)
	}
	d.send(press("enter"))
	d.settleAll()
	if e, s := f.Calls("ExampleSQL"), f.Calls("SQLText"); e != 1 || s != 1 || !strings.Contains(plain(d.view()), fullText) {
		t.Fatalf("reopening made %d ExampleSQL and %d SQLText calls in all, want 1 each: kept in memory (AC12)", e, s)
	}
	// A refresh covers a new window: the digest's example is looked up
	// again there, but statement q1's text is already known.
	d.send(press("esc"))
	f.TopResult.Start, f.TopResult.End = sqlStart.Add(time.Minute), sqlEnd.Add(time.Minute)
	d.send(press("r"))
	d.settleAll()
	d.send(press("enter"))
	d.settleAll()
	if e, s := f.Calls("ExampleSQL"), f.Calls("SQLText"); e != 2 || s != 1 {
		t.Errorf("after a refresh, %d ExampleSQL and %d SQLText calls in all, want 2 and 1", e, s)
	}
}

func TestProcessingIsNotKeptAndRRefetches(t *testing.T) {
	f := fakeDetail()
	f.SQLTexts["q1"] = aws.SQLText{Status: "PROCESSING"}
	tools := &copyTools{found: true}
	d := openDetail(t, f, func(c *Config) { c.Copier = tools.copier() })
	if !strings.Contains(d.view(), processingText) {
		t.Fatalf("detail lacks %q:\n%s", processingText, d.view())
	}
	d.send(press("y"))
	d.drain()
	if len(tools.ran) != 0 || strings.Contains(d.view(), "copied") {
		t.Fatalf("y copied while the text is still loading (ran %d)", len(tools.ran))
	}
	f.SQLTexts["q1"] = aws.SQLText{Text: fullText, Status: "AVAILABLE"}
	d.send(press("r"))
	d.settleAll()
	if s := f.Calls("SQLText"); s != 2 || !strings.Contains(plain(d.view()), fullText) {
		t.Fatalf("r made %d SQLText calls in all, want 2, and the text shown:\n%s", s, d.view())
	}
	if e := f.Calls("ExampleSQL"); e != 1 {
		t.Errorf("r looked up the example again (%d calls): it was already known", e)
	}
}

func TestProcessingIsFetchedAgainOnALaterOpen(t *testing.T) {
	f := fakeDetail()
	f.SQLTexts["q1"] = aws.SQLText{Status: "PROCESSING"}
	d := openDetail(t, f, func(*Config) {})
	d.send(press("esc"))
	d.send(press("enter"))
	d.settleAll()
	if s := f.Calls("SQLText"); s != 2 {
		t.Errorf("%d SQLText calls, want 2: a PROCESSING answer isn't kept (AC12)", s)
	}
}

func TestNoExampleInWindowSaysSo(t *testing.T) {
	f := fakeDetail()
	f.Examples = nil
	d := openDetail(t, f, func(*Config) {})
	if !strings.Contains(d.view(), noExampleText) {
		t.Errorf("detail lacks %q:\n%s", noExampleText, d.view())
	}
	if s := f.Calls("SQLText"); s != 0 {
		t.Errorf("%d SQLText calls with no statement to ask about", s)
	}
	// Not kept, like PROCESSING: the window's last minutes may not be in
	// Performance Insights yet, so a later open asks again (AC12).
	d.send(press("esc"))
	d.send(press("enter"))
	d.settleAll()
	if n := f.Calls("ExampleSQL"); n != 2 {
		t.Errorf("%d ExampleSQL calls after reopening, want 2: an empty answer isn't kept", n)
	}
}

func TestTruncatedTextIsMarked(t *testing.T) {
	for _, truncated := range []bool{true, false} {
		f := fakeDetail()
		f.SQLTexts["q1"] = aws.SQLText{Text: fullText, Status: "AVAILABLE_PARTIAL_DATA", Truncated: truncated}
		d := openDetail(t, f, func(*Config) {})
		mark := "[truncated by Performance Insights at 34 bytes]"
		if got := strings.Contains(d.view(), mark); got != truncated {
			t.Errorf("Truncated %v: mark shown = %v, want %v (AC13):\n%s", truncated, got, truncated, d.view())
		}
	}
}

// longText is n numbered lines of SQL.
func longText(n int) string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = "SELECT x AS line_" + strconv.Itoa(i+1)
	}
	return strings.Join(lines, "\n")
}

func TestDetailScrollsLongText(t *testing.T) {
	f := fakeDetail()
	f.SQLTexts["q1"] = aws.SQLText{Text: longText(200), Status: "AVAILABLE"}
	d := openDetail(t, f, func(*Config) {})
	v := d.view()
	if !hasLine(v, "line_1") {
		t.Fatalf("the first line isn't shown:\n%s", v)
	}
	if hasLine(v, "line_150") {
		t.Fatal("line 150 shown without scrolling: the pane should show only what fits")
	}
	d.send(press("down"))
	if hasLine(d.view(), "line_1") {
		t.Error("↓ didn't scroll past line 1")
	}
	for range 60 { // pages of the room under the chart and the detail's groups
		d.send(press("pgdown"))
	}
	if !hasLine(d.view(), "line_200") {
		t.Errorf("paging down didn't reach the last line:\n%s", d.view())
	}
	for range 50 {
		d.send(press("j"))
	}
	if !hasLine(d.view(), "line_200") {
		t.Error("scrolled past the end: the last line left the pane")
	}
	// Bubble Tea may take several keys between frames: ↓ past the end
	// must not pile up, or the next page up would seem to do nothing.
	for range 50 {
		d.send(press("j"))
	}
	d.send(press("pgup"))
	if hasLine(d.view(), "line_200") {
		t.Error("page up after ↓ past the end didn't move: the scroll ran past the last line")
	}
	for range 60 {
		d.send(press("pgup"))
	}
	if !hasLine(d.view(), "line_1") {
		t.Errorf("paging up didn't return to the top:\n%s", d.view())
	}
}

// hasLine reports whether a line of v ends with the word w.
func hasLine(v, w string) bool {
	for _, l := range strings.Split(plain(v), "\n") {
		if strings.HasSuffix(strings.TrimRight(unframe(l), " "), w) {
			return true
		}
	}
	return false
}

func TestHugeTextDrawsOnlyWhatFits(t *testing.T) {
	f := fakeDetail()
	text := strings.Repeat("SELECT 1; ", 500_000) // 5 MB
	f.SQLTexts["q1"] = aws.SQLText{Text: text, Status: "AVAILABLE"}
	d := openDetail(t, f, func(*Config) {})
	assertFits(t, d.view(), 100, 30)
	d.send(press("pgdown"))
	assertFits(t, d.view(), 100, 30)
	// F11: a frame costs the lines in view. One that rewraps the text,
	// or draws every line and trims after, allocates megabytes; so does
	// rewrapping on a size message that doesn't change the width.
	// The chart over the digest's detail costs the same whatever the
	// statement's length, so a short statement's frame is the baseline.
	g := fakeDetail()
	g.SQLTexts["q1"] = aws.SQLText{Text: "SELECT 1;", Status: "AVAILABLE"}
	short := openDetail(t, g, func(*Config) {})
	frame := func(d *driver) uint64 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for range 10 {
			d.send(tea.WindowSizeMsg{Width: 100, Height: 30})
			_ = d.m.render()
		}
		runtime.ReadMemStats(&after)
		return (after.TotalAlloc - before.TotalAlloc) / 10
	}
	base := frame(short)
	if per := frame(d); per > base+uint64(len(text)/50) {
		t.Errorf("a frame allocates %d bytes for a %d-byte statement, %d for a short one: it touches the whole text", per, len(text), base)
	}
}

func BenchmarkDetailFrame5MB(b *testing.B) {
	f := fakeDetail()
	f.SQLTexts["q1"] = aws.SQLText{Text: strings.Repeat("SELECT 1; ", 500_000), Status: "AVAILABLE"}
	d := openDetail(&testing.T{}, f, func(*Config) {})
	b.ReportAllocs()
	for b.Loop() {
		_ = d.m.render()
	}
}

func TestEscFromDetailCancelsItsCalls(t *testing.T) {
	f := fakeDetail()
	d := open(t, f)
	f.Block = make(chan struct{})
	d.send(press("enter"))
	d.send(press("esc"))
	if d.m.screen != screenInstance {
		t.Fatalf("Esc went to %v, want the instance view", d.m.screen)
	}
	d.quiet()
	if c := f.Cancelled(); c != 2 {
		t.Errorf("Cancelled() = %d, want the example lookup and the digest's chart cancelled (AC17)", c)
	}
	// Left in flight: only the instance's chart, unscoped again.
	if _, ok := d.m.fetches[d.m.view.load.id]; len(d.m.fetches) != 1 || !ok {
		t.Errorf("%d calls still in flight after Esc, want the unscoped chart's alone", len(d.m.fetches))
	}
}

func TestCopyReportsEachOutcome(t *testing.T) {
	raw := "SELECT '\x1b[31m' FROM t" // the clipboard gets the text as stored
	tests := []struct {
		name    string
		tools   *copyTools
		want    string
		wantRun bool
		want52  bool
	}{
		{"a local tool copies", &copyTools{found: true}, copiedText, true, false},
		{"over SSH it goes to the terminal", &copyTools{env: map[string]string{"SSH_TTY": "/dev/pts/0"}}, osc52Text, false, true},
		{"Terminal.app can't take it", &copyTools{env: map[string]string{"TERM_PROGRAM": "Apple_Terminal"}}, "Terminal.app", false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := fakeDetail()
			f.SQLTexts["q1"] = aws.SQLText{Text: raw, Status: "AVAILABLE"}
			d := openDetail(t, f, func(c *Config) { c.Copier = tc.tools.copier() })
			d.send(press("y"))
			msgs := d.drain()
			if !strings.Contains(d.view(), tc.want) {
				t.Errorf("after y the detail lacks %q:\n%s", tc.want, d.view())
			}
			if ran := len(tc.tools.ran) == 1 && tc.tools.ran[0] == raw; ran != tc.wantRun {
				t.Errorf("tool runs %q, want a run with the raw text: %v", tc.tools.ran, tc.wantRun)
			}
			got, sent := osc52(msgs)
			if sent != tc.want52 || (sent && got != raw) {
				t.Errorf("OSC 52 sent %v with %q, want %v with the raw text", sent, got, tc.want52)
			}
		})
	}
}

func TestCopyAbandonedByEscSendsNothing(t *testing.T) {
	f := fakeDetail()
	tools := &copyTools{env: map[string]string{"SSH_TTY": "/dev/pts/0"}}
	d := openDetail(t, f, func(c *Config) { c.Copier = tools.copier() })
	d.send(press("y"))
	d.send(press("esc"))
	if _, sent := osc52(d.drain()); sent {
		t.Error("a copy left with Esc still went to the terminal")
	}
	if n := d.m.flash.text; n != "" {
		t.Errorf("the abandoned copy's result still landed: notice %q", n)
	}
}

func TestEscCancelsACopyInProgress(t *testing.T) {
	f := fakeDetail()
	tools := &copyTools{env: map[string]string{}, found: true, stuck: make(chan error, 1)}
	d := openDetail(t, f, func(c *Config) { c.Copier = tools.copier() })
	d.send(press("y"))
	d.send(press("esc"))
	select {
	case err := <-tools.stuck:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("the tool's context ended with %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Esc left the copy tool running: its context was never cancelled")
	}
}

func TestUnknownTextStatusSaysThereIsNone(t *testing.T) {
	f := fakeDetail()
	f.SQLTexts["q1"] = aws.SQLText{Status: "UNAVAILABLE"}
	d := openDetail(t, f, func(*Config) {})
	if !strings.Contains(d.view(), unavailableText) {
		t.Errorf("an UNAVAILABLE answer doesn't say so:\n%s", d.view())
	}
	if !d.m.keys.Refresh.Enabled() {
		t.Error("with no text, r isn't offered to ask again")
	}
}

func TestRefreshIsOfferedOnlyWhileTextIsMissing(t *testing.T) {
	f := fakeDetail()
	d := openDetail(t, f, func(*Config) {})
	if d.m.keys.Refresh.Enabled() || strings.Contains(line(d.view(), "quit"), "refresh") {
		t.Errorf("with the text shown, the detail still offers r:\n%s", d.view())
	}
	calls := f.Calls("SQLText") + f.Calls("ExampleSQL")
	d.send(press("r"))
	d.quiet()
	if n := f.Calls("SQLText") + f.Calls("ExampleSQL"); n != calls {
		t.Errorf("r with the text shown made %d calls", n-calls)
	}
}

func TestDetailTextSanitised(t *testing.T) {
	hostile := "SELECT 1 -- \x1b]52;c;ZXZpbA==\x07\nFROM t WHERE a = '\xff' AND b = '\u202e'\r\n\tAND c = 1"
	f := fakeDetail()
	f.SQLTexts["q1"] = aws.SQLText{Text: hostile, Status: "AVAILABLE"}
	d := openDetail(t, f, func(*Config) {})
	v := d.view()
	for _, bad := range []string{"\x1b]52", "\x07", "\xff", "\u202e", "\r", "\t"} {
		if strings.Contains(v, bad) {
			t.Errorf("detail draws %q raw (F11)", bad)
		}
	}
	for _, want := range []string{`\x1b]52;c;ZXZpbA==\x07`, `\xff`, `\u202e`} {
		if !strings.Contains(v, want) {
			t.Errorf("detail lacks the escaped %q:\n%s", want, v)
		}
	}
	// CRLF line ends and tabs are layout, not hostile: they're drawn as a
	// line break and spaces, never as \x0d or \x09 noise.
	for _, noise := range []string{`\x0d`, `\x09`} {
		if strings.Contains(v, noise) {
			t.Errorf("detail shows %s for plain layout:\n%s", noise, v)
		}
	}
	if !strings.Contains(plain(v), "    AND c = 1") {
		t.Errorf("a tab isn't drawn as spaces:\n%s", v)
	}
	if !hasLine(v, "-- "+`\x1b]52;c;ZXZpbA==\x07`) || line(v, "FROM t") == "" || line(v, "AND c = 1") == "" {
		t.Errorf("the statement's own lines aren't kept as lines:\n%s", v)
	}
}

func TestDetailDenialsNameTheAction(t *testing.T) {
	for method, action := range map[string]string{"ExampleSQL": "pi:DescribeDimensionKeys", "SQLText": "pi:GetDimensionKeyDetails"} {
		f := fakeDetail()
		f.Errs = map[string]error{method: &aws.Error{Kind: aws.KindDenied, Op: action, Action: action}}
		d := openDetail(t, f, func(*Config) {})
		if !strings.Contains(d.view(), "missing permission "+action) {
			t.Errorf("%s denied: detail lacks the action (AC22):\n%s", method, d.view())
		}
	}
}

func TestDetailFitsAt80x24(t *testing.T) {
	f := fakeDetail()
	f.SQLTexts["q1"] = aws.SQLText{Text: longText(100), Status: "AVAILABLE_PARTIAL_DATA", Truncated: true}
	d := openDetail(t, f, func(*Config) {})
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	assertFits(t, d.view(), 80, 24)
	if !strings.Contains(d.view(), "[truncated by Performance Insights") {
		t.Errorf("the truncation mark was cut off at 80×24:\n%s", d.view())
	}
}

func TestDetailRewrapsOnResize(t *testing.T) {
	f := fakeDetail()
	f.SQLTexts["q1"] = aws.SQLText{Text: strings.Repeat("abcdefghij ", 20), Status: "AVAILABLE"}
	d := openDetail(t, f, func(*Config) {})
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	assertFits(t, d.view(), 80, 24)
	if f.Calls("SQLText") != 1 {
		t.Error("a resize fetched the text again (F10)")
	}
}

func TestDetailOffersItsOwnKeys(t *testing.T) {
	d := openDetail(t, fakeDetail(), func(*Config) {})
	foot := line(d.view(), "quit")
	if foot == "" {
		t.Fatalf("no footer:\n%s", d.view())
	}
	for _, want := range []string{"copy", "back"} {
		if !strings.Contains(foot, want) {
			t.Errorf("footer %q lacks %q", foot, want)
		}
	}
	for _, not := range []string{"range", "open"} {
		if strings.Contains(foot, not) {
			t.Errorf("footer %q offers %q, which doesn't act in the detail", foot, not)
		}
	}
	d.send(press("esc"))
	if foot := line(d.view(), "quit"); !strings.Contains(foot, "open") || !strings.Contains(foot, "range") || strings.Contains(foot, "focus") {
		t.Errorf("instance footer %q, want open and range and no focus", foot)
	}
}

// TestSQLNeverReachesAnErrorOrNotice is AC20's unit half: a failure in
// the detail shows the error, never the statement.
func TestCopyNoticeNeverHoldsTheStatement(t *testing.T) {
	f := fakeDetail()
	const sentinel = "SELECT 'cwdi-sentinel-7f3a'"
	f.SQLTexts["q1"] = aws.SQLText{Text: sentinel, Status: "AVAILABLE"}
	tools := &copyTools{env: map[string]string{"TERM_PROGRAM": "Apple_Terminal"}}
	d := openDetail(t, f, func(c *Config) { c.Copier = tools.copier() })
	d.send(press("y"))
	d.drain()
	if n := d.m.flash.text; strings.Contains(n, "sentinel") {
		t.Errorf("the copy notice holds the statement: %q", n)
	}
}

func TestCursorStaysOnItsStatementAcrossARefresh(t *testing.T) {
	f := fakeDetail()
	d := open(t, f)
	d.send(press("j")) // onto s2, the stock update
	// A new slice, as a real call returns: the panel's rows are its own.
	rows := slices.Clone(f.TopResult.Rows)
	rows[1].Total = 9 // s2 is now the heaviest, drawn first
	f.TopResult.Rows = rows
	d.send(press("r"))
	d.settleAll()
	if l := line(d.view(), "›"); !strings.Contains(l, "stock") {
		t.Errorf("cursor line after a refresh = %q, want it still on the stock update", l)
	}
	d.send(press("enter"))
	d.settleAll()
	if q := f.LastExampleQuery(); q.TokenizedID != "s2" {
		t.Errorf("Enter opened %q, want s2: the row under the cursor", q.TokenizedID)
	}
}

func TestAutoRefreshWaitsWhileTheDetailIsOpen(t *testing.T) {
	f := fakeDetail()
	d := openDetail(t, f, func(c *Config) { c.Refresh = time.Hour })
	load, top := f.Calls("Load"), f.Calls("Top")
	for range 3 {
		d.send(refreshTickMsg{gen: d.m.view.gen})
		d.quiet()
	}
	// The view behind the detail isn't shown: refetching it costs calls
	// nobody sees, and its spinner would claim the statement is loading.
	if l, s := f.Calls("Load")-load, f.Calls("Top")-top; l != 0 || s != 0 {
		t.Errorf("ticks with the detail open made %d Load and %d TopSQL calls, want none", l, s)
	}
	// Ticking goes on, so back on the view the next tick refreshes it.
	d.send(press("esc"))
	d.send(refreshTickMsg{gen: d.m.view.gen})
	d.settleAll()
	if l := f.Calls("Load") - load; l != 1 {
		t.Errorf("a tick back on the view made %d Load calls, want 1", l)
	}
}
