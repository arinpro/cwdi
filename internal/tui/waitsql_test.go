package tui

import (
	"strings"
	"testing"

	"github.com/arinpro/cwdi/internal/aws"
)

// sqlRows are the Top SQL panel's statement rows as drawn, from under
// its column headings to the first blank line, where the box's padding
// below the last statement starts.
func sqlRows(d *driver) []string {
	lines := strings.Split(plain(d.view()), "\n")
	var out []string
	in := false
	for _, l := range lines {
		switch {
		case strings.Contains(l, "STATEMENT"):
			in = true
		case in && (strings.HasPrefix(l, "╰") || strings.TrimSpace(unframe(l)) == ""):
			return out
		case in:
			out = append(out, unframe(l))
		}
	}
	return out
}

// waitSQL is top SQL whose rows each sort differently by wait: s1 is
// mostly CPU, s2 all IO, s3 partly outside the named waits.
func waitSQL() aws.Top {
	return aws.Top{
		Partitions: []string{"CPU", "IO:DataFileRead"},
		Rows: []aws.Row{
			{ID: "s1", Text: "SELECT * FROM orders WHERE id = ?", Total: 3, BySlice: []float64{2.9, 0.1}},
			{ID: "s2", Text: "UPDATE stock SET n = n - ?", Total: 1, BySlice: []float64{0, 1}},
			{ID: "s3", Text: "DELETE FROM carts WHERE age > ?", Total: 2, BySlice: []float64{0.5, 0.5}},
		},
	}
}

func openWaitSQL(t *testing.T) *driver {
	t.Helper()
	f := fakeWith(viewInst())
	f.TopResult = waitSQL()
	d := open(t, f)
	d.resize(120, 40)
	return d
}

func TestOneWaitListsOnlyStatementsWithLoadInIt(t *testing.T) {
	d := openWaitSQL(t)
	presses(d, "w", 2) // IO:DataFileRead: s1, s2 and s3 all have some
	if n := len(sqlRows(d)); n != 3 {
		t.Fatalf("IO:DataFileRead: %d rows, want 3", n)
	}
	presses(d, "W", 1) // CPU: s2 has none
	rows := strings.Join(sqlRows(d), "\n")
	if strings.Contains(rows, "UPDATE stock") || !strings.Contains(rows, "SELECT * FROM orders") {
		t.Errorf("CPU's rows:\n%s\nwant s1 and s3, not s2, which has no CPU load", rows)
	}
	if l := aboutLine(d.view()); !strings.Contains(l, "following wait CPU") || !strings.Contains(l, "2 statements") {
		t.Errorf("the panel's first line %q, want it to name CPU and count 2 statements (R2 D3)", l)
	}
}

func TestOneWaitShowsThatWaitsPartAsLoad(t *testing.T) {
	d := openWaitSQL(t)
	d.send(press("w")) // CPU
	if r := sqlRows(d); len(r) == 0 || !strings.HasPrefix(strings.TrimLeft(r[0], " ›"), "2.90") {
		t.Errorf("CPU's first row %q, want s1's CPU part, 2.90", r)
	}
}

func TestOneWaitSortsByThatWaitsPart(t *testing.T) {
	d := openWaitSQL(t)
	presses(d, "w", 2) // IO:DataFileRead: s2 1, s3 0.5, s1 0.1
	r := sqlRows(d)
	if len(r) != 3 || !strings.Contains(r[0], "UPDATE stock") || !strings.Contains(r[2], "SELECT * FROM orders") {
		t.Errorf("IO:DataFileRead's rows %q, want s2, s3, s1: heaviest in that wait first", r)
	}
}

func TestOtherFiltersToLoadOutsideTheNamedWaits(t *testing.T) {
	f := fakeWith(viewInst())
	sql := waitSQL()
	sql.Rows[2].Total = 2.5 // 1.5 of s3's load is in no named wait
	f.TopResult = sql
	d := open(t, f)
	d.resize(120, 40)
	presses(d, "w", 3) // other
	r := sqlRows(d)
	if len(r) != 1 || !strings.Contains(r[0], "DELETE FROM carts") || !strings.HasPrefix(strings.TrimLeft(r[0], " ›"), "1.50") {
		t.Errorf("other's rows %q, want s3 alone with 1.50", r)
	}
}

