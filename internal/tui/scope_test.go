package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// scopeLine is the chart's scope line, or "".
func scopeLine(d *driver) string { return line(plain(d.view()), "scope: ") }

func TestEnterScopesTheChartToTheRow(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("4") // users: app
	loads, tops := f.Calls("Load"), f.Calls("Top")
	d.key("enter")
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
	d.key("4")
	d.key("enter") // app
	d.key("r")
	if s := f.LastTopQuery(); s.Tab != aws.GroupUsers || len(d.m.rows()) != 1 {
		t.Errorf("tab query %+v with %d rows, want the instance's rows (D11)", s, len(d.m.rows()))
	}
	if q := f.LastLoadQuery().Scope; q.Group != aws.GroupUsers || q.Key != "app" {
		t.Errorf("refresh's chart scope %+v, want users/app kept (D10)", q)
	}
}

func TestEnterOnTheScopedRowClearsIt(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("4")
	d.key("enter")
	loads := f.Calls("Load")
	d.key("enter")
	if l := scopeLine(d); l != "" || f.LastLoadQuery().Scope != (aws.Scope{}) || f.Calls("Load")-loads != 1 {
		t.Errorf("after a second enter: line %q, scope %+v, %d chart calls; want none, none, 1", l, f.LastLoadQuery().Scope, f.Calls("Load")-loads)
	}
}

func TestEnterOnAnotherRowMovesIt(t *testing.T) {
	d, f := openSlices(t, aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: []aws.Row{
		{ID: "web-1", Text: "web-1", Total: 2},
		{ID: "web-2", Text: "web-2", Total: 1},
	}}
	d.key("3")
	d.key("enter")
	d.key("j")
	d.key("enter")
	if q := f.LastLoadQuery().Scope; q.Key != "web-2" {
		t.Errorf("scope moved to %q, want web-2", q.Key)
	}
	if l := scopeLine(d); !strings.Contains(l, "host web-2") {
		t.Errorf("scope line %q, want web-2", l)
	}
}

func TestEnterIsNotOfferedOnARowWithNoID(t *testing.T) {
	d, f := openSlices(t, aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: []aws.Row{{ID: "", Text: "", Total: 1}}}
	d.key("3")
	loads := f.Calls("Load")
	d.key("enter")
	d.m.toggleScope() // even if reached without the key
	d.settleAll()
	if d.m.keys.Open.Enabled() || f.Calls("Load") != loads || scopeLine(d) != "" {
		t.Errorf("enter on a row with no name: offered %v, %d calls; want neither (ErrInvalidScope)", d.m.keys.Open.Enabled(), f.Calls("Load")-loads)
	}
}

func TestScopeKeepsWaitWhileItsSeriesRemains(t *testing.T) {
	d, _ := openSlices(t, aws.GroupUsers)
	d.key("w") // CPU
	d.key("4")
	d.key("enter")
	if d.m.view.only != "CPU" {
		t.Errorf("following %q after scoping, want CPU kept: the scoped chart has it", d.m.view.only)
	}
}

func TestScopeClearsWaitWhenItsSeriesGoes(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("w") // CPU
	f.LoadResult = aws.Load{Total: pts(1, 1, 1, 1), BySlice: []aws.Series{{Name: "IO:DataFileRead", Points: pts(1, 1, 1, 1)}}, Other: pts(0, 0, 0, 0)}
	d.key("4")
	d.key("enter")
	if d.m.view.only != "" {
		t.Errorf("following %q, want all: the scoped chart has no CPU", d.m.view.only)
	}
}

func TestScopeSurvivesSliceChangesAndRefreshes(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("4")
	d.key("enter")
	d.key("b")
	if q := f.LastLoadQuery(); q.Scope.Key != "app" || q.Slice != aws.GroupSQL {
		t.Errorf("slice change's chart %+v, want SQL slice scoped to app (D10)", q)
	}
	d.key("r")
	if q := f.LastLoadQuery(); q.Scope.Key != "app" || scopeLine(d) == "" {
		t.Errorf("refresh's chart scope %+v, line %q; want app kept (D10)", q.Scope, scopeLine(d))
	}
}

