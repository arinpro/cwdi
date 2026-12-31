package tui

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// driver plays Bubble Tea's part in tests: it runs commands in goroutines
// and hands their messages back one at a time, so a test decides what the
// model sees and when.
type driver struct {
	t    *testing.T
	m    *Model
	msgs chan tea.Msg
	quit bool
}

// terminalQuery is the message tea.RequestBackgroundColor returns: Bubble
// Tea's program asks the terminal and never hands it to the model.
var terminalQuery = reflect.TypeOf(tea.RequestBackgroundColor())

func drive(t *testing.T, f *awstest.Fake) *driver {
	t.Helper()
	d := &driver{t: t, m: sized(t, testConfig(f)), msgs: make(chan tea.Msg, 64)}
	d.run(d.m.Init())
	return d
}

// run starts cmd; a batch's commands each run on their own.
func (d *driver) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				d.run(c)
			}
		case spinner.TickMsg, clockMsg:
			// The spinner's animation and the clock's repaints aren't
			// under test here; tests send clockMsg themselves.
		default:
			if reflect.TypeOf(msg) == terminalQuery {
				// The program answers it, not the model.
				return
			}
			d.msgs <- msg
		}
	}()
}

// send gives the model msg and runs what it returns.
func (d *driver) send(msg tea.Msg) {
	_, cmd := d.m.Update(msg)
	if cmd != nil {
		if _, ok := msg.(tea.KeyPressMsg); ok && isQuit(cmd) {
			d.quit = true
			return
		}
	}
	d.run(cmd)
}

// typeText presses each character of s.
func (d *driver) typeText(s string) {
	for _, r := range s {
		d.send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// next hands the model the next message a command produced.
func (d *driver) next() tea.Msg {
	d.t.Helper()
	select {
	case msg := <-d.msgs:
		d.send(msg)
		return msg
	case <-time.After(5 * time.Second):
		d.t.Fatal("no message within 5s")
		return nil
	}
}

// settle hands the model messages until the current listing is done.
func (d *driver) settle() {
	d.t.Helper()
	for {
		if done, ok := d.next().(listDoneMsg); ok && done.id == d.m.list.id {
			return
		}
	}
}

func (d *driver) view() string { return d.m.View().Content }

func inst(id, engine string) aws.Instance {
	return aws.Instance{
		ID: id, Engine: engine, Class: "db.r6g.large", Status: "available",
		InsightsMode: "standard", PIEnabled: true,
	}
}

// rowsInOrder returns the indexes in view of each id, failing when one is
// missing.
func rowsInOrder(t *testing.T, view string, ids ...string) []int {
	t.Helper()
	at := make([]int, len(ids))
	for i, id := range ids {
		at[i] = strings.Index(view, " "+id+" ")
		if at[i] < 0 {
			t.Fatalf("view lacks row %q:\n%s", id, view)
		}
	}
	return at
}

// line returns the view's line holding s.
func line(view, s string) string {
	for l := range strings.SplitSeq(plain(view), "\n") { // text split by colour still matches
		if strings.Contains(l, s) {
			return unframe(l)
		}
	}
	return ""
}

// unframe is a panel's line without its box's side borders and the
// space of padding inside them: the row as the panel drew it. The list's
// box has no padding, so its rows keep their marker column.
func unframe(l string) string {
	inner, ok := strings.CutPrefix(l, "│")
	if !ok {
		return l
	}
	// The right border, or a scrollbar's thumb in it.
	inner = strings.TrimSuffix(strings.TrimSuffix(inner, "│"), "┃")
	if strings.HasPrefix(inner, " ") && strings.HasSuffix(inner, " ") {
		inner = inner[1 : len(inner)-1]
	}
	return inner
}

func TestListSortedByIdentifierWithAllColumns(t *testing.T) {
	aurora := inst("orders-2", "aurora-postgresql")
	aurora.Cluster, aurora.InsightsMode, aurora.Class = "orders", "advanced", "db.r7g.xlarge"
	f := &awstest.Fake{Pages: [][]aws.Instance{{inst("users-1", "mysql"), aurora}, {inst("billing", "postgres")}}}
	d := drive(t, f)
	// settle first: the listing's call can end before the UI has taken its
	// last message, so settleAll alone may stop before the roles call that
	// message starts.
	d.settle()
	d.settleAll()

	v := d.view()
	at := rowsInOrder(t, v, "billing", "orders-2", "users-1")
	if at[0] > at[1] || at[1] > at[2] {
		t.Errorf("rows aren't sorted by identifier:\n%s", v)
	}
	row := line(v, "orders-2")
	for _, want := range []string{"aurora-postgresql", "db.r7g.xlarge", "available", "on", "advanced", "orders"} {
		if !strings.Contains(row, want) {
			t.Errorf("row %q lacks %q", row, want)
		}
	}
	for _, col := range []string{"IDENTIFIER", "ENGINE", "CLASS", "STATUS", "PI", "MODE", "CLUSTER"} {
		if !strings.Contains(v, col) {
			t.Errorf("view lacks column %q:\n%s", col, v)
		}
	}
	if strings.Contains(v, "loading") || strings.Contains(v, d.m.spinner.View()) {
		t.Errorf("view after the listing ended still shows it loading:\n%s", v)
	}
}

func TestListFitsTheTerminalWidth(t *testing.T) {
	long := inst(strings.Repeat("very-long-identifier-", 4), "aurora-postgresql")
	long.Cluster = strings.Repeat("cluster-", 6)
	long.Class, long.Status = "db.r6gd.16xlarge", "inaccessible-encryption-credentials-recoverable"
	long.InsightsMode, long.PIEnabled = "advanced", false
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{long, inst("short", "mysql")}}})
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	d.settle()
	for l := range strings.SplitSeq(d.view(), "\n") {
		if w := lipgloss.Width(l); w > 80 {
			t.Errorf("line is %d cells wide in an 80-cell terminal:\n%s", w, l)
		}
	}
	if row := line(d.view(), "very-long"); !strings.Contains(row, "…") {
		t.Errorf("long identifier row = %q, want it truncated with …", row)
	}
}

