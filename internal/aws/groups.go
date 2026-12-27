package aws

import "errors"

// Group is one of the seven ways R2 splits load: a chart's slice or a top
// table's tab (spec D1, D5). Its values are the tabs' fixed numbers, 1 to
// 7 (ADR 0018). The zero Group means the default: Waits for a slice, SQL
// for a tab, as in v0.1.0.
type Group int

// The seven groups, in tab order.
const (
	GroupSQL Group = iota + 1
	GroupWaits
	GroupHosts
	GroupUsers
	GroupSessionTypes
	GroupApplications
	GroupDatabases
)

// groupDims is how Performance Insights names a group and its dimensions,
// as RDS for PostgreSQL's responses name them.
type groupDims struct {
	// pi is the dimension group.
	pi string
	// key identifies a row or series, and is what a scope filters on: the
	// name, except for SQL, whose text isn't unique but whose digest is.
	key string
	// label is what the screen shows.
	label string
	// support is the id the console shows as Support ID, or "".
	support string
}

var groups = map[Group]groupDims{
	GroupSQL:          {pi: "db.sql_tokenized", key: "db.sql_tokenized.id", label: "db.sql_tokenized.statement"},
	GroupWaits:        {pi: groupWait, key: dimWaitName, label: dimWaitName},
	GroupHosts:        {pi: "db.host", key: "db.host.name", label: "db.host.name", support: "db.host.id"},
	GroupUsers:        {pi: "db.user", key: "db.user.name", label: "db.user.name", support: "db.user.id"},
	GroupSessionTypes: {pi: "db.session_type", key: "db.session_type.name", label: "db.session_type.name"},
	GroupApplications: {pi: "db.application", key: "db.application.name", label: "db.application.name"},
	GroupDatabases:    {pi: "db", key: "db.name", label: "db.name"},
}

// allGroups is every group, in tab order.
var allGroups = []Group{GroupSQL, GroupWaits, GroupHosts, GroupUsers, GroupSessionTypes, GroupApplications, GroupDatabases}

// slice returns g as a chart's slice: Waits when g is zero or unknown.
func (g Group) slice() groupDims {
	return groups[g.sliceGroup()]
}

// sliceGroup is g as a slice's Group: Waits when g is zero or unknown.
func (g Group) sliceGroup() Group {
	if _, ok := groups[g]; ok {
		return g
	}
	return GroupWaits
}

// tab returns g as a top table's tab: SQL when g is zero or unknown.
func (g Group) tab() Group {
	if _, ok := groups[g]; ok {
		return g
	}
	return GroupSQL
}

// ErrInvalidScope is Load's answer to a Scope that isn't the zero Scope
// but lacks a known Group or a Key. AWS rejects an empty filter value, so
// a row with an empty name can't be scoped; and the load is never drawn
// unscoped under a scope line.
var ErrInvalidScope = errors.New("a scope needs one of the seven groups and a row's key")

// Scope narrows a chart to one row of a tab (spec D9): Key is the row's
// Row.ID. The zero Scope is none.
type Scope struct {
	// Group is the tab the row is from; zero means no scope.
	Group Group
	// Key is the row's Row.ID: a name, or a digest's id on the SQL tab.
	Key string
	// SupportID is the row's Row.SupportID. When the group has one (hosts
	// and users) the scope filters on it, as two rows can share a name
	// (spec F7); otherwise on Key.
	SupportID string
}

// filter is the scope as a Performance Insights filter, or nil.
func (s Scope) filter() (map[string]string, error) {
	if s == (Scope{}) {
		return nil, nil
	}
	d, ok := groups[s.Group]
	if !ok || s.Key == "" {
		return nil, ErrInvalidScope
	}
	if d.support != "" && s.SupportID != "" {
		return map[string]string{d.support: s.SupportID}, nil
	}
	return map[string]string{d.key: s.Key}, nil
}
