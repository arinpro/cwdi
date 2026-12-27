package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/arinpro/cwdi/internal/aws"
)

// scopeLine is the chart's scope line, or "".
func scopeLine(d *driver) string { return line(plain(d.view()), "scope: ") }

func TestSpaceScopesTheChartToTheRow(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("4") // users: app
	loads, tops := f.Calls("Load"), f.Calls("Top")
	d.key("space")
	if l := scopeLine(d); !strings.Contains(l, "scope: user app · U-APP") {
		t.Errorf("scope line %q, want the user and its support id (D9)", l)
	}
	if q := f.LastLoadQuery().Scope; q != (aws.Scope{Group: aws.GroupUsers, Key: "app", SupportID: "U-APP"}) {
		t.Errorf("chart scope %+v, want users/app/U-APP (D11)", q)
	}
	if n, m := f.Calls("Load")-loads, f.Calls("Top")-tops; n != 1 || m != 0 {
		t.Errorf("scoping made %d chart and %d tab calls, want 1 and 0 (D21)", n, m)
	}
}

func TestScopedRowsStayTheInstances(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("space") // the first statement
	d.key("r")
	if s := f.LastTopQuery(); s.Tab != aws.GroupSQL || len(d.m.rows()) != 2 {
		t.Errorf("tab query %+v with %d rows, want the instance's rows (D11)", s, len(d.m.rows()))
	}
	if q := f.LastLoadQuery().Scope; q.Group != aws.GroupSQL || q.Key != "s1" {
		t.Errorf("refresh's chart scope %+v, want SQL/s1 kept (D10)", q)
	}
}

func TestSpaceOnTheScopedRowClearsIt(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("space")
	loads := f.Calls("Load")
	d.key("space")
	if l := scopeLine(d); l != "" || f.LastLoadQuery().Scope != (aws.Scope{}) || f.Calls("Load")-loads != 1 {
		t.Errorf("after a second space: line %q, scope %+v, %d chart calls; want none, none, 1", l, f.LastLoadQuery().Scope, f.Calls("Load")-loads)
	}
}

func TestSpaceOnAnotherRowMovesIt(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("space")
	d.key("j")
	d.key("space")
	if q := f.LastLoadQuery().Scope; q.Key != "s2" {
		t.Errorf("scope moved to %q, want s2", q.Key)
	}
	if l := scopeLine(d); !strings.Contains(l, "UPDATE stock") {
		t.Errorf("scope line %q, want s2's statement", l)
	}
}

func TestSpaceIsNotOfferedOnARowWithNoID(t *testing.T) {
	d, f := openSlices(t, aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: []aws.Row{{ID: "", Text: "", Total: 1}}}
	d.key("3")
	loads := f.Calls("Load")
	d.key("space")
	d.m.toggleScope() // even if reached without the key
	d.settleAll()
	if d.m.keys.Scope.Enabled() || f.Calls("Load") != loads || scopeLine(d) != "" {
		t.Errorf("space on a row with no name: offered %v, %d calls; want neither (ErrInvalidScope)", d.m.keys.Scope.Enabled(), f.Calls("Load")-loads)
	}
}

func TestScopeKeepsWaitWhileItsSeriesRemains(t *testing.T) {
	d, _ := openSlices(t, aws.GroupUsers)
	d.key("w") // CPU
	d.key("space")
	if d.m.view.only != "CPU" {
		t.Errorf("following %q after scoping, want CPU kept: the scoped chart has it", d.m.view.only)
	}
}

func TestScopeClearsWaitWhenItsSeriesGoes(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("w") // CPU
	f.LoadResult = aws.Load{Total: pts(1, 1, 1, 1), BySlice: []aws.Series{{Name: "IO:DataFileRead", Points: pts(1, 1, 1, 1)}}, Other: pts(0, 0, 0, 0)}
	d.key("space")
	if d.m.view.only != "" {
		t.Errorf("following %q, want all: the scoped chart has no CPU", d.m.view.only)
	}
}

func TestScopeSurvivesSliceChangesAndRefreshes(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("space")
	d.key("b")
	if q := f.LastLoadQuery(); q.Scope.Key != "s1" || q.Slice != aws.GroupSQL {
		t.Errorf("slice change's chart %+v, want SQL slice scoped to s1 (D10)", q)
	}
	d.key("r")
	if q := f.LastLoadQuery(); q.Scope.Key != "s1" || scopeLine(d) == "" {
		t.Errorf("refresh's chart scope %+v, line %q; want s1 kept (D10)", q.Scope, scopeLine(d))
	}
}

func TestTabChangeClearsScopeWithOneMoreChartCall(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("space")
	loads, tops := f.Calls("Load"), f.Calls("Top")
	d.key("tab")
	if scopeLine(d) != "" || f.LastLoadQuery().Scope != (aws.Scope{}) {
		t.Errorf("tab change kept the scope (D10)")
	}
	if n, m := f.Calls("Load")-loads, f.Calls("Top")-tops; n != 1 || m != 1 {
		t.Errorf("tab change made %d chart and %d tab calls, want 1 and 1 (D21)", n, m)
	}
	loads = f.Calls("Load")
	d.key("tab")
	if n := f.Calls("Load") - loads; n != 0 {
		t.Errorf("an unscoped tab change made %d chart calls, want none", n)
	}
}