func TestListMarksInstancesWithPIOff(t *testing.T) {
	off := inst("legacy", "mysql")
	off.PIEnabled = false
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{off, inst("modern", "mysql")}}})
	d.settle()
	if row := line(d.view(), "legacy"); !strings.Contains(row, "PI off") {
		t.Errorf("row for an instance with PI off = %q, want it marked \"PI off\" (AC21)", row)
	}
	if row := line(d.view(), "modern"); strings.Contains(row, "PI off") {
		t.Errorf("row for an instance with PI on = %q, want no \"PI off\"", row)
	}
}

func TestFilterTakesEveryPrintableKey(t *testing.T) {
	f := &awstest.Fake{Pages: [][]aws.Instance{{inst("mysql-qa-replica", "mysql"), inst("pg-prod", "postgres")}}}
	d := drive(t, f)
	d.settle()

	listing := d.m.list.id
	d.send(press("/"))
	d.typeText("mysql-qa-replica") // holds q and r, which quit and refresh outside the filter
	if d.m.list.id != listing {
		t.Error("typing in the filter started a new listing")
	}
	if d.quit {
		t.Fatal("typing in the filter quit cwdi")
	}
	if n := f.Calls("List"); n != 1 {
		t.Errorf("typing in the filter made %d List calls, want 1 (no refetch)", n)
	}
	v := d.view()
	if !strings.Contains(v, "mysql-qa-replica") || strings.Contains(v, "pg-prod") {
		t.Errorf("filtered view =\n%s\nwant only mysql-qa-replica", v)
	}
	d.typeText("?jk")
	if v := d.view(); d.m.showHelp || !strings.Contains(v, "/mysql-qa-replica?jk") {
		t.Errorf("? j k while filtering =\n%s\nwant them typed into the filter, not acted on", v)
	}
}