func TestAWaitTopSQLDoesntNameShowsNoStatements(t *testing.T) {
	f := fakeWith(viewInst())
	l := someLoad()
	l.BySlice = append(l.BySlice, aws.Series{Name: "LWLock:BufferContent", Points: pts(0.1, 0.1, 0.1, 0.1)})
	f.LoadResult = l
	f.TopResult = waitSQL()
	d := open(t, f)
	d.resize(120, 40)
	presses(d, "w", 3) // LWLock:BufferContent, which top SQL doesn't name
	// Statements may have load in it that top SQL's split doesn't show:
	// it says it can't tell, not that there's none.
	v := plain(d.view())
	if !strings.Contains(v, "top SQL doesn't split out LWLock:BufferContent") || strings.Contains(v, "no statement has load") {
		t.Errorf("view lacks why the wait lists nothing:\n%s", v)
	}
}

// A wait top SQL splits out but no statement has load in says so.
func TestASplitWaitWithNoLoadSaysNoStatement(t *testing.T) {
	f := fakeWith(viewInst())
	sql := waitSQL()
	for k := range sql.Rows {
		sql.Rows[k].BySlice[1] = 0 // no load in IO:DataFileRead
	}
	f.TopResult = sql
	d := open(t, f)
	d.resize(120, 40)
	presses(d, "w", 2)
	if !strings.Contains(plain(d.view()), "no statement has load in IO:DataFileRead · w/W for all waits") {
		t.Errorf("view lacks the empty message:\n%s", plain(d.view()))
	}
}

func TestTextFilterAppliesOnTopOfTheWait(t *testing.T) {
	d := openWaitSQL(t)
	presses(d, "w", 2) // IO:DataFileRead: all three
	d.send(press("/"))
	d.typeText("stock")
	d.send(press("enter"))
	if r := sqlRows(d); len(r) != 1 || !strings.Contains(r[0], "UPDATE stock") {
		t.Errorf("IO:DataFileRead filtered by stock: rows %q, want s2 alone", r)
	}
	d.send(press("esc")) // all waits again (ADR 0018, amended)
	d.send(press("esc")) // clears the kept filter
	presses(d, "w", 1)   // CPU: s1 and s3
	d.send(press("/"))
	d.typeText("e")
	d.send(press("enter"))
	if l := aboutLine(d.view()); !strings.Contains(l, "of 2") {
		t.Errorf("the panel's first line %q, want the filter counted out of CPU's 2 statements", l)
	}
}

func TestBackToAllRestoresTheList(t *testing.T) {
	d := openWaitSQL(t)
	d.send(press("w"))
	d.send(press("W"))
	r := sqlRows(d)
	if len(r) != 3 || !strings.HasPrefix(strings.TrimLeft(r[0], " ›"), "3.00") {
		t.Errorf("back to all: rows %q, want all three, s1 first with 3.00", r)
	}
	if l := aboutLine(d.view()); !strings.Contains(l, "load in AAS") || strings.Contains(l, "CPU") || strings.Contains(l, "following") {
		t.Errorf("the panel's first line %q back on all waits, want no wait named", l)
	}
}

func TestDetailFromAFilteredRowShowsTheWholeStatement(t *testing.T) {
	f := fakeDetail()
	d := open(t, f)
	d.resize(120, 40)
	d.send(press("w")) // CPU: s1, with 2 of its 3
	d.send(press("enter"))
	d.settleAll()
	if !strings.Contains(d.view(), "3.00 AAS") {
		t.Errorf("detail of s1 opened under CPU, want its whole load, 3.00 AAS:\n%s", plain(d.view()))
	}
}

// barCells counts a drawn row's whole bar cells.
func barCells(row string) int { return strings.Count(row, "▄") }