func TestRangeChangeClearsScope(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("space")
	pick(d, 30*time.Minute)
	d.settleAll()
	if scopeLine(d) != "" || f.LastLoadQuery().Scope != (aws.Scope{}) {
		t.Errorf("range change kept the scope (F12)")
	}
}

func TestScopedRowGoneAfterARefreshKeepsTheLine(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("j")
	d.key("space") // s2
	f.TopResult.Rows = f.TopResult.Rows[:1]
	d.key("r")
	if l := scopeLine(d); !strings.Contains(l, "UPDATE stock") || !strings.Contains(l, "not in this range's top 25") {
		t.Errorf("scope line %q, want s2 kept and said to be gone from the rows (D12)", l)
	}
	if f.LastLoadQuery().Scope.Key != "s2" {
		t.Errorf("chart scope %+v, want s2 kept (D12)", f.LastLoadQuery().Scope)
	}
}

func TestHostsScopeBySupportID(t *testing.T) {
	d, f := openSlices(t, aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: []aws.Row{
		{ID: "Unknown", Text: "Unknown", SupportID: "H-1", Total: 2},
		{ID: "Unknown", Text: "Unknown", SupportID: "H-2", Total: 1},
	}}
	d.key("3")
	d.key("j")
	d.key("space")
	if q := f.LastLoadQuery().Scope; q.SupportID != "H-2" {
		t.Errorf("scope %+v, want the second Unknown's id H-2 (F7)", q)
	}
	if l := scopeLine(d); !strings.Contains(l, "host Unknown · H-2") {
		t.Errorf("scope line %q, want the host's id", l)
	}
	if v := plain(d.view()); !strings.Contains(v, "›◆") {
		t.Errorf("the scoped row isn't marked:\n%s", v)
	}
	d.key("k")
	d.key("space") // the other Unknown: moves, not clears
	if q := f.LastLoadQuery().Scope; q.SupportID != "H-1" {
		t.Errorf("space on the other Unknown gave scope %+v, want H-1: a shared name isn't the same row", q)
	}
}

func TestScopeLineSanitisesTheName(t *testing.T) {
	d, f := openSlices(t, aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: []aws.Row{{ID: "evil\x1b]52;c;aGk=\x07", Text: "evil\x1b]52;c;aGk=\x07", Total: 1}}}
	d.key("3")
	d.key("space")
	if v := d.view(); strings.Contains(v, "\x1b]52") || !strings.Contains(scopeLine(d), `evil\x1b]52`) {
		t.Errorf("a host's escape reached the screen, or the line doesn't show it escaped (F8)")
	}
}

func TestEscClearsCursorThenFilterThenScopeThenLeaves(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("space")
	d.key("/")
	d.key("S")
	d.key("enter")
	d.key("left")
	labels := []string{}
	label := func() { labels = append(labels, d.m.keys.Return.Help().Desc) }
	label()
	d.key("esc")
	if d.m.view.cursorOn || d.m.view.filter == "" || d.m.view.scope == nil {
		t.Fatalf("first esc: cursor %v, filter %q, scope %v; want the cursor alone hidden", d.m.view.cursorOn, d.m.view.filter, d.m.view.scope)
	}
	label()
	d.key("esc")
	if d.m.view.filter != "" || d.m.view.scope == nil {
		t.Fatalf("second esc: filter %q, scope %v; want the filter alone cleared", d.m.view.filter, d.m.view.scope)
	}
	label()
	loads := f.Calls("Load")
	d.key("esc")
	if d.m.view.scope != nil || d.m.screen != screenInstance || f.Calls("Load")-loads != 1 {
		t.Fatalf("third esc: scope %v, screen %v, %d chart calls; want the scope cleared with 1 call", d.m.view.scope, d.m.screen, f.Calls("Load")-loads)
	}
	label()
	d.key("esc")
	if d.m.screen != screenList {
		t.Errorf("fourth esc didn't leave the view")
	}
	if want := []string{"hide cursor", "clear", "unscope", "back"}; strings.Join(labels, ",") != strings.Join(want, ",") {
		t.Errorf("esc's labels %q, want %q", labels, want)
	}
}

func TestKeyBarAt195FitsEveryKeyWhileScoped(t *testing.T) {
	d, _ := openSlices(t, aws.GroupUsers)
	d.resize(195, 40)
	d.key("space")
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc unscope") || !strings.Contains(bar, "space scope") || !strings.Contains(bar, "tab tabs") || !strings.Contains(bar, "? help") {
		t.Errorf("scoped key bar %q, want every key", bar)
	}
}

func TestHelpListsSpace(t *testing.T) {
	d, _ := openSlices(t, aws.GroupUsers)
	d.key("?")
	if !strings.Contains(plain(d.view()), "space") {
		t.Errorf("? help lacks space")
	}
}