func TestFilterEscClearsAndEnterKeeps(t *testing.T) {
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{inst("alpha", "mysql"), inst("beta", "mysql")}}})
	d.settle()

	d.send(press("/"))
	d.typeText("alp")
	d.send(tea.KeyPressMsg{Code: tea.KeyEnter})
	if v := d.view(); strings.Contains(v, "beta") {
		t.Errorf("after Enter the filter should stay:\n%s", v)
	}
	d.send(press("j")) // back on the list, keys act again
	if d.quit {
		t.Fatal("j after leaving the filter quit")
	}

	d.send(press("/"))
	d.typeText("x")
	d.send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	d.send(press("esc"))
	if v := d.view(); !strings.Contains(v, "alpha") || !strings.Contains(v, "beta") {
		t.Errorf("after Esc the filter should be cleared:\n%s", v)
	}
}

func TestCtrlCQuitsWhileFiltering(t *testing.T) {
	d := drive(t, &awstest.Fake{})
	d.settle()
	d.send(press("/"))
	d.send(press("ctrl+c"))
	if !d.quit {
		t.Error("Ctrl-C while filtering didn't quit")
	}
}

func TestFirstPageIsUsableBeforeListingFinishes(t *testing.T) {
	f := &awstest.Fake{Pages: [][]aws.Instance{{inst("a-1", "mysql"), inst("a-2", "mysql")}, {inst("b-1", "mysql")}}}
	d := drive(t, f)
	if _, ok := d.next().(pageMsg); !ok {
		t.Fatal("first message isn't a page")
	}
	// The second page waits on its hand-over until the test reads it, so
	// the listing is still in flight here.
	v := d.view()
	rowsInOrder(t, v, "a-1", "a-2")
	if strings.Contains(v, "b-1") || !strings.Contains(v, d.m.spinner.View()) {
		t.Errorf("view after the first page =\n%s\nwant its rows and the spinner, without page 2", v)
	}
	d.send(press("j"))
	if row := line(d.view(), "a-2"); !strings.HasPrefix(row, "›") {
		t.Errorf("after j the cursor isn't on a-2:\n%s", d.view())
	}
	d.settle()
	rowsInOrder(t, d.view(), "a-1", "a-2", "b-1")
}

func TestNavigationAndQWorkWhileListingIsInFlight(t *testing.T) {
	f := &awstest.Fake{Pages: [][]aws.Instance{{inst("a-1", "mysql"), inst("a-2", "mysql")}, {inst("b-1", "mysql")}}}
	d := drive(t, f)
	old := d.m.list.id
	d.next() // page 1; page 2 waits on its hand-over, so the call is in flight
	d.send(press("j"))
	if row := line(d.view(), "a-2"); !strings.HasPrefix(row, "›") {
		t.Errorf("j while listing didn't move the cursor (AC16):\n%s", d.view())
	}
	d.send(press("q"))
	if !d.quit {
		t.Fatal("q while listing didn't quit (AC16)")
	}
	for { // and the call ends
		if done, ok := d.next().(fetchDoneMsg); ok && done.id == old {
			return
		}
	}
}

func TestKeysWorkWhileListingIsBlocked(t *testing.T) {
	f := &awstest.Fake{Block: make(chan struct{})}
	defer close(f.Block)
	d := drive(t, f)
	waitFor(t, func() bool { return f.Calls("List") == 1 })

	if v := d.view(); !strings.Contains(v, d.m.spinner.View()) || !strings.Contains(v, "loading") {
		t.Errorf("view while listing =\n%s\nwant the spinner and \"loading\" (AC16)", v)
	}
	d.send(press("j"))
	d.send(press("?"))
	if l := line(d.view(), "esc"); !strings.Contains(l, "cancel") || d.m.keys.Back.Help().Desc != "cancel" {
		t.Errorf("? while listing: help line %q, want esc and cancel on it", l)
	}
	d.send(press("?"))
	d.send(press("/"))
	d.typeText("db")
	if v := d.view(); !strings.Contains(v, "/db") {
		t.Errorf("typing while listing =\n%s\nwant the filter /db", v)
	}
	d.send(press("ctrl+c"))
	if !d.quit {
		t.Fatal("Ctrl-C while listing didn't quit")
	}
	waitFor(t, func() bool { return f.Cancelled() == 1 })
}

