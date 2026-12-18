package sanitize_test

import (
	"fmt"

	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

// An instance name carrying an OSC 52 clipboard write is drawn as text,
// never acted on.
func ExampleString() {
	fmt.Println(sanitize.String("prod\x1b]52;c;ZXZpbA==\x07-db"))
	fmt.Println(sanitize.String("plain-db-1"))
	// Output:
	// prod\x1b]52;c;ZXZpbA==\x07-db
	// plain-db-1
}