func TestTabChangeClearsScopeWithOneMoreChartCall(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("4")
	d.key("enter")
	loads, tops := f.Calls("Load"), f.Calls("Top")
	d.stepTab("left")
	if scopeLine(d) != "" || f.LastLoadQuery().Scope != (aws.Scope{}) {
		t.Errorf("tab change kept the scope (D10)")
	}
	if n, m := f.Calls("Load")-loads, f.Calls("Top")-tops; n != 1 || m != 1 {
		t.Errorf("tab change made %d chart and %d tab calls, want 1 and 1 (D21)", n, m)
	}
	loads = f.Calls("Load")
	d.stepTab("left")
	if n := f.Calls("Load") - loads; n != 0 {
		t.Errorf("an unscoped tab change made %d chart calls, want none", n)
	}
}

func TestRangeChangeClearsScope(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("4")
	d.key("enter")
	pick(d, 30*time.Minute)
	d.settleAll()
	if scopeLine(d) != "" || f.LastLoadQuery().Scope != (aws.Scope{}) {
		t.Errorf("range change kept the scope (F12)")
	}
}

func TestScopedRowGoneAfterARefreshKeepsTheLine(t *testing.T) {
	d, f := openSlices(t, aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: []aws.Row{
		{ID: "web-1", Text: "web-1", Total: 2},
		{ID: "web-2", Text: "web-2", Total: 1},
	}}
	d.key("3")
	d.key("j")
	d.key("enter") // web-2
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: f.TopByTab[aws.GroupHosts].Rows[:1]}
	d.key("r")
	if l := scopeLine(d); !strings.Contains(l, "web-2") || !strings.Contains(l, "not in this range's top 25") {
		t.Errorf("scope line %q, want web-2 kept and said to be gone from the rows (D12)", l)
	}
	if f.LastLoadQuery().Scope.Key != "web-2" {
		t.Errorf("chart scope %+v, want web-2 kept (D12)", f.LastLoadQuery().Scope)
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
	d.key("enter")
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
	if l := line(plain(d.view()), "◆ "); l == "" {
		t.Errorf("the scoped row isn't marked once the cursor leaves it")
	}
	d.key("k")
	d.key("enter") // the other Unknown: moves, not clears
	if q := f.LastLoadQuery().Scope; q.SupportID != "H-1" {
		t.Errorf("enter on the other Unknown gave scope %+v, want H-1: a shared name isn't the same row", q)
	}
}

func TestScopeLineSanitisesTheName(t *testing.T) {
	d, f := openSlices(t, aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: []aws.Row{{ID: "evil\x1b]52;c;aGk=\x07", Text: "evil\x1b]52;c;aGk=\x07", Total: 1}}}
	d.key("3")
	d.key("enter")
	if v := d.view(); strings.Contains(v, "\x1b]52") || !strings.Contains(scopeLine(d), `evil\x1b]52`) {
		t.Errorf("a host's escape reached the screen, or the line doesn't show it escaped (F8)")
	}
}

func TestEscClearsCursorThenFilterThenScopeThenLeaves(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("4")
	d.key("enter")
	d.key("/")
	d.key("a")
	d.key("enter")
	d.key("c")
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

func TestKeyBarAt224FitsEveryKeyWhileScoped(t *testing.T) {
	d, _ := openSlices(t, aws.GroupUsers)
	d.resize(224, 40)
	d.key("4")
	d.key("enter")
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc unscope") || !strings.Contains(bar, "enter unscope") || !strings.Contains(bar, "b/B slice") || !strings.Contains(bar, "? help") {
		t.Errorf("scoped key bar %q, want every key", bar)
	}
}

// space no longer scopes: enter does, on a row of any tab but Top
// SQL's, whose enter opens the statement with its own chart.
func TestSpaceDoesNothing(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("4")
	loads := f.Calls("Load")
	d.key("space")
	if d.m.view.scope != nil || f.Calls("Load") != loads {
		t.Errorf("space scoped the chart")
	}
	d.key("?")
	if strings.Contains(plain(d.view()), "space") {
		t.Errorf("? help still lists space")
	}
}

// twoViews is slicesFake listing db-1 and db-2; db-2's dimensions
// are groups2.
func twoViews(groups2 []aws.Group, groups ...aws.Group) *awstest.Fake {
	f := slicesFake(groups...)
	second := viewInst()
	second.ID, second.ResourceID = "db-2", "db-RES2"
	f.Pages = [][]aws.Instance{{viewInst(), second}}
	f.DimsByID = map[string]aws.Dims{"db-RES2": {Groups: append([]aws.Group{aws.GroupSQL, aws.GroupWaits}, groups2...)}}
	return f
}