func TestEscCancelsInFlightListing(t *testing.T) {
	f := &awstest.Fake{Block: make(chan struct{})}
	defer close(f.Block)
	d := drive(t, f)
	waitFor(t, func() bool { return f.Calls("List") == 1 })

	d.send(press("esc"))
	if d.quit {
		t.Fatal("Esc quit, want it to cancel the listing")
	}
	waitFor(t, func() bool { return f.Cancelled() == 1 }) // AC17
	if v := d.view(); !strings.Contains(v, "listing cancelled") || strings.Contains(v, d.m.spinner.View()) {
		t.Errorf("view after Esc =\n%s\nwant \"listing cancelled\" and no spinner", v)
	}
}

func TestRefreshCancelsOldListingAndDropsItsPages(t *testing.T) {
	f := &awstest.Fake{Block: make(chan struct{})}
	d := drive(t, f)
	waitFor(t, func() bool { return f.Calls("List") == 1 })
	old := d.m.list.id

	d.send(press("r"))
	waitFor(t, func() bool { return f.Cancelled() == 1 && f.Calls("List") == 2 })
	f.Pages = nil // set before Block opens; the fake reads it only then
	close(f.Block)
	d.settle()

	d.send(pageMsg{id: old, rows: []aws.Instance{inst("stale", "mysql")}})
	if v := d.view(); strings.Contains(v, "stale") {
		t.Errorf("a page from the cancelled listing was drawn:\n%s", v)
	}
}

func TestRefreshKeepsNothingFromTheLastListing(t *testing.T) {
	f := &awstest.Fake{Pages: [][]aws.Instance{{inst("gone", "mysql")}}}
	d := drive(t, f)
	d.settle()
	f.Pages = [][]aws.Instance{{inst("new", "mysql")}} // safe: no listing in flight
	d.send(press("r"))
	d.settle()
	if v := d.view(); strings.Contains(v, "gone") || !strings.Contains(v, "new") {
		t.Errorf("view after refresh =\n%s\nwant only the new listing", v)
	}
}

func TestEmptyRegionNamesRegionAndProfile(t *testing.T) {
	d := drive(t, &awstest.Fake{})
	d.settle()
	if v := d.view(); !strings.Contains(v, "no RDS/Aurora instances in eu-west-1 (profile dev)") {
		t.Errorf("empty listing view =\n%s\nwant the F8 message", v)
	}
}

func TestHiddenEngineCountInFooter(t *testing.T) {
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{inst("a", "mysql")}}, Skipped: 2})
	d.settle()
	if v := d.view(); !strings.Contains(v, "2 instances of other engines hidden") {
		t.Errorf("view =\n%s\nwant the hidden-engine count (AC3)", v)
	}
}

func TestEnterOpensInstanceViewAndEscReturns(t *testing.T) {
	f := &awstest.Fake{Pages: [][]aws.Instance{{inst("alpha", "mysql"), inst("beta", "mysql"), inst("bravo", "mysql")}}}
	d := drive(t, f)
	d.settle()
	d.send(press("/"))
	d.typeText("b")
	d.send(tea.KeyPressMsg{Code: tea.KeyEnter})
	d.send(press("j"))
	d.send(tea.KeyPressMsg{Code: tea.KeyEnter})

	v := d.view()
	if !strings.Contains(v, "bravo") || strings.Contains(v, "beta") || !strings.Contains(plain(v), tabPanelTitle) {
		t.Errorf("instance view =\n%s\nwant bravo's view (AC5)", v)
	}
	d.send(press("esc"))
	v = d.view()
	if row := line(v, "bravo"); !strings.HasPrefix(row, "›") || strings.Contains(v, "alpha") {
		t.Errorf("back on the list =\n%s\nwant the cursor on bravo and the filter kept", v)
	}
	if n := f.Calls("List"); n != 1 {
		t.Errorf("opening and leaving made %d List calls, want 1", n)
	}
}