func TestOneWaitScalesTheBarsToItsHeaviestPart(t *testing.T) {
	d := openWaitSQL(t)
	full := barCells(sqlRows(d)[0]) // s1, the heaviest of all
	presses(d, "w", 2)              // IO:DataFileRead: s2's 1.00 is its heaviest
	if got := barCells(sqlRows(d)[0]); got != full || full == 0 {
		t.Errorf("IO:DataFileRead's heaviest row draws %d cells, want a full bar of %d", got, full)
	}
}

func TestAWaitKeepsTheRowCursorOnItsStatement(t *testing.T) {
	d := openWaitSQL(t)
	// The cursor starts on s1, first by load; under CPU it's first too,
	// and under IO:DataFileRead, where its part is 0.1, it's last.
	presses(d, "w", 2)
	if r := sqlRows(d); len(r) != 3 || !strings.HasPrefix(r[2], "›") || !strings.Contains(r[2], "SELECT * FROM orders") {
		t.Errorf("IO:DataFileRead's rows %q, want the cursor still on s1, now last", r)
	}
	d.send(press("G")) // still s1
	presses(d, "w", 1) // other: s3 alone, s1 isn't listed
	if r := sqlRows(d); len(r) != 1 || !strings.HasPrefix(r[0], "›") {
		t.Errorf("other's rows %q, want its one row selected", r)
	}
}

// PI names a wait with a control byte: the chart's label is sanitized,
// and top SQL still matches it.
func TestAWaitWithAnUnsafeNameStillFiltersTopSQL(t *testing.T) {
	f := fakeWith(viewInst())
	l := someLoad()
	l.BySlice[1].Name = "IO:Data\x1bFileRead"
	f.LoadResult = l
	sql := waitSQL()
	sql.Partitions[1] = "IO:Data\x1bFileRead"
	f.TopResult = sql
	d := open(t, f)
	d.resize(120, 40)
	presses(d, "w", 2)
	if n := len(sqlRows(d)); n != 3 {
		t.Errorf("the unsafe wait lists %d rows, want 3:\n%s", n, plain(d.view()))
	}
}

func TestANewRangeShowsAllWaitsAgain(t *testing.T) {
	d := openWaitSQL(t)
	presses(d, "W", 1) // other
	d.run(d.m.applyRange(d.m.rng))
	if d.m.view.only != "" {
		t.Errorf("after a new range: showing %q, want all", d.m.view.only)
	}
}

// A refresh that no longer names the wait shows all statements again,
// with the cursor still on its statement.
func TestFallingBackToAllKeepsTheRowCursor(t *testing.T) {
	f := fakeWith(viewInst())
	f.TopResult = waitSQL()
	d := open(t, f)
	d.resize(120, 40)
	presses(d, "w", 2) // IO:DataFileRead: s2, s3, s1
	d.send(press("g")) // s2
	l := someLoad()
	l.BySlice = l.BySlice[:1]
	f.LoadResult = l
	d.send(press("r"))
	d.settleAll()
	r := sqlRows(d)
	if d.m.view.only != "" || len(r) != 3 || !strings.HasPrefix(r[2], "›") || !strings.Contains(r[2], "UPDATE stock") {
		t.Errorf("after the fallback: showing %q, rows %q; want all, the cursor on s2, last", d.m.view.only, r)
	}
}

// The chart names a wait top SQL doesn't split out: a statement's load
// in it can't be told apart from other, so other lists nothing and says
// why.
func TestOtherSaysWhenTopSQLCantSplitIt(t *testing.T) {
	f := fakeWith(viewInst())
	l := someLoad()
	l.BySlice = append(l.BySlice, aws.Series{Name: "IO:XactSync", Points: pts(0.1, 0.1, 0.1, 0.1)})
	f.LoadResult = l
	f.TopResult = waitSQL()
	d := open(t, f)
	d.resize(120, 40)
	presses(d, "w", 4) // other
	if d.m.view.only != "other" {
		t.Fatalf("showing %q, want other", d.m.view.only)
	}
	if n := len(sqlRows(d)); n != 0 {
		t.Errorf("other lists %d rows, want none: their other can't be told apart", n)
	}
	if !strings.Contains(plain(d.view()), "top SQL doesn't split out IO:XactSync") {
		t.Errorf("view lacks why other is empty:\n%s", plain(d.view()))
	}
}