// openSecond leaves the view and opens the list's second instance.
func openSecond(d *driver) {
	d.t.Helper()
	for d.m.screen != screenList {
		d.key("esc")
	}
	d.key("j")
	d.key("enter")
}

func TestAnotherInstanceKeepsATabAndSliceItHas(t *testing.T) {
	f := twoViews([]aws.Group{aws.GroupUsers}, aws.GroupUsers)
	d := open(t, f)
	d.resize(140, 40)
	d.key("4") // users
	d.key("b")
	d.key("b") // by user
	openSecond(d)
	v := &d.m.view
	if v.inst.ID != "db-2" || v.tab != aws.GroupUsers || v.slice != aws.GroupUsers {
		t.Errorf("db-2 opened on tab %v by %v, want users by users (D21)", v.tab, v.slice)
	}
	if q := f.LastTopQuery(); q.ResourceID != "db-RES2" || q.Tab != aws.GroupUsers || q.Slice != aws.GroupUsers {
		t.Errorf("db-2's tab query %+v, want users by users", q)
	}
}

func TestAnotherInstanceFallsBackToSQLAndWaits(t *testing.T) {
	f := twoViews(nil, aws.GroupUsers)
	d := open(t, f)
	d.resize(140, 40)
	d.key("4")
	d.key("b")
	d.key("b")
	openSecond(d)
	if v := &d.m.view; v.tab != aws.GroupSQL || v.slice != aws.GroupWaits {
		t.Errorf("db-2, without users, opened on tab %v by %v; want SQL by waits (D21)", v.tab, v.slice)
	}
	if q := f.LastLoadQuery(); q.ResourceID != "db-RES2" || q.Slice != 0 {
		t.Errorf("db-2's chart query %+v, want by waits", q)
	}
}

func TestAnotherInstanceKeepsTheSQLSlice(t *testing.T) {
	f := twoViews(nil, aws.GroupUsers)
	d := open(t, f)
	d.resize(140, 40)
	d.key("b") // by SQL, which every instance has
	openSecond(d)
	if d.m.view.slice != aws.GroupSQL || f.LastLoadQuery().Slice != aws.GroupSQL {
		t.Errorf("db-2 opened by %v, want SQL kept", d.m.view.slice)
	}
}

func TestAnotherInstanceClearsScopeWaitFilterCursors(t *testing.T) {
	f := twoViews([]aws.Group{aws.GroupUsers}, aws.GroupUsers)
	d := open(t, f)
	d.resize(140, 40)
	d.key("4")
	d.key("enter")
	d.key("w")
	d.key("/")
	d.key("a")
	d.key("enter")
	d.key("c")
	openSecond(d)
	v := &d.m.view
	if v.scope != nil || v.only != "" || v.filter != "" || v.cursor != 0 || v.cursorOn {
		t.Errorf("db-2: scope %v, following %q, filter %q, cursor %d, chart cursor %v; want all cleared (D21)", v.scope, v.only, v.filter, v.cursor, v.cursorOn)
	}
	if f.LastLoadQuery().Scope != (aws.Scope{}) {
		t.Errorf("db-2's chart was scoped")
	}
}

func TestReopenWithDefaultsStartsCallsAtOnce(t *testing.T) {
	f := twoViews(nil)
	d := open(t, f)
	d.resize(140, 40)
	for d.m.screen != screenList {
		d.key("esc")
	}
	d.key("j")
	loads, tops := f.Calls("Load"), f.Calls("Top")
	f.Block = make(chan struct{})
	d.send(press("enter"))
	// With the dimensions call held, the panels' calls have started (D19).
	waitFor(t, func() bool { return f.Calls("Load") == loads+1 && f.Calls("Top") == tops+1 })
	close(f.Block)
	d.settleAll()
}

func TestKeptSQLSliceStartsCallsAtOnce(t *testing.T) {
	f := twoViews(nil)
	d := open(t, f)
	d.resize(140, 40)
	d.key("b") // by SQL: every instance has it
	for d.m.screen != screenList {
		d.key("esc")
	}
	d.key("j")
	loads := f.Calls("Load")
	f.Block = make(chan struct{})
	d.send(press("enter"))
	waitFor(t, func() bool { return f.Calls("Load") == loads+1 })
	close(f.Block)
	d.settleAll()
	if q := f.LastLoadQuery(); q.Slice != aws.GroupSQL {
		t.Errorf("db-2's chart by %v, want SQL", q.Slice)
	}
}