func TestListErrorShowsSanitisedMessageAndRetryHint(t *testing.T) {
	f := &awstest.Fake{Errs: map[string]error{"List": errors.New("denied\x1b[2J")}}
	d := drive(t, f)
	d.settle()
	v := d.view()
	if strings.Contains(v, "\x1b[2J") || !strings.Contains(v, `denied\x1b[2J`) || !strings.Contains(v, "press r to retry") {
		t.Errorf("error view =\n%q\nwant the error escaped and a retry hint", v)
	}
}

func TestInstanceStringsFromAWSAreSanitised(t *testing.T) {
	evil := inst("evil\x1b]52;c;eA==\x07", "mysql")
	evil.Class, evil.Cluster, evil.Status = "db\x1b[2J", "c\u202e", "up\a"
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{evil}}})
	d.settle()
	for _, v := range []string{d.view(), func() string { d.send(tea.KeyPressMsg{Code: tea.KeyEnter}); return d.view() }()} {
		for _, raw := range []string{"\x1b]52", "\x1b[2J", "\u202e", "\a"} {
			if strings.Contains(v, raw) {
				t.Errorf("view passed %q through:\n%q", raw, v)
			}
		}
	}
}

func TestCancelledListingEndsWithPagesUnsent(t *testing.T) {
	for _, k := range []string{"esc", "r"} {
		t.Run(k, func(t *testing.T) {
			pages := [][]aws.Instance{{inst("a", "mysql")}, {inst("b", "mysql")}, {inst("c", "mysql")}}
			d := drive(t, &awstest.Fake{Pages: pages})
			old := d.m.list.id
			if _, ok := d.next().(pageMsg); !ok {
				t.Fatal("first message isn't a page")
			}
			// Page 2 is now waiting to be handed over; cancelling must end
			// the call rather than leave it blocked on the hand-over.
			d.send(press(k))
			for {
				if done, ok := d.next().(fetchDoneMsg); ok && done.id == old {
					return
				}
			}
		})
	}
}

func TestCursorStaysOnItsInstanceAsPagesArrive(t *testing.T) {
	f := &awstest.Fake{Pages: [][]aws.Instance{
		{inst("m-1", "mysql"), inst("m-2", "mysql"), inst("m-3", "mysql")},
		{inst("a-1", "mysql"), inst("a-2", "mysql")},
	}}
	d := drive(t, f)
	d.next() // page 1
	d.send(press("j"))
	d.send(press("j"))
	d.settle() // page 2 sorts in above the cursor
	if row := line(d.view(), "m-3"); !strings.HasPrefix(row, "›") {
		t.Errorf("cursor left m-3 when page 2 arrived:\n%s", d.view())
	}
}

func TestFailedListingKeepsLoadedRowsAndShowsError(t *testing.T) {
	f := &awstest.Fake{Block: make(chan struct{})}
	defer close(f.Block)
	d := drive(t, f)
	id := d.m.list.id
	ended := make(chan tea.Msg)
	close(ended)
	d.send(pageMsg{id: id, rows: []aws.Instance{inst("kept", "mysql")}, ch: ended})
	d.send(listDoneMsg{id: id, err: errors.New("throttled by AWS")})
	v := d.view()
	if !strings.Contains(v, "kept") || !strings.Contains(v, "throttled by AWS") || !strings.Contains(v, "press r to retry") {
		t.Errorf("view after a listing failed partway =\n%s\nwant its rows and the error with a retry hint", v)
	}
}

func TestViewFitsTheTerminalHeightWithHelpOpen(t *testing.T) {
	many := make([]aws.Instance, 0, 60)
	for i := range 60 {
		many = append(many, inst(fmt.Sprintf("db-%02d", i), "mysql"))
	}
	c := testConfig(&awstest.Fake{Pages: [][]aws.Instance{many}})
	c.Endpoint = "https://127.0.0.1:9297" // a two-line header
	d := &driver{t: t, m: New(c), msgs: make(chan tea.Msg, 64)}
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	d.run(d.m.Init())
	d.settle()
	for _, help := range []bool{false, true} {
		if help {
			d.send(press("?"))
		}
		if n := strings.Count(d.view(), "\n") + 1; n > 24 {
			t.Errorf("help %v: view is %d lines in a 24-line terminal:\n%s", help, n, d.view())
		}
		if !strings.Contains(d.view(), "› db-00") {
			t.Errorf("help %v: the cursor's row isn't drawn:\n%s", help, d.view())
		}
	}
}

