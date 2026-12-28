package aws

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// realCounters is a family's counter list as a real instance listed it
// (testdata/pi/counters-<family>.json).
func realCounters(t *testing.T, family string) CounterList {
	t.Helper()
	var body struct{ Metrics []struct{ Metric string } }
	if err := json.Unmarshal(readFixture(t, "pi/counters-"+family+".json"), &body); err != nil {
		t.Fatal(err)
	}
	l := CounterList{Names: map[string]bool{}}
	for _, m := range body.Metrics {
		l.Names[m.Metric] = true
	}
	return l
}

// familyEngines is a real engine of each family, as the captures used.
var familyEngines = map[string]string{
	"postgres": "postgres", "aurora-postgresql": "aurora-postgresql", "mysql": "mysql",
	"mariadb": "mariadb", "aurora-mysql": "aurora-mysql", "oracle": "oracle-se2", "sqlserver": "sqlserver-ex",
}

// acceptedNames is the family's table names a real instance answered
// (testdata/pi/table-<family>.json), each with its statistic.
func acceptedNames(t *testing.T, family string) map[string]bool {
	t.Helper()
	var body struct{ Accepted []string }
	if err := json.Unmarshal(readFixture(t, "pi/table-"+family+".json"), &body); err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, n := range body.Accepted {
		out[n] = true
	}
	return out
}

// Every concrete Performance Insights name in the table is one AWS
// answered for a real instance of its family, listed or not (an unknown
// one fails its whole batch, T21), and every per-volume pattern matches
// a volume such an instance lists (T9).
func TestEngineTableNamesAcceptedByAWS(t *testing.T) {
	for _, family := range telemetryFamilies {
		t.Run(family, func(t *testing.T) {
			l, ok := realCounters(t, family), acceptedNames(t, family)
			ws := WidgetsFor(familyEngines[family])
			if len(ws) == 0 {
				t.Fatal("no widgets")
			}
			for _, w := range ws {
				for _, s := range w.Series {
					switch {
					case s.Stat == "":
						t.Errorf("%q: %s has no statistic", w.Title, s.Name)
					case s.Source != SourcePI:
					case s.pattern():
						if len(l.volumes(s)) == 0 {
							t.Errorf("%q: pattern %s matches no listed volume", w.Title, s.Name)
						}
					case !ok[s.Name+"."+s.Stat]:
						t.Errorf("%q: %s.%s is not a name AWS answered", w.Title, s.Name, s.Stat)
					}
				}
			}
		})
	}
}

// The console's default widget count per family, as Appendix A records
// it (corrected in #59).
func TestEngineTableOrderAndCounts(t *testing.T) {
	want := map[string]struct {
		n           int
		first, last string
	}{
		"postgres":          {19, "CPU Utilization", "Deadlocks"},
		"mysql":             {23, "CPU Utilization", "Bin log disk usage"},
		"mariadb":           {23, "CPU Utilization", "Bin log disk usage"},
		"aurora-postgresql": {18, "CPU Utilization", "Deadlocks"},
		"aurora-mysql":      {21, "CPU Utilization", "Deadlocks"},
		"oracle":            {14, "CPU Utilization", "Swapping"},
		"sqlserver":         {13, "CPU Utilization", "Deadlocks"},
	}
	for family, w := range want {
		ws := WidgetsFor(familyEngines[family])
		if len(ws) != w.n || ws[0].Title != w.first || ws[len(ws)-1].Title != w.last {
			t.Errorf("%s: %d widgets, %q to %q; want %d, %q to %q", family, len(ws), ws[0].Title, ws[len(ws)-1].Title, w.n, w.first, w.last)
		}
	}
}

func TestWidgetsForUnknownVersionUsesFamily(t *testing.T) {
	for _, engine := range []string{"oracle-ee", "oracle-se2-cdb", "sqlserver-se", "sqlserver-ee", "sqlserver-web"} {
		if len(WidgetsFor(engine)) == 0 {
			t.Errorf("WidgetsFor(%q) is empty, want its family's", engine)
		}
	}
}

func TestWidgetsForUnknownEngine(t *testing.T) {
	if ws := WidgetsFor("db2-se"); ws != nil {
		t.Errorf("WidgetsFor(db2-se) = %d widgets, want none", len(ws))
	}
}

func TestWidgetsForIsACopy(t *testing.T) {
	ws := WidgetsFor("postgres")
	ws[0].Series[0].Name = "changed"
	if WidgetsFor("postgres")[0].Series[0].Name == "changed" {
		t.Error("WidgetsFor shares the table: a caller's change reached it")
	}
}

func titles(ws []Widget) []string {
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = w.Title + fmt.Sprint(len(w.Series))
	}
	return out
}

func TestWidgetsForEditionsUseTheirFamilysTable(t *testing.T) {
	for engine, family := range map[string]string{
		"oracle-ee": "oracle", "oracle-se2-cdb": "oracle", "custom-oracle-ee": "oracle",
		"sqlserver-se": "sqlserver", "sqlserver-web": "sqlserver", "custom-sqlserver-web": "sqlserver",
		"mariadb": "mariadb",
	} {
		if got, want := titles(WidgetsFor(engine)), titles(WidgetsFor(familyEngines[family])); !slices.Equal(got, want) {
			t.Errorf("WidgetsFor(%q) = %v, want %s's %v", engine, got, family, want)
		}
	}
}

// realUnits is each counter's unit, as a real instance of the family
// listed it.
func realUnits(t *testing.T, family string) map[string]string {
	t.Helper()
	var body struct {
		Metrics []struct{ Metric, Unit string }
	}
	if err := json.Unmarshal(readFixture(t, "pi/counters-"+family+".json"), &body); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, m := range body.Metrics {
		out[m.Metric] = m.Unit
	}
	return out
}

// A counter AWS gives in KB is scaled to the bytes its widget shows, and
// no other is. AWS lists rdstemp.writeKbPS as "Per Second", so the name
// counts as well as the unit.
func TestEngineTableScalesKilobytes(t *testing.T) {
	for _, family := range telemetryFamilies {
		units := realUnits(t, family)
		for _, w := range WidgetsFor(familyEngines[family]) {
			for _, s := range w.Series {
				if s.Source != SourcePI || s.pattern() {
					continue
				}
				kb := units[s.Name] == "KB" || strings.Contains(s.Name, "Kb")
				if want := map[bool]float64{true: 1024, false: 0}[kb]; s.Scale != want {
					t.Errorf("%s %q: %s has Scale %v, want %v (AWS's unit %q)", family, w.Title, s.Name, s.Scale, want, units[s.Name])
				}
				if kb && w.Unit != UnitBytes && w.Unit != UnitBytesPerSecond {
					t.Errorf("%s %q: %s is scaled to bytes in a widget of %s", family, w.Title, s.Name, w.Unit)
				}
			}
		}
	}
}

// Telemetry asks CloudWatch for each table series as it stands, so a
// series named twice would be billed twice (R3 spec T13).
func TestEngineTableNamesEachCloudWatchSeriesOnce(t *testing.T) {
	for family, engine := range familyEngines {
		seen := map[CWMetric]bool{}
		for _, w := range WidgetsFor(engine) {
			for _, s := range w.Series {
				if s.Source != SourceCloudWatch {
					continue
				}
				m := CWMetric{Name: s.Name, Stat: s.Stat}
				if seen[m] {
					t.Errorf("%s names CloudWatch's %v twice", family, m)
				}
				seen[m] = true
			}
		}
	}
}