func TestKeptTabWaitsForTheDimensions(t *testing.T) {
	f := twoViews([]aws.Group{aws.GroupUsers}, aws.GroupUsers)
	d := open(t, f)
	d.resize(140, 40)
	d.key("4")
	for d.m.screen != screenList {
		d.key("esc")
	}
	d.key("j")
	dims, tops := f.Calls("Dimensions"), f.Calls("Top")
	f.Block = make(chan struct{})
	d.send(press("enter"))
	waitFor(t, func() bool { return f.Calls("Dimensions") == dims+1 })
	d.send(press("r")) // a refresh can't start them either
	d.quiet()
	if n := f.Calls("Top") - tops; n != 0 {
		t.Errorf("%d tab calls before the dimensions answered, want none: users may not be db-2's (D21)", n)
	}
	close(f.Block)
	d.settleAll()
	if q := f.LastTopQuery(); q.Tab != aws.GroupUsers || f.Calls("Top")-tops != 1 {
		t.Errorf("after the dimensions: tab query %+v, %d calls; want users, 1", q, f.Calls("Top")-tops)
	}
}

func TestEnterWorksWhenTheRowsAnswerAfterTheChart(t *testing.T) {
	d, f := openSlices(t, aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: []aws.Row{{ID: "", Total: 2}, {ID: "10.0.0.9", Text: "10.0.0.9", Total: 1}}}
	d.key("3")
	if d.m.keys.Open.Enabled() {
		t.Fatalf("enter offered on a row with no name")
	}
	d.key("j") // a named row
	if !d.m.keys.Open.Enabled() {
		t.Errorf("enter not offered on a named row after j")
	}
	d.key("enter")
	if f.LastLoadQuery().Scope.Key != "10.0.0.9" {
		t.Errorf("enter on 10.0.0.9 scoped %+v", f.LastLoadQuery().Scope)
	}
}

