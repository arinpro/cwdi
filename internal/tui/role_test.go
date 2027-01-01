package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// member is viewInst in cluster c.
func member(id, c string) aws.Instance {
	i := viewInst()
	i.ID, i.Cluster, i.EngineVersion = id, c, "16.3"
	return i
}

// clusterFake lists the given instances, with c1's roles known.
func clusterFake(insts ...aws.Instance) *awstest.Fake {
	f := fakeWith(viewInst())
	f.Pages = [][]aws.Instance{insts}
	f.Clusters = map[string]map[string]bool{
		"":   {"db-w": true, "db-r": false},
		"c1": {"db-w": true, "db-r": false},
	}
	return f
}

func TestHeaderShowsEngineVersionAndRole(t *testing.T) {
	replica := viewInst()
	replica.EngineVersion, replica.ReplicaOf = "16.3", "db-primary"
	plain := viewInst()
	plain.EngineVersion = "16.3"
	tests := []struct {
		name string
		i    aws.Instance
		want string
	}{
		{"replica", replica, "Replica"},
		{"writer", member("db-w", "c1"), "Writer"},
		{"reader", member("db-r", "c1"), "Reader"},
		{"member the call doesn't name", member("db-x", "c1"), "role unknown"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := open(t, clusterFake(tc.i))
			h := crumbOf(d.view(), tc.i.ID)
			if !strings.Contains(h, "postgres 16.3") || !strings.Contains(h, "· "+tc.want) {
				t.Errorf("header %q, want the engine version and role %q (B13)", h, tc.want)
			}
		})
	}
}

func TestListingWithoutClusterMembersMakesNoClusterCall(t *testing.T) {
	f := clusterFake(viewInst())
	open(t, f)
	if c := f.ClusterCalls(); len(c) != 0 {
		t.Errorf("ClusterRoles calls %q, want none: no listed instance is in a cluster (B14)", c)
	}
}

func TestListingWithClusterMembersMakesOneClusterCall(t *testing.T) {
	f := clusterFake(member("db-r", "c1"), member("db-w", "c1"), viewInst())
	open(t, f)
	if c := f.ClusterCalls(); !slices.Equal(c, []string{""}) {
		t.Errorf("ClusterRoles calls %q, want one for the whole region (B14)", c)
	}
}

func TestRefreshNeverCallsClusterRoles(t *testing.T) {
	f := clusterFake(member("db-w", "c1"))
	d := open(t, f)
	for range 3 {
		d.send(press("r"))
		d.settleAll()
	}
	pick(d, 3*time.Hour)
	d.settleAll()
	if c := f.ClusterCalls(); len(c) != 1 {
		t.Errorf("ClusterRoles calls %q, want the listing's one only: never per refresh (B14)", c)
	}
}

func TestRelistingFetchesRolesAgain(t *testing.T) {
	f := clusterFake(member("db-w", "c1"))
	d := open(t, f)
	d.send(press("esc"))
	d.settleAll()
	d.send(press("r"))
	d.settleAll()
	if c := f.ClusterCalls(); !slices.Equal(c, []string{"", ""}) {
		t.Errorf("ClusterRoles calls %q, want one per listing", c)
	}
}

func TestInstanceFlagOnClusterMemberMakesOneFilteredCall(t *testing.T) {
	f := clusterFake()
	f.Pages = nil
	f.Described = map[string]aws.Instance{"db-w": member("db-w", "c1")}
	d := driveConfig(t, f, func(c *Config) { c.Instance = "db-w" })
	d.settleAll()
	d.send(press("r"))
	d.settleAll()
	if c := f.ClusterCalls(); !slices.Equal(c, []string{"c1"}) {
		t.Errorf("ClusterRoles calls %q, want one filtered to c1 (B14)", c)
	}
	if h := crumbOf(d.view(), "db-w"); !strings.Contains(h, "Writer") {
		t.Errorf("header %q, want Writer", h)
	}
}

