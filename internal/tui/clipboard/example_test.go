package clipboard_test

import (
	"context"
	"errors"
	"fmt"

	"github.com/arinpro/cwdi/internal/tui/clipboard"
)

func ExampleCopier_Copy() {
	// Over SSH, cwdi leaves the copy to the terminal: the caller sends the
	// text as OSC 52 through its own output.
	env := map[string]string{"SSH_TTY": "/dev/pts/0"}
	c := clipboard.Copier{
		Env:      func(k string) string { return env[k] },
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
		Run:      func(context.Context, string, []string, string) error { return nil },
	}
	r := c.Copy(context.Background(), "SELECT 1")
	fmt.Println(r.Outcome == clipboard.OSC52)
	// Output: true
}