func TestEscInTheFilterOnlyLeavesIt(t *testing.T) {
	f := &awstest.Fake{Block: make(chan struct{})}
	defer close(f.Block)
	d := drive(t, f)
	waitFor(t, func() bool { return f.Calls("List") == 1 })
	d.send(press("/"))
	d.typeText("prod")
	d.send(press("esc")) // backs out of the filter (AC2) ...
	if !d.m.list.loading || d.m.list.filtering || d.m.list.filter != "" {
		t.Fatalf("after esc in the filter: loading %v, filtering %v, filter %q; want the listing going and the filter cleared",
			d.m.list.loading, d.m.list.filtering, d.m.list.filter)
	}
	d.send(press("esc"))                                  // ... and the next esc cancels
	waitFor(t, func() bool { return f.Cancelled() == 1 }) // AC17
}

func TestPasteGoesIntoTheFilter(t *testing.T) {
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{inst("mysql-qa-replica", "mysql"), inst("pg", "postgres")}}})
	d.settle()
	d.send(press("/"))
	d.send(tea.PasteMsg{Content: "mysql-qa\n"})
	if d.m.list.filter != "mysql-qa" {
		t.Errorf("filter after pasting %q = %q, want the newline dropped", "mysql-qa\n", d.m.list.filter)
	}
	if v := d.view(); strings.Contains(v, "pg ") || line(v, "mysql-qa-replica") == "" {
		t.Errorf("view after pasting into the filter =\n%s\nwant only mysql-qa-replica", v)
	}
}

func TestInstanceScreenHelpOffersOnlyItsKeys(t *testing.T) {
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{inst("a", "mysql")}}})
	d.settle()
	d.send(tea.KeyPressMsg{Code: tea.KeyEnter})
	d.send(press("down")) // to the rows, from the Top SQL tab (T29)
	for _, help := range []bool{false, true} {
		if help {
			d.send(press("?"))
		}
		v := d.view()
		// / filters top SQL here (as it filters instances on the list).
		if !strings.Contains(plain(v), "filter") || !strings.Contains(plain(v), "sort") {
			t.Errorf("help %v on the instance screen lacks top SQL's filter or sort:\n%s", help, v)
		}
		// Enter opens the statement under the top-SQL cursor (AC12); Tab
		// has nothing to move between.
		if !strings.Contains(v, "open") || strings.Contains(v, "focus") {
			t.Errorf("help %v on the instance screen lacks open or offers focus:\n%s", help, v)
		}
		// r refreshes the view too (AC15), and t picks its range (B16).
		if !strings.Contains(v, "refresh") || !strings.Contains(v, "range") {
			t.Errorf("help %v on the instance screen lacks refresh or range:\n%s", help, v)
		}
		if strings.Contains(v, "cancel") {
			t.Errorf("help %v on the instance screen offers the list's esc:\n%s", help, v)
		}
		if !strings.Contains(v, "esc") {
			t.Errorf("help %v on the instance screen doesn't offer esc, its way back:\n%s", help, v)
		}
	}
}