func TestInstanceFlagOutsideClusterMakesNoClusterCall(t *testing.T) {
	f := clusterFake()
	f.Pages = nil
	f.Described = map[string]aws.Instance{"db-1": viewInst()}
	d := driveConfig(t, f, func(c *Config) { c.Instance = "db-1" })
	d.settleAll()
	if c := f.ClusterCalls(); len(c) != 0 {
		t.Errorf("ClusterRoles calls %q, want none", c)
	}
}

func TestClusterRolesDeniedShowsUnknownWithAction(t *testing.T) {
	replica := viewInst()
	replica.ID, replica.ReplicaOf = "db-rep", "db-1"
	f := clusterFake(member("db-w", "c1"), replica)
	f.Errs = map[string]error{"ClusterRoles": &aws.Error{Kind: aws.KindDenied, Op: "rds:DescribeDBClusters", Action: "rds:DescribeDBClusters"}}
	f.Clusters = nil // a denial reads no page
	d := open(t, f)  // opens db-rep, first by identifier
	if h := crumbOf(d.view(), "db-rep"); !strings.Contains(h, "Replica") || strings.Contains(h, "unknown") {
		t.Errorf("header %q, want Replica unaffected by the denial (FB1)", h)
	}
	if !strings.Contains(plain(d.view()), "SELECT * FROM orders") {
		t.Errorf("the view didn't load after the denial (FB1):\n%s", d.view())
	}
	d.send(press("esc"))
	d.send(press("down"))
	d.send(press("enter"))
	d.settleAll()
	v := d.view()
	if h := crumbOf(v, "db-w"); !strings.Contains(h, "· role unknown") {
		t.Errorf("header %q, want role unknown (FB1)", h)
	}
	if !strings.Contains(v, "role unknown: missing permission rds:DescribeDBClusters") {
		t.Errorf("view doesn't name the denied action (FB1, AC22):\n%s", v)
	}
}

func TestRoleHeaderFitsAt80Columns(t *testing.T) {
	i := member("orders-reader-instance-number-two", "c1")
	i.EngineVersion = "16.4.R2-preview-build-2026"
	f := clusterFake(i)
	f.Errs = map[string]error{"ClusterRoles": &aws.Error{Kind: aws.KindDenied, Op: "rds:DescribeDBClusters", Action: "rds:DescribeDBClusters"}}
	f.Clusters = nil // a denial reads no page
	d := open(t, f)
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	v := d.view()
	if n := strings.Count(v, "\n") + 1; n > 24 {
		t.Errorf("view is %d lines, over 24: the role note took room the panels kept", n)
	}
	// Both top-SQL rows show: the note's line came out of the panels'
	// room, not off the bottom of the view.
	if !strings.Contains(v, "role unknown: missing permission") || !strings.Contains(plain(v), "SELECT * FROM orders") || !strings.Contains(plain(v), "UPDATE stock") {
		t.Errorf("at 80×24 the note or a top-SQL row is missing:\n%s", v)
	}
	for _, l := range strings.Split(v, "\n") {
		if w := lipgloss.Width(l); w > 80 {
			t.Errorf("line is %d wide, over 80: %q", w, l)
		}
	}
}

// heldRoles is a fake whose ClusterRoles waits for release.
type heldRoles struct {
	*awstest.Fake
	release chan struct{}
}

