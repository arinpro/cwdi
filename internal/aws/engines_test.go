package aws

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// namesFixture is what Performance Insights lists for one engine (#37):
// ListAvailableResourceMetrics for the SQL statistics and
// ListAvailableResourceDimensions for db.load, as the API returned them.
type namesFixture struct {
	Metrics struct {
		Metrics []struct{ Metric string }
	}
	Dimensions struct {
		MetricDimensions []struct {
			Metric string
			Groups []struct {
				Group      string
				Dimensions []struct{ Identifier string }
			}
		}
	}
}

// statistics are the fixture's SQL statistic names, without the ".avg"
// statistic function, as StatNames holds them.
func (f namesFixture) statistics() map[string]bool {
	got := map[string]bool{}
	for _, m := range f.Metrics.Metrics {
		got[strings.TrimSuffix(m.Metric, ".avg")] = true
	}
	return got
}

// dimensions maps each db.load dimension group to its dimensions.
func (f namesFixture) dimensions() map[string]map[string]bool {
	got := map[string]map[string]bool{}
	for _, md := range f.Dimensions.MetricDimensions {
		if md.Metric != "db.load" {
			continue
		}
		for _, g := range md.Groups {
			ids := map[string]bool{}
			for _, d := range g.Dimensions {
				ids[d.Identifier] = true
			}
			got[g.Group] = ids
		}
	}
	return got
}

// The engine table holds the names AWS really uses for each engine,
// captured from a real instance of each (spec AC11, #37): every statistic
// cwdi asks for exists, the fallback groups are the ones the engine
// lists, and every dimension cwdi reads from a group is in it.
func TestEngineTableMatchesRealNames(t *testing.T) {
	for _, engine := range []string{"postgres", "aurora-postgresql", "mysql", "mariadb", "aurora-mysql", "oracle-se2", "sqlserver-ex"} {
		t.Run(engine, func(t *testing.T) {
			var f namesFixture
			if err := json.Unmarshal(readFixture(t, "pi/names-"+engine+".json"), &f); err != nil {
				t.Fatal(err)
			}
			e, ok := EngineFor(engine)
			if !ok {
				t.Fatalf("EngineFor(%q) = false, want the engine", engine)
			}
			stats := f.statistics()
			for _, name := range []string{e.Stats.Calls, e.Stats.Rows, e.Stats.Latency} {
				if name != "" && !stats[name] {
					t.Errorf("statistic %q isn't one %s lists", name, engine)
				}
			}
			dims := f.dimensions()
			if _, ok := dims[e.TopSQLGroup]; !ok {
				t.Errorf("TopSQLGroup %q isn't a group %s lists", e.TopSQLGroup, engine)
			}
			var listed []Group
			for _, g := range allGroups {
				if _, ok := dims[groups[g].pi]; ok {
					listed = append(listed, g)
				}
			}
			if !slices.Equal(e.Groups, listed) {
				t.Errorf("fallback groups = %v, want the %v %s lists", e.Groups, listed, engine)
			}
			for _, g := range listed {
				d := groups[g]
				for _, id := range []string{d.key, d.label, d.support} {
					if id != "" && !dims[d.pi][id] {
						t.Errorf("group %s has no dimension %q on %s", d.pi, id, engine)
					}
				}
			}
		})
	}
}
