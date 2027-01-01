package chart_test

import (
	"fmt"
	"math"

	"github.com/arinpro/cwdi/internal/tui/chart"
)

// Load by wait over eight periods, one missing, against 2 vCPUs, in 16
// columns: a bar per period with a blank column after it. The missing
// fourth bar is blank, as on the console; the vCPU line runs across it
// and the gaps, and breaks only where a load's block reaches its row.
func ExamplePlot() {
	lines, _ := chart.Plot(chart.Spec{
		Width: 16, Height: 3, Line: 2,
		Series: []chart.Series{
			{Label: "CPU", Values: []float64{0.5, 1, 1.5, math.NaN(), 2, 2.5, 1, 0.5}},
			{Label: "IO:DataFileRead", Values: []float64{0.5, 0.5, 0.5, math.NaN(), 1, 0.5, 0, 0}},
		},
	})
	for _, l := range lines {
		fmt.Printf("|%s|\n", l)
	}
	// Output:
	// |        █ █     |
	// |──▄─█───█─█─────|
	// |█ █ █   █ █ █ ▄ |
}

// Two series over eight points in 8 cells by 2, each point's dots joined
// to the next; the fourth write is missing, so its line breaks there.
func ExampleLines() {
	lines, _, lo, hi := chart.Lines(chart.LineSpec{
		Width: 8, Height: 2,
		Series: []chart.Series{
			{Label: "read", Values: []float64{1, 2, 3, 4, 4, 3, 2, 1}},
			{Label: "write", Values: []float64{0, 0, 1, math.NaN(), 2, 2, 1, 0}},
		},
	})
	for _, l := range lines {
		fmt.Printf("|%s|\n", l)
	}
	fmt.Println(lo, hi)
	// Output:
	// | ⡠⠔⠉⢉⣢⣀ |
	// |⣊⡠⠂   ⠑⢕|
	// 0 4
}
