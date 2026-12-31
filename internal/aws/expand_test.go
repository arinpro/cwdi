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
		"os.diskIO.rdstemp.writeIOsPS", "os.diskIO.a.b.readIOsPS", "os.diskIO.nvme1n1.p1.readIOsPS")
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

func TestExpandVolumesInNameOrder(t *testing.T) {
	l := listOf("os.diskIO.nvme6n1.readIOsPS", "os.diskIO.nvme2n1.readIOsPS", "os.diskIO.nvme5n1.readIOsPS",
		"os.diskIO.nvme1n1.readIOsPS", "os.diskIO.nvme4n1.readIOsPS", "os.diskIO.nvme3n1.readIOsPS")
	want := []string{"nvme1n1", "nvme2n1", "nvme3n1", "nvme4n1", "nvme5n1", "nvme6n1"}
	// The list is a map: repeat so an unsorted expansion can't pass by luck.
	for range 20 {
		got := make([]string, 0, len(want))
		for _, s := range Expand([]Widget{testByVolume}, l)[0].Series {
			got = append(got, s.Volume)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("volumes = %v, want %v", got, want)
		}
	}
}

func TestExpandDrawsDevicesNotAggregates(t *testing.T) {
	// The real lists also hold filesystem and rdsdev (and rdsdbdata on
	// Oracle): the same disk's IO again, which the console doesn't draw.
	for family, want := range map[string][]string{"postgres": {"nvme1n1"}, "oracle": {"nvme1n1"}} {
		var got []string
		for _, s := range Expand([]Widget{testByVolume}, realCounters(t, family))[0].Series {
			got = append(got, s.Volume)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s volumes = %v, want %v", family, got, want)
		}
	}
	if got := Expand([]Widget{testByVolume}, listOf("os.diskIO.xvdf.readIOsPS"))[0].Series; len(got) != 1 {
		t.Errorf("Xen device: %v, want it drawn", got)
	}
}

func TestExpandKeepsThePatternsFields(t *testing.T) {
	w := Widget{Title: "KB by volume", Unit: UnitBytes, Series: kilobytes("os.diskIO.<volume>.readKb")}
	got := Expand([]Widget{w}, listOf("os.diskIO.nvme1n1.readKb"))[0].Series
	if len(got) != 1 || got[0].Scale != 1024 || got[0].Stat != "avg" {
		t.Errorf("series = %+v, want the pattern's statistic and Scale on each volume", got)
	}
}
