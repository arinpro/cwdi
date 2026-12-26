package tui

import (
	"slices"
	"testing"

	"github.com/arinpro/cwdi/internal/aws"
)

func TestSQLSeriesUseTheDigestsFirstWords(t *testing.T) {
	v := &viewState{slice: aws.GroupSQL}
	v.load.data.BySlice = []aws.Series{{Key: "d1", Name: "SELECT name, email FROM customers WHERE id = ?"}}
	if got := labelsOf(v).series; got[0] != "SELECT name, email FROM" {
		t.Errorf("label %q, want the first words that fit %d cells", got[0], sqlLabelWidth)
	}
	v.load.data.BySlice[0].Name = "SELECT_a_very_long_function_name_that_never_ends()"
	if got := labelsOf(v).series[0]; len([]rune(got)) != sqlLabelWidth || got[len(got)-len("…"):] != "…" {
		t.Errorf("label %q, want a first word cut to %d cells with …", got, sqlLabelWidth)
	}
}

func TestRepeatedSeriesNamesGetDistinctLabelsAndColours(t *testing.T) {
	v := &viewState{slice: aws.GroupSQL}
	v.load.data.BySlice = []aws.Series{
		{Key: "d1", Name: "SELECT * FROM orders WHERE id = ?"},
		{Key: "d2", Name: "SELECT * FROM orders WHERE customer = ?"},
	}
	v.top.data = aws.Top{Partitions: []string{"SELECT * FROM orders WHERE customer = ?", "SELECT * FROM orders WHERE id = ?"}, PartitionKeys: []string{"d2", "d1"}}
	set := labelsOf(v)
	if set.series[0] == set.series[1] || set.series[1] != set.series[0]+" (2)" {
		t.Errorf("labels %q, want the second digest's marked (2)", set.series)
	}
	if !slices.Equal(set.parts, []string{set.series[1], set.series[0]}) {
		t.Errorf("rows' labels %q, want the chart's by key, %q", set.parts, set.series)
	}
	s := newStyles(newTheme(true))
	c := s.coloursFor(set.order)
	if c[set.series[0]].Render("x") == c[set.series[1]].Render("x") {
		t.Errorf("both digests drawn in one colour")
	}
}

func TestSameTextUnderTwoKeysIsTwoSeries(t *testing.T) {
	v := &viewState{slice: aws.GroupSQL}
	v.load.data.BySlice = []aws.Series{{Key: "d1", Name: "COMMIT"}, {Key: "d2", Name: "COMMIT"}}
	if got := labelsOf(v).series; !slices.Equal(got, []string{"COMMIT", "COMMIT (2)"}) {
		t.Errorf("labels %q, want one per digest", got)
	}
}

func TestWaitsLabelsAreTheSanitisedNames(t *testing.T) {
	v := &viewState{}
	v.load.data.BySlice = []aws.Series{{Name: "IO:DataFileRead"}, {Name: "Lock:\x1b[31m"}}
	if got := labelsOf(v).series; !slices.Equal(got, []string{"IO:DataFileRead", `Lock:\x1b[31m`}) {
		t.Errorf("labels %q, want the names, sanitised and not shortened", got)
	}
}