func TestEnterOfferedOnceTheRowsArrive(t *testing.T) {
	d, f := openSlices(t, aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{}
	d.key("3") // no rows: enter is off
	f.TopByTab[aws.GroupHosts] = hostsTop()
	d.key("r")
	if !d.m.keys.Open.Enabled() {
		t.Errorf("enter not offered once the rows arrived")
	}
}

func TestScopedRefusalDoesNotRemoveTheSlice(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("4")
	f.Block = make(chan struct{})
	d.send(press("b")) // by SQL, probing
	waitFor(t, func() bool { return f.Calls("Load") == 2 })
	f.LoadErrs = map[aws.Group]error{aws.GroupSQL: rejected} // the scope's refusal, say
	d.send(press("enter"))
	waitFor(t, func() bool { return f.Cancelled() >= 1 })
	close(f.Block)
	d.settleAll()
	if d.m.view.slice != aws.GroupSQL || len(d.m.slices()) != 3 {
		t.Errorf("slice %v, offered %v; want SQL kept: a scoped call's refusal may be the scope's", d.m.view.slice, d.m.slices())
	}
	d.key("esc") // unscoped: the chart answers by SQL again
	f.LoadErrs = nil
	d.key("r")
	f.LoadErrs = map[aws.Group]error{aws.GroupUsers: rejected}
	d.key("enter") // scoped again
	d.key("b")     // by user, while scoped
	if d.m.view.slice != aws.GroupUsers || len(d.m.slices()) != 3 {
		t.Errorf("slice %v, offered %v; want users kept: the slice changed while scoped", d.m.view.slice, d.m.slices())
	}
}

// Another instance's clean chart is no evidence for this one's, so a
// kept slice or tab refused there shows as a failure (D17).
func TestKeptSliceRefusedOnTheNextInstanceShowsAsAFailure(t *testing.T) {
	f := twoViews([]aws.Group{aws.GroupUsers}, aws.GroupUsers)
	d := open(t, f)
	d.resize(140, 40)
	d.key("b")
	d.key("b") // by user
	f.LoadErrs = map[aws.Group]error{aws.GroupUsers: rejected}
	openSecond(d)
	if d.m.view.slice != aws.GroupUsers || !slices.Contains(d.m.slices(), aws.GroupUsers) || d.m.view.load.err == nil {
		t.Errorf("db-2 by %v, offered %v, chart error %v; want users kept and the refusal shown (D17)", d.m.view.slice, d.m.slices(), d.m.view.load.err)
	}
}

func TestKeptTabRefusedBeforeTheChartShowsAsAFailure(t *testing.T) {
	f := twoViews([]aws.Group{aws.GroupHosts}, aws.GroupHosts)
	d := open(t, f)
	d.resize(140, 40)
	d.key("3") // hosts
	f.TopErrs = map[aws.Group]error{aws.GroupHosts: rejected}
	for d.m.screen != screenList {
		d.key("esc")
	}
	d.key("j")
	d.send(press("enter"))
	// The dimensions answer, then the tab's refusal before the chart's
	// answer: fed in that order, as the calls race.
	waitFor(t, func() bool { return d.m.view.dimsID != noFetch })
	d.send(fetchDoneMsg{id: d.m.view.dimsID, result: dimsResult{dims: f.DimsByID["db-RES2"]}})
	d.send(fetchDoneMsg{id: d.m.view.top.id, result: topResult{err: rejected}})
	d.send(fetchDoneMsg{id: d.m.view.load.id, result: loadResult{load: aws.Load{Total: pts(1)}}})
	d.settleAll()
	if d.m.view.tab != aws.GroupHosts || !slices.Contains(d.m.offered(), aws.GroupHosts) || d.m.view.top.err == nil {
		t.Errorf("db-2 on %v, offered %v; want hosts kept with its refusal shown (D17)", d.m.view.tab, d.m.offered())
	}
}

func TestKeysWaitForTheDimensions(t *testing.T) {
	f := twoViews([]aws.Group{aws.GroupUsers}, aws.GroupUsers)
	d := open(t, f)
	d.resize(140, 40)
	d.key("4")
	for d.m.screen != screenList {
		d.key("esc")
	}
	d.key("j")
	f.Block = make(chan struct{})
	d.send(press("enter"))
	waitFor(t, func() bool { return d.m.view.keep != nil })
	d.send(press("1"))
	d.send(press("b"))
	if d.m.view.tab != aws.GroupSQL || d.m.view.slice != aws.GroupWaits || d.m.keys.TabNum.Enabled() {
		t.Errorf("keys acted before the dimensions answered: tab %v, slice %v", d.m.view.tab, d.m.view.slice)
	}
	close(f.Block)
	d.settleAll()
	if d.m.view.tab != aws.GroupUsers || !d.m.keys.TabNum.Enabled() {
		t.Errorf("after the dimensions: tab %v, keys on %v; want users and the keys back", d.m.view.tab, d.m.keys.TabNum.Enabled())
	}
}

func TestScopeChangeAsksNoVCPUCount(t *testing.T) {
	i := viewInst()
	i.ProcessorVCPUs = 0
	f := slicesFake(aws.GroupUsers)
	f.Pages = [][]aws.Instance{{i}}
	f.VCPUsByClass = map[string]int{"db.r6g.large": 2}
	d := open(t, f)
	d.resize(140, 40)
	d.key("4")
	lookups := f.Calls("ForClass")
	d.key("enter")
	if f.LastLoadQuery().WithVCPUs || f.Calls("ForClass") != lookups {
		t.Errorf("a scope change asked for the vCPU count again (D4)")
	}
}

func TestScopeBeforeTheFirstChartKeepsAskingTheVCPUCount(t *testing.T) {
	i := viewInst()
	i.ProcessorVCPUs = 0
	f := slicesFake(aws.GroupUsers)
	f.Pages = [][]aws.Instance{{i}}
	d := open(t, f)
	d.resize(140, 40)
	f.VCPUsByClass = map[string]int{"db.r6g.large": 2}
	d.key("4")
	f.Block = make(chan struct{})
	d.send(press("r"))
	waitFor(t, func() bool { return f.Calls("Load") == 2 })
	d.send(press("enter")) // cancels the call that asked
	close(f.Block)
	d.settleAll()
	if d.m.view.vcpus != 2 {
		t.Errorf("vCPUs %d after enter before the chart answered, want 2", d.m.view.vcpus)
	}
}

func TestAnotherInstanceKeepsASliceUnderTheSQLTab(t *testing.T) {
	f := twoViews([]aws.Group{aws.GroupUsers}, aws.GroupUsers)
	d := open(t, f)
	d.resize(140, 40)
	d.key("b")
	d.key("b") // by user, on the SQL tab
	for d.m.screen != screenList {
		d.key("esc")
	}
	d.key("j")
	dims, loads := f.Calls("Dimensions"), f.Calls("Load")
	f.Block = make(chan struct{})
	d.send(press("enter"))
	waitFor(t, func() bool { return f.Calls("Dimensions") == dims+1 })
	d.quiet()
	if n := f.Calls("Load") - loads; n != 0 {
		t.Errorf("%d chart calls before the dimensions answered, want none (D21)", n)
	}
	close(f.Block)
	d.settleAll()
	if d.m.view.slice != aws.GroupUsers || f.LastLoadQuery().Slice != aws.GroupUsers {
		t.Errorf("db-2 by %v, want users kept", d.m.view.slice)
	}
}

func TestAnotherInstanceWithoutTheSliceOpensByWaits(t *testing.T) {
	f := twoViews(nil, aws.GroupUsers)
	d := open(t, f)
	d.resize(140, 40)
	d.key("b")
	d.key("b") // by user, on the SQL tab
	openSecond(d)
	if d.m.view.slice != aws.GroupWaits || f.LastLoadQuery().ResourceID != "db-RES2" || f.LastLoadQuery().Slice != 0 {
		t.Errorf("db-2 by %v, want waits", d.m.view.slice)
	}
}

func TestScopeLineFitsTheWidth(t *testing.T) {
	d, f := openSlices(t, aws.GroupHosts)
	long := strings.Repeat("h", 300)
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: []aws.Row{{ID: long, Text: long, Total: 1}}}
	d.resize(100, 30)
	d.key("3")
	d.key("enter")
	if l := scopeLine(d); !strings.Contains(l, "h…") || len([]rune(l)) > 100 {
		t.Errorf("scope line %d cells at 100 columns, want it cut with …", len([]rune(l)))
	}
}

