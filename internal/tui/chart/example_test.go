package chart_test

import (
	"fmt"
	"math"

	"github.com/arinpro/cwdi/internal/tui/chart"
)

// Load by wait over eight periods, one missing, against 2 vCPUs, in 16
// columns: a bar per period with a blank column after it. The missing
// fourth bar is marked ·; the vCPU line runs across it and the gaps, and
// breaks only where a load's block reaches its row.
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
	// |█ █ █ · █ █ █ ▄ |
}
