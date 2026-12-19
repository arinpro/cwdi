package aws

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// enginesMarker comes right before the README's supported-engines table.
const enginesMarker = "<!-- supported-engines: checked by internal/aws/engines_readme_test.go -->"

// readmeEngines returns the RDS engine names in the README's table: every
// `code span` in its "RDS engine names" column, up to the first blank line.
func readmeEngines(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(string(b), enginesMarker)
	if !ok {
		t.Fatalf("README has no %q", enginesMarker)
	}
	table, _, _ := strings.Cut(strings.TrimLeft(after, "\n"), "\n\n")
	code := regexp.MustCompile("`([a-z0-9-]+)`")
	var names []string
	for _, row := range strings.Split(table, "\n") {
		cells := strings.Split(row, "|")
		if len(cells) < 4 { // | engine | names | ... |
			continue
		}
		for _, m := range code.FindAllStringSubmatch(cells[2], -1) {
			names = append(names, m[1])
		}
	}
	slices.Sort(names)
	return names
}

// TestReadmeEnginesMatchSupportedEngines keeps the README's list of
// supported engines exactly the engines cwdi accepts, both ways.
func TestReadmeEnginesMatchSupportedEngines(t *testing.T) {
	want := slices.Sorted(maps.Keys(engines))
	if got := readmeEngines(t); !slices.Equal(got, want) {
		t.Errorf("README lists engines (the code spans in the table's second column, \"RDS engine names\")\n  %v\nwant exactly the supported engines\n  %v", got, want)
	}
}
