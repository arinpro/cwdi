package tui

import (
	"math"
	"slices"
	"strings"
	"testing"
)

// The console writes "< 0.01" for any load under a hundredth of a session,
// where two decimals would round it to 0.00 or up to 0.01.
func TestLoadTextMarksLoadsUnderAHundredth(t *testing.T) {
	for _, tc := range []struct {
		v    float64
		want string
	}{
		{0, "0.00"},
		{0.0009, "<0.01"},
		{0.0049, "<0.01"},
		{0.0099, "<0.01"},
		{0.01, "0.01"},
		{0.0486, "0.05"},
		{999.99, "999.99"},
		{1500, "1.5k"},
		{math.MaxFloat64, ">999k"},
	} {
		if got := loadText(tc.v); got != tc.want {
			t.Errorf("loadText(%v) = %q, want %q", tc.v, got, tc.want)
		}
	}
}

// The SQL detail's load row names the row's load as its Top SQL row does.
func TestDetailMarksALoadUnderAHundredth(t *testing.T) {
	f := fakeDetail()
	rows := slices.Clone(f.TopSQLResult.Rows)
	for i := range rows { // whichever row opens, its load is tiny
		rows[i].Total, rows[i].ByWait = 0.004, []float64{0.004, 0}
	}
	f.TopSQLResult.Rows = rows
	d := openDetail(t, f, func(*Config) {})
	if l := detailTop(t, d.view())[3]; !strings.HasPrefix(l, "<0.01 AAS") {
		t.Errorf("detail's load %q, want <0.01 AAS", l)
	}
}
