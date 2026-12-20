package cli_test

import (
	"fmt"
	"time"

	"github.com/arinpro/cwdi/internal/cli"
)

func ExampleParse() {
	env := cli.Env{
		Now:   func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC) },
		Local: time.UTC,
	}
	o, err := cli.Parse([]string{"--instance", "orders-db", "--window", "90m", "--refresh", "1m"}, env)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(o.Instance, o.Range.Name(), o.Refresh)

	o, _ = cli.Parse([]string{"--from", "2026/12/18 14:00:00", "--to", "2026/12/18 15:00:00"}, env)
	fmt.Println(o.Range.IsFixed(), o.Range.Length())

	_, err = cli.Parse([]string{"--refresh", "5s"}, env)
	fmt.Println(err)
	// Output:
	// orders-db 90m 1m0s
	// true 1h0m0s
	// --refresh 5s: must be at least 30s
}
