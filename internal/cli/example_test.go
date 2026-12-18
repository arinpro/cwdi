package cli_test

import (
	"fmt"

	"github.com/arinpro/cwdi/internal/cli"
)

func ExampleParse() {
	o, err := cli.Parse([]string{"--instance", "orders-db", "--window", "15m", "--refresh", "1m"})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(o.Instance, o.Window.Name, o.Window.Period, o.Refresh)

	_, err = cli.Parse([]string{"--refresh", "5s"})
	fmt.Println(err)
	// Output:
	// orders-db 15m 1s 1m0s
	// --refresh 5s: must be at least 30s
}

func ExampleParseWindow() {
	w, _ := cli.ParseWindow("7d")
	fmt.Println(w.Span, w.Period)
	// Output: 168h0m0s 1h0m0s
}