func TestLongListingErrorKeepsRetryHintOnScreen(t *testing.T) {
	cause := "rds:DescribeDBInstances: operation error RDS: DescribeDBInstances, exceeded maximum number of attempts, 3, https response error StatusCode: 0, RequestID: , dial tcp 127.0.0.1:1: connect: connection refused"
	fits := func(t *testing.T, v string) {
		t.Helper()
		if !strings.Contains(v, "press r to retry") {
			t.Errorf("view lacks the retry hint:\n%s", v)
		}
		if n := strings.Count(v, "\n") + 1; n > 24 {
			t.Errorf("view is %d lines in a 24-line terminal:\n%s", n, v)
		}
		for l := range strings.SplitSeq(v, "\n") {
			if w := lipgloss.Width(l); w > 80 {
				t.Errorf("line is %d cells wide in an 80-cell terminal:\n%s", w, l)
			}
		}
	}
	t.Run("before any rows", func(t *testing.T) {
		d := drive(t, &awstest.Fake{Errs: map[string]error{"List": errors.New(cause)}})
		d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
		d.settle()
		fits(t, d.view())
		if !strings.Contains(strings.ReplaceAll(d.view(), "\n", " "), "connection refused") {
			t.Errorf("view lacks the error's cause:\n%s", d.view())
		}
	})
	t.Run("after some rows", func(t *testing.T) {
		f := &awstest.Fake{Block: make(chan struct{})}
		defer close(f.Block)
		d := drive(t, f)
		d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
		many := make([]aws.Instance, 0, 40)
		for i := range 40 {
			many = append(many, inst(fmt.Sprintf("db-%02d", i), "mysql"))
		}
		ended := make(chan tea.Msg)
		close(ended)
		id := d.m.list.id
		d.send(pageMsg{id: id, rows: many, ch: ended})
		d.send(listDoneMsg{id: id, err: errors.New(cause)})
		fits(t, d.view())
	})
}

func TestStatusLineFitsAndKeepsWhatToDo(t *testing.T) {
	fits := func(t *testing.T, v, want string) {
		t.Helper()
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q:\n%s", want, v)
		}
		if n := strings.Count(v, "\n") + 1; n > 24 {
			t.Errorf("view is %d lines in a 24-line terminal:\n%s", n, v)
		}
		for l := range strings.SplitSeq(v, "\n") {
			if w := lipgloss.Width(l); w > 80 {
				t.Errorf("line is %d cells wide in an 80-cell terminal:\n%s", w, l)
			}
		}
	}
	twelve := make([]aws.Instance, 0, 12)
	for i := range 12 {
		twelve = append(twelve, inst(fmt.Sprintf("db-%02d", i), "mysql"))
	}
	t.Run("failed partway with engines hidden", func(t *testing.T) {
		f := &awstest.Fake{Block: make(chan struct{})}
		defer close(f.Block)
		d := drive(t, f)
		d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
		ended := make(chan tea.Msg)
		close(ended)
		id := d.m.list.id
		d.send(pageMsg{id: id, rows: twelve, ch: ended})
		d.send(listDoneMsg{id: id, skipped: 3, err: errors.New("throttled")})
		fits(t, d.view(), "press r to retry")
	})
	t.Run("long filter while loading", func(t *testing.T) {
		f := &awstest.Fake{Block: make(chan struct{})}
		defer close(f.Block)
		d := drive(t, f)
		d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
		ended := make(chan tea.Msg)
		close(ended)
		d.send(pageMsg{id: d.m.list.id, rows: twelve, ch: ended})
		d.send(press("/"))
		d.typeText(strings.Repeat("x", 90) + "tail")
		fits(t, d.view(), "tail▏") // what was just typed stays in view
		if status := line(d.view(), "tail▏"); !strings.Contains(status, "/…") || !strings.Contains(status, "of 12 instances") {
			t.Errorf("status line = %q, want the cut filter marked /… and the count kept", status)
		}
	})
	t.Run("empty region with a long profile", func(t *testing.T) {
		c := testConfig(&awstest.Fake{})
		c.Profile = strings.Repeat("profile-", 15)
		c.Endpoint = "https://" + strings.Repeat("host.", 20) + "example"
		d := &driver{t: t, m: New(c), msgs: make(chan tea.Msg, 64)}
		d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
		d.run(d.m.Init())
		d.settle()
		fits(t, d.view(), "no RDS/Aurora instances in eu-west-1")
		if head := strings.SplitN(d.view(), "\n", 2)[0]; !strings.Contains(plain(head), "last 1h") {
			t.Errorf("a long profile pushed the window out of the header:\n%s", head)
		}
	})
}

