package aws

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"testing"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"
)

// clusterFleet answers DescribeDBClusters with n clusters, each with a
// writer cN-w and a reader cN-r, honouring MaxRecords and Marker (offsets)
// and a DBClusterIdentifier filter.
func clusterFleet(t *testing.T, n int) *fixtureTransport {
	t.Helper()
	return &fixtureTransport{respond: func(op string, req *http.Request) *http.Response {
		if op != "DescribeDBClusters" {
			t.Errorf("unexpected operation %s", op)
			return reply(http.StatusBadRequest, "text/plain", nil)
		}
		form := formOf(t, req)
		start, _ := strconv.Atoi(form.Get("Marker")) // "" is the first page
		end := min(start+100, n)
		if id := form.Get("DBClusterIdentifier"); id != "" {
			k, _ := strconv.Atoi(strings.TrimPrefix(id, "c")) // checked by the tests
			start, end = k, k+1
		}
		var b strings.Builder
		b.WriteString(`<DescribeDBClustersResponse xmlns="http://rds.amazonaws.com/doc/2014-10-31/"><DescribeDBClustersResult><DBClusters>`)
		for i := start; i < end; i++ {
			fmt.Fprintf(&b, `<DBCluster><DBClusterIdentifier>c%d</DBClusterIdentifier><DBClusterMembers>`+
				`<DBClusterMember><DBInstanceIdentifier>c%d-w</DBInstanceIdentifier><IsClusterWriter>true</IsClusterWriter></DBClusterMember>`+
				`<DBClusterMember><DBInstanceIdentifier>c%d-r</DBInstanceIdentifier><IsClusterWriter>false</IsClusterWriter></DBClusterMember>`+
				`</DBClusterMembers></DBCluster>`, i, i, i)
		}
		b.WriteString(`</DBClusters>`)
		if form.Get("DBClusterIdentifier") == "" && end < n {
			fmt.Fprintf(&b, `<Marker>%d</Marker>`, end)
		}
		b.WriteString(`</DescribeDBClustersResult></DescribeDBClustersResponse>`)
		return rdsReply(http.StatusOK, []byte(b.String()))
	}}
}

func TestToInstanceReadsEngineVersionAndReplicaSource(t *testing.T) {
	got := toInstance(rdstypes.DBInstance{
		Engine: awssdk.String("postgres"), EngineVersion: awssdk.String("16.3"),
		ReadReplicaSourceDBInstanceIdentifier: awssdk.String("orders-primary"),
	})
	if got.EngineVersion != "16.3" || got.ReplicaOf != "orders-primary" {
		t.Errorf("toInstance() = %+v, want version 16.3, replica of orders-primary", got)
	}
}

func TestClusterRolesPagesAllClusters(t *testing.T) {
	rt := clusterFleet(t, 150)
	got, err := newTestSession(t, rt).Instances().ClusterRoles(context.Background(), "")
	if err != nil {
		t.Fatalf("ClusterRoles() error = %v", err)
	}
	if len(got) != 300 || !got["c0-w"] || got["c0-r"] || !got["c149-w"] {
		t.Errorf("%d roles (c0-w %v, c0-r %v, c149-w %v); want 300, writers true", len(got), got["c0-w"], got["c0-r"], got["c149-w"])
	}
	if n := rt.count("DescribeDBClusters"); n != 2 {
		t.Errorf("%d calls, want 2 pages of 100 (ADR 0014)", n)
	}
	for _, req := range rt.reqs {
		if f := formOf(t, req); f.Get("MaxRecords") != "100" || f.Get("DBClusterIdentifier") != "" {
			t.Errorf("request %v, want MaxRecords 100 and no filter", f)
		}
	}
}

func TestClusterRolesFiltersToOneCluster(t *testing.T) {
	rt := clusterFleet(t, 150)
	got, err := newTestSession(t, rt).Instances().ClusterRoles(context.Background(), "c7")
	if err != nil {
		t.Fatalf("ClusterRoles() error = %v", err)
	}
	if want := map[string]bool{"c7-w": true, "c7-r": false}; !maps.Equal(got, want) {
		t.Errorf("ClusterRoles(c7) = %v, want %v", got, want)
	}
	if n := rt.count("DescribeDBClusters"); n != 1 || formOf(t, rt.reqs[0]).Get("DBClusterIdentifier") != "c7" {
		t.Errorf("%d calls, want 1 filtered to c7 (B14)", n)
	}
}

func TestClusterRolesDenialNamesTheAction(t *testing.T) {
	rt := &fixtureTransport{respond: func(string, *http.Request) *http.Response {
		return rdsReply(http.StatusForbidden, readFixture(t, "rds/error-access-denied-exception.xml"))
	}}
	_, err := newTestSession(t, rt).Instances().ClusterRoles(context.Background(), "")
	e, ok := errors.AsType[*Error](err)
	if !ok || e.Kind != KindDenied || e.Action != "rds:DescribeDBClusters" {
		t.Fatalf("error = %#v, want KindDenied naming rds:DescribeDBClusters (AC22)", err)
	}
}

func TestClusterRolesKeepsEarlierPagesWhenALaterOneFails(t *testing.T) {
	ok := clusterFleet(t, 150)
	rt := &fixtureTransport{respond: func(op string, req *http.Request) *http.Response {
		if formOf(t, req).Get("Marker") != "" {
			return rdsReply(http.StatusForbidden, readFixture(t, "rds/error-access-denied-exception.xml"))
		}
		return ok.respond(op, req)
	}}
	got, err := newTestSession(t, rt).Instances().ClusterRoles(context.Background(), "")
	if err == nil {
		t.Fatal("ClusterRoles() succeeded; want the second page's error")
	}
	if len(got) != 200 || !got["c0-w"] || !got["c99-w"] {
		t.Errorf("%d roles with the error, want the first page's 200", len(got))
	}
}

func TestToInstanceReadsAClusterReplicaSource(t *testing.T) {
	// A DB instance read replica of a Multi-AZ DB cluster names its source
	// cluster, not an instance, and isn't itself a cluster member.
	got := toInstance(rdstypes.DBInstance{
		Engine:                               awssdk.String("mysql"),
		ReadReplicaSourceDBClusterIdentifier: awssdk.String("orders-cluster"),
	})
	if got.ReplicaOf != "orders-cluster" || got.Cluster != "" {
		t.Errorf("toInstance() = %+v, want a replica of orders-cluster outside any cluster", got)
	}
}