// A click on a row selects it, and a second click on it is enter: on
// the scoped row, it clears the scope.
func TestClickOnTheScopedRowSelectsThenClearsIt(t *testing.T) {
	d, f := openSlices(t, aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: []aws.Row{
		{ID: "web-1", Text: "web-1", Total: 2},
		{ID: "web-2", Text: "web-2", Total: 1},
	}}
	d.key("3")
	d.key("j")
	d.key("enter") // web-2, marked ◆
	d.key("k")
	y := lineOf(d.view(), "◆ ") // the row, not the scope line naming it
	d.send(click(y))
	if d.m.view.cursor != 1 {
		t.Fatalf("a click on the scoped row left the cursor on %d", d.m.view.cursor)
	}
	d.send(click(y))
	d.settleAll()
	if d.m.view.scope != nil || f.LastLoadQuery().Scope != (aws.Scope{}) {
		t.Errorf("a click on the selected scoped row didn't clear the scope")
	}
}

func TestLeavingBeforeTheDimensionsKeepsTheChoice(t *testing.T) {
	f := twoViews([]aws.Group{aws.GroupUsers}, aws.GroupUsers)
	d := open(t, f)
	d.resize(140, 40)
	d.key("4")
	d.key("b")
	d.key("b") // users by user
	for d.m.screen != screenList {
		d.key("esc")
	}
	d.key("j")
	f.Block = make(chan struct{})
	d.send(press("enter")) // db-2: its dimensions held
	waitFor(t, func() bool { return d.m.view.keep != nil })
	d.send(press("esc"))
	close(f.Block)
	d.settleAll()
	d.key("k")
	d.key("enter") // db-1 again
	if v := &d.m.view; v.tab != aws.GroupUsers || v.slice != aws.GroupUsers {
		t.Errorf("db-1 reopened on %v by %v, want users by users: db-2 never chose (D21)", v.tab, v.slice)
	}
}

func TestAnInstanceWithoutInsightsKeepsTheChoice(t *testing.T) {
	f := twoViews([]aws.Group{aws.GroupUsers}, aws.GroupUsers)
	off := viewInst()
	off.ID, off.ResourceID, off.PIEnabled = "db-off", "db-RESOFF", false
	f.Pages = [][]aws.Instance{{f.Pages[0][0], off}}
	d := open(t, f)
	d.resize(140, 40)
	d.key("4")
	openSecond(d) // Performance Insights off
	for d.m.screen != screenList {
		d.key("esc")
	}
	d.key("k")
	d.key("enter")
	if d.m.view.tab != aws.GroupUsers {
		t.Errorf("db-1 reopened on %v after an instance without Performance Insights, want users (D21)", d.m.view.tab)
	}
}