func (h heldRoles) ClusterRoles(ctx context.Context, cluster string) (map[string]bool, error) {
	select {
	case <-h.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return h.Fake.ClusterRoles(ctx, cluster)
}

func TestHeaderShowsRolePendingWhileClusterCallRuns(t *testing.T) {
	f := clusterFake(member("db-w", "c1"))
	h := heldRoles{Fake: f, release: make(chan struct{})}
	d := driveConfig(t, f, func(c *Config) { c.Instances = h })
	d.settle()
	d.send(press("enter"))
	if l := crumbOf(d.view(), "db-w"); !strings.Contains(l, "· role …") || strings.Contains(d.view(), "unknown") {
		t.Errorf("header %q while the call runs, want role … and no unknown", l)
	}
	close(h.release)
	d.settleAll()
	if l := crumbOf(d.view(), "db-w"); !strings.Contains(l, "· Writer") {
		t.Errorf("header %q once the call ends, want Writer", l)
	}
}

func TestRolesReadBeforeAFailureStillShow(t *testing.T) {
	f := clusterFake(member("db-w", "c1"), member("db-x", "c1"))
	f.Errs = map[string]error{"ClusterRoles": &aws.Error{Kind: aws.KindThrottled, Op: "rds:DescribeDBClusters"}}
	d := open(t, f) // opens db-w, first by identifier
	v := d.view()
	if l := crumbOf(v, "db-w"); !strings.Contains(l, "· Writer") || strings.Contains(v, "role unknown:") {
		t.Errorf("header %q, want Writer and no note: its role was read before the failure\n%s", l, v)
	}
	d.send(press("esc"))
	d.send(press("down"))
	d.send(press("enter"))
	d.settleAll()
	if v := d.view(); !strings.Contains(crumbOf(v, "db-x"), "· role unknown") || !strings.Contains(v, "role unknown: ") {
		t.Errorf("db-x, not read, want role unknown with the reason:\n%s", v)
	}
}

func TestEscOnTheListLeavesTheRolesCallRunning(t *testing.T) {
	f := clusterFake(member("db-w", "c1"))
	h := heldRoles{Fake: f, release: make(chan struct{})}
	d := driveConfig(t, f, func(c *Config) { c.Instances = h })
	d.settle()
	d.send(press("/"))
	d.send(tea.KeyPressMsg{Code: 'w', Text: "w"})
	d.send(press("enter"))
	d.send(press("esc")) // only the roles call is in flight: Esc clears the filter
	if d.m.list.filter != "" {
		t.Errorf("filter %q after Esc, want it cleared: the roles call isn't one Esc cancels", d.m.list.filter)
	}
	close(h.release)
	d.settleAll()
	d.send(press("enter"))
	d.settleAll()
	if v := d.view(); !strings.Contains(crumbOf(v, "db-w"), "· Writer") || strings.Contains(v, "canceled") {
		t.Errorf("after Esc, want the roles call to finish and show Writer:\n%s", v)
	}
}

func TestEscCancelsARelistingButNotTheRolesCall(t *testing.T) {
	f := clusterFake(member("db-w", "c1"))
	h := heldRoles{Fake: f, release: make(chan struct{})}
	d := driveConfig(t, f, func(c *Config) { c.Instances = h })
	d.settle() // the roles call starts, held
	f.Block = make(chan struct{})
	d.send(press("r")) // a listing in flight too
	d.send(press("esc"))
	if !d.m.list.cancelled {
		t.Error("Esc didn't cancel the relisting (AC17)")
	}
	if _, ok := d.m.fetches[d.m.roles.id]; !ok {
		t.Fatal("Esc cancelled the roles call along with the listing")
	}
	close(f.Block) // the fake's own ClusterRoles waits on it too
	close(h.release)
	d.settleAll()
	if w, ok := d.m.roles.writer["db-w"]; !ok || !w || d.m.roles.err != nil {
		t.Errorf("roles %v, err %v after Esc, want db-w the writer and no error", d.m.roles.writer, d.m.roles.err)
	}
}

// heldList is a fake whose List gives its first page, then waits for
// release before the rest.
type heldList struct {
	*awstest.Fake
	release chan struct{}
}

func (h heldList) List(ctx context.Context, page func(aws.Page) error) (int, error) {
	if err := page(aws.Page{Instances: h.Pages[0]}); err != nil {
		return 0, err
	}
	select {
	case <-h.release:
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	for _, p := range h.Pages[1:] {
		if err := page(aws.Page{Instances: p}); err != nil {
			return 0, err
		}
	}
	return 0, nil
}

func TestHeaderShowsNoRoleWhileInstanceIsLookedUp(t *testing.T) {
	f := clusterFake()
	f.Pages = nil
	f.Described = map[string]aws.Instance{"db-w": member("db-w", "c1")}
	f.Block = make(chan struct{})
	d := driveConfig(t, f, func(c *Config) { c.Instance = "db-w" })
	waitFor(t, func() bool { return f.Calls("Describe") == 1 })
	if l := line(d.view(), "db-w"); strings.Contains(l, "Instance") || strings.Contains(l, "role") {
		t.Errorf("header %q while Describe runs, want no role: it isn't known yet", l)
	}
	close(f.Block)
	d.settleAll()
	if l := crumbOf(d.view(), "db-w"); !strings.Contains(l, "· Writer") {
		t.Errorf("header %q once known, want Writer", l)
	}
}

func TestMemberOpenedWhileListingLoadsShowsRolePending(t *testing.T) {
	f := clusterFake(member("db-w", "c1"))
	f.Pages = append(f.Pages, []aws.Instance{viewInst()})
	h := heldList{Fake: f, release: make(chan struct{})}
	defer close(h.release)
	d := driveConfig(t, f, func(c *Config) { c.Instances = h })
	waitFor(t, func() bool { d.next(); return len(d.m.list.rows) == 1 })
	d.send(press("enter"))
	if v := d.view(); !strings.Contains(crumbOf(v, "db-w"), "· role …") || strings.Contains(v, "unknown") {
		t.Errorf("member opened while the listing loads, want role … and no unknown:\n%s", v)
	}
	d.send(press("esc")) // back to the list
	d.send(press("esc")) // cancels the listing, if leaving the view didn't
	d.send(press("enter"))
	d.settleAll()
	v := d.view()
	if !strings.Contains(crumbOf(v, "db-w"), "· role unknown") || !strings.Contains(v, "role unknown: listing cancelled") {
		t.Errorf("after the listing was cancelled, want role unknown with the reason (FB1):\n%s", v)
	}
	if c := f.ClusterCalls(); len(c) != 0 {
		t.Errorf("ClusterRoles calls %q, want none: the listing never ended", c)
	}
}

func TestRoleShowsAt80ColumnsWithLongIDAndVersion(t *testing.T) {
	i := member("orders-reporting-reader-0001", "c1")
	i.Engine, i.EngineVersion, i.Class = "aurora-mysql", "8.0.mysql_aurora.3.05.2", "db.r6g.2xlarge"
	f := clusterFake(i)
	f.Clusters[""] = map[string]bool{i.ID: false}
	d := open(t, f)
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	if l := line(d.view(), i.ID); !strings.Contains(l, "· Reader") || lipgloss.Width(l) > 80 {
		t.Errorf("header %q at 80 columns, want the role kept and the line within 80 (B13)", l)
	}
}

// A standalone instance has no role worth naming: the breadcrumb leaves
// it out rather than repeat "Instance" (B13).
func TestStandaloneInstanceShowsNoRole(t *testing.T) {
	i := viewInst()
	i.EngineVersion = "16.3"
	d := open(t, clusterFake(i))
	h := crumbOf(d.view(), i.ID)
	if !strings.Contains(h, "postgres 16.3") || strings.Contains(h, "Instance") || strings.Contains(h, "role") {
		t.Errorf("header %q, want the engine version and no role (B13)", h)
	}
}

// crumbOf is the breadcrumb line naming id, as text: "id · …", or
// "id / <tab> …" once the open tab's place follows it (R2 spec §4).
func crumbOf(v, id string) string {
	for _, l := range strings.Split(v, "\n") {
		p := plain(l)
		if strings.Contains(p, " "+id+" ·") || strings.Contains(p, " "+id+" /") {
			return p
		}
	}
	return ""
}
