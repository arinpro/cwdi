package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
)

// rolesState is what the session knows of cluster members' roles: from
// the last listing, or from the --instance open (R1b B13, ADR 0014).
// View refreshes never touch it (B14).
type rolesState struct {
	// id is the call in flight, or noFetch.
	id int
	// writer is each member's role by instance identifier: true for the
	// writer, false for a reader.
	writer map[string]bool
	// err is why the last call failed, if it did (FB1).
	err error
}

// rolesResult is ClusterRoles' answer.
type rolesResult struct {
	writer map[string]bool
	err    error
}

// fetchRoles asks for cluster members' roles: every cluster's with
// cluster "", else that one's. It replaces any call in flight.
func (m *Model) fetchRoles(cluster string) tea.Cmd {
	m.cancelRoles()
	instances := m.cfg.Instances
	var cmd tea.Cmd
	m.roles.id, cmd = m.fetch(func(ctx context.Context) tea.Msg {
		w, err := instances.ClusterRoles(ctx, cluster)
		return rolesResult{writer: w, err: err}
	})
	return cmd
}

// cancelRoles cancels the roles call in flight, if any, and forgets what
// is known: a new listing replaces it.
func (m *Model) cancelRoles() {
	if cancel, ok := m.fetches[m.roles.id]; ok {
		cancel()
		delete(m.fetches, m.roles.id)
	}
	m.roles = rolesState{id: noFetch}
}

// roleText is i's role as the header shows it. Outside a cluster it comes
// from the listing: Replica or Instance. A member's comes from
// DescribeDBClusters; while that's pending, or when it failed or didn't
// name the member, the role is unknown, and roleNote says why.
func (m *Model) roleText(i aws.Instance) string {
	switch {
	case i.Cluster == "" && i.ReplicaOf != "":
		return "Replica"
	case i.Cluster == "":
		return "Instance"
	case m.roles.id != noFetch:
		return "role …"
	}
	if w, ok := m.roles.writer[i.ID]; ok {
		if w {
			return "Writer"
		}
		return "Reader"
	}
	return "role unknown"
}

// roleNote is why a cluster member's role is unknown when the call
// failed, naming a denied action (FB1, AC22); "" otherwise. It has its own
// line, so it isn't cut off with the header at 80 columns.
func (m *Model) roleNote(i aws.Instance) string {
	if i.Cluster == "" || m.roles.id != noFetch || m.roles.err == nil {
		return ""
	}
	if _, ok := m.roles.writer[i.ID]; ok {
		return "" // read on a page before the failure
	}
	return "role unknown: " + shortError(m.roles.err)
}
