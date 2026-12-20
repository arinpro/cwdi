package cli

import (
	"strings"
	"testing"
	"time"
)

// FuzzParse checks Parse never panics, and that whatever it accepts is
// valid: a window from a minute to 9999 weeks or a fixed range that ends
// after it starts and no later than now, and a refresh of zero or at least
// MinRefresh.
func FuzzParse(f *testing.F) {
	for _, s := range []string{"", "--window 7d", "--window 9999w", "--refresh 30s", "--refresh 1s", "--nope", "x",
		"--instance a --profile b", "--from 2026-12-18T14:00:00 --to 2026-12-18T15:00:00Z", "--utc --from 2026-12-18T14:00:00 --to 2026-12-18T15:00:00"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line string) {
		args := strings.Fields(line)
		o, err := Parse(args, Env{Now: func() time.Time { return testNow }, Local: plus4})
		if err != nil {
			return
		}
		r := o.Range
		switch {
		case r.IsFixed() && (!r.From.Before(r.To) || r.To.After(testNow)):
			t.Errorf("Parse(%q) accepted range %+v", line, r)
		case !r.IsFixed() && (r.Span < time.Minute || r.Span > 9999*7*24*time.Hour):
			t.Errorf("Parse(%q) accepted window %v", line, r.Span)
		}
		if o.Refresh != 0 && o.Refresh < MinRefresh {
			t.Errorf("Parse(%q) accepted refresh %v", line, o.Refresh)
		}
	})
}