func TestNarrowListKeepsIdentifiersApart(t *testing.T) {
	rows := make([]aws.Instance, 0, 2)
	for _, n := range []string{"1", "2"} {
		i := inst("prod-orders-aurora-postgresql-cluster-reader-instance-"+n, "aurora-postgresql")
		i.Class, i.Status = "db.r6g.12xlarge", "configuring-enhanced-monitoring"
		i.Cluster = "prod-orders-aurora-postgresql-cluster"
		rows = append(rows, i)
	}
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{rows}})
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	d.settle()
	for _, n := range []string{"1", "2"} {
		if line(d.view(), "instance-"+n+" ") == "" {
			t.Errorf("no row shows the end of identifier …instance-%s at 80 columns:\n%s", n, d.view())
		}
	}
}

func TestFooterCountsOneInSingular(t *testing.T) {
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{inst("a", "mysql")}}, Skipped: 1})
	d.settle()
	v := d.view()
	for _, want := range []string{"1 of 1 instance ·", "1 instance of another engine hidden"} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q:\n%s", want, v)
		}
	}
}

func TestListKeysWorkAgainAfterReturning(t *testing.T) {
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{inst("alpha", "mysql"), inst("beta", "mysql")}}})
	d.settle()
	d.send(tea.KeyPressMsg{Code: tea.KeyEnter})
	d.send(press("esc"))
	d.send(press("j"))
	if row := line(d.view(), "beta"); !strings.HasPrefix(row, "›") {
		t.Errorf("j after returning from the instance view didn't move the cursor:\n%s", d.view())
	}
	if !strings.Contains(d.view(), "filter") {
		t.Errorf("the list's footer lost its keys after returning:\n%s", d.view())
	}
}

func TestHeaderFitsWithALongRegion(t *testing.T) {
	c := testConfig(&awstest.Fake{})
	c.Region = strings.Repeat("region-", 15) // from a config file, not checked by cwdi
	d := &driver{t: t, m: New(c), msgs: make(chan tea.Msg, 64)}
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	head := strings.SplitN(d.view(), "\n", 2)[0]
	if w := lipgloss.Width(head); w > 80 {
		t.Errorf("header is %d cells wide in an 80-cell terminal:\n%s", w, head)
	}
}

// Esc on the list cancels a listing in flight, else clears a kept
// filter; with neither it does nothing, so the key bar doesn't offer it.
func TestListEscShowsOnlyWhenItDoesSomething(t *testing.T) {
	f := &awstest.Fake{Block: make(chan struct{}), Pages: [][]aws.Instance{{viewInst()}}}
	d := drive(t, f)
	d.resize(120, 30)
	waitFor(t, func() bool { return f.Calls("List") == 1 })
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc cancel") {
		t.Errorf("key bar %q while listing, want esc cancel", bar)
	}
	close(f.Block)
	d.settleAll()
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "esc") {
		t.Errorf("key bar %q with the list loaded and no filter, want no esc: it would do nothing", bar)
	}
	d.send(press("/"))
	d.typeText("db")
	d.send(press("enter"))
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc clear") {
		t.Errorf("key bar %q with a kept filter, want esc clear", bar)
	}
	d.send(press("esc"))
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "esc") || d.m.list.filter != "" {
		t.Errorf("key bar %q, filter %q after esc, want the filter cleared and esc gone", bar, d.m.list.filter)
	}
}

// The roles call goes on in the background after a listing, and Esc
// doesn't cancel it: alone in flight, it doesn't make Esc "cancel".
func TestRolesCallAloneDoesNotOfferEscCancel(t *testing.T) {
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{viewInst()}}})
	d.resize(120, 30)
	d.settleAll()
	d.m.roles.id = 9999
	d.m.fetches[9999] = func() {}
	d.m.syncKeys()
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "esc") {
		t.Errorf("key bar %q with only the roles call in flight, want no esc", bar)
	}
	d.m.fetches[9998] = func() {} // another call: Esc would cancel it
	d.m.syncKeys()
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc cancel") {
		t.Errorf("key bar %q with a listing call in flight too, want esc cancel", bar)
	}
}
