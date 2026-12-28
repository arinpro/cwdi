package aws

import (
	"slices"
	"testing"
)

func listOf(names ...string) CounterList {
	l := CounterList{Names: map[string]bool{}}
	for _, n := range names {
		l.Names[n] = true
	}
	return l
}

func names(w Widget) []string {
	out := make([]string, 0, len(w.Series))
	for _, s := range w.Series {
		out = append(out, s.Name)
	}
	return out
}

var (
	testByVolume = Widget{Title: "EBS IO read operations by volume", Unit: UnitPerSecond, Series: []SeriesSpec{
		{Source: SourcePI, Name: "os.diskIO.<volume>.readIOsPS", Stat: "avg"},
	}}
	testNetwork = Widget{Title: "Network throughput", Unit: UnitBytesPerSecond, Series: []SeriesSpec{
		{Source: SourcePI, Name: "os.network.tx", Stat: "avg"},
		{Source: SourcePI, Name: "os.network.rx", Stat: "avg"},
	}}
	testFreeMemory = Widget{Title: "Free Memory", Unit: UnitBytes, Series: []SeriesSpec{
		{Source: SourceCloudWatch, Name: "FreeableMemory", Stat: "Average"},
	}}
)

func TestExpandPatternPerVolume(t *testing.T) {
	l := listOf("os.diskIO.nvme2n1.readIOsPS", "os.diskIO.nvme1n1.readIOsPS", "os.diskIO.readIOsPS",
		"os.diskIO.rdstemp.writeIOsPS", "os.diskIO.a.b.readIOsPS")
	shown := Expand([]Widget{testByVolume}, l)
	if len(shown) != 1 {
		t.Fatalf("Expand() = %d widgets, want 1", len(shown))
	}
	want := []string{"os.diskIO.nvme1n1.readIOsPS", "os.diskIO.nvme2n1.readIOsPS"}
	if got := names(shown[0]); !slices.Equal(got, want) {
		t.Errorf("series = %v, want one per listed volume, in order: %v", got, want)
	}
	if v := shown[0].Series[0].Volume; v != "nvme1n1" {
		t.Errorf("Volume = %q, want nvme1n1 for the legend", v)
	}
}

func TestExpandKeepsUnlistedSeries(t *testing.T) {
	// The console draws a table name whether the instance lists it or not
	// (Oracle's os.diskIO.readIOsPS isn't listed), and AWS accepts it.
	got := Expand([]Widget{testNetwork, testFreeMemory}, listOf("os.network.rx"))
	if !slices.Equal(names(got[0]), names(testNetwork)) || !slices.Equal(names(got[1]), names(testFreeMemory)) {
		t.Errorf("Expand() = %v, want every concrete series kept, listed or not", got)
	}
}

func TestExpandHidesNoWidget(t *testing.T) {
	got := Expand([]Widget{testNetwork, testByVolume, testFreeMemory}, listOf("os.network.tx"))
	if len(got) != 3 || got[1].Title != testByVolume.Title || len(got[1].Series) != 0 {
		t.Errorf("Expand() = %v, want all 3 in order, the per-volume one with no series", got)
	}
}

func TestExpandWithoutListLeavesPatternsEmpty(t *testing.T) {
	got := Expand([]Widget{testNetwork, testByVolume}, CounterList{ByTable: true})
	if len(got) != 2 || !slices.Equal(names(got[0]), names(testNetwork)) || len(got[1].Series) != 0 {
		t.Errorf("Expand() = %v, want the concrete widget whole and the pattern one empty", got)
	}
}

func TestExpandLeavesTheTableAlone(t *testing.T) {
	ws := []Widget{testByVolume}
	Expand(ws, listOf("os.diskIO.nvme1n1.readIOsPS"))
	if len(ws[0].Series) != 1 || ws[0].Series[0].Name != testByVolume.Series[0].Name {
		t.Errorf("Expand changed its input: %v", ws[0].Series)
	}
}