func TestKeptTabRefusedAfterTheChartAnsweredIsRemoved(t *testing.T) {
	f := twoViews([]aws.Group{aws.GroupHosts}, aws.GroupHosts)
	d := open(t, f)
	d.resize(140, 40)
	d.key("3") // hosts
	for d.m.screen != screenList {
		d.key("esc")
	}
	d.key("j")
	f.Block = make(chan struct{})
	d.send(press("enter"))
	waitFor(t, func() bool { return d.m.view.dimsID != noFetch })
	d.send(fetchDoneMsg{id: d.m.view.dimsID, result: dimsResult{dims: f.DimsByID["db-RES2"]}})
	// This instance's chart answers cleanly first: its evidence (D17).
	d.send(fetchDoneMsg{id: d.m.view.load.id, result: loadResult{load: aws.Load{Total: pts(1)}}})
	d.send(fetchDoneMsg{id: d.m.view.top.id, result: topResult{err: rejected}})
	close(f.Block)
	d.settleAll()
	if slices.Contains(d.m.offered(), aws.GroupHosts) {
		t.Errorf("offered %v, want hosts removed: db-2's own chart answered (D17)", d.m.offered())
	}
}

// enter's scope drops from a narrow bar where space's did, second, so
// at 80 columns a scoped tab keeps c and s as before.
func TestNarrowBarDropsEnterScopeWhereSpaceDid(t *testing.T) {
	d, _ := openSlices(t, aws.GroupUsers)
	d.resize(80, 40)
	d.key("4")
	d.key("enter")
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "enter unscope") || !strings.Contains(bar, "c cursor") || !strings.Contains(bar, "s/S sort") {
		t.Errorf("80-column scoped bar %q, want c and s kept, enter dropped", bar)
	}
}

// Narrowing, enter's scope goes before b/B, as space's did (spec
// section 4), and at 224 columns it sits after b/B, where space did.
func TestNarrowBarDropsEnterScopeBeforeSlice(t *testing.T) {
	d, _ := openSlices(t, aws.GroupUsers)
	d.key("4")
	d.key("enter")
	d.resize(224, 40)
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "b/B slice   enter unscope") {
		t.Errorf("224-column bar %q, want enter after b/B, where space was", bar)
	}
	for w := 223; w > 100; w-- {
		d.resize(w, 40)
		bar := plain(lastLine(d.view()))
		if strings.Contains(bar, "enter unscope") {
			continue
		}
		if !strings.Contains(bar, "b/B slice") {
			t.Errorf("at %d columns the bar %q lost b/B with enter, or before it", w, bar)
		}
		return
	}
	t.Errorf("enter unscope never dropped")
}

// Telemetry over a tab other than Top SQL: enter opens a widget, and
// the bar and ? help say so, not scope.
func TestTelemetryOverAnotherTabOffersEnterOpen(t *testing.T) {
	d, _ := openSlices(t, aws.GroupUsers)
	d.key("4")
	d.resize(224, 40)
	d.togglePanel()
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "enter open") || strings.Contains(bar, "scope") {
		t.Errorf("Telemetry bar %q, want enter open", bar)
	}
	d.key("?")
	if v := plain(d.view()); strings.Contains(v, "enter scope") {
		t.Errorf("? help over Telemetry offers enter scope")
	}
}

// enter offers to unscope only on the scoped row; on another, to scope.
func TestEnterNamesScopeOrUnscopeByTheRow(t *testing.T) {
	d, f := openSlices(t, aws.GroupHosts)
	f.TopByTab[aws.GroupHosts] = aws.Top{Rows: []aws.Row{
		{ID: "web-1", Text: "web-1", Total: 2},
		{ID: "web-2", Text: "web-2", Total: 1},
	}}
	d.key("3")
	d.key("enter")
	d.key("j")
	if h := d.m.keys.Open.Help().Desc; h != "scope" {
		t.Errorf("enter on an unscoped row, another scoped: %q, want scope", h)
	}
}

// A click on the detail's plot puts the cursor there, as on the
