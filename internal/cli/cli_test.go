package cli

import (
	"errors"
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // zone data for the daylight-saving case, in the test binary only

	"github.com/arinpro/cwdi/internal/timerange"
)

// testNow is the injected clock: 2026-12-20 12:00 UTC.
var testNow = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

// plus4 is the injected local zone.
var plus4 = time.FixedZone("plus4", 4*3600)

func testEnv() Env { return Env{Now: func() time.Time { return testNow }, Local: plus4} }

func parse(t *testing.T, args ...string) (Options, error) {
	t.Helper()
	return Parse(args, testEnv())
}

func TestParseDefaultsTo3hWindowAndNoRefresh(t *testing.T) {
	got, err := parse(t)
	if err != nil {
		t.Fatalf("Parse() error = %v, want nil", err)
	}
	if got.Range != timerange.Relative(3*time.Hour) {
		t.Errorf("Range = %+v, want a relative 3h window", got.Range)
	}
	if got.UTC {
		t.Error("UTC = true, want false by default")
	}
	if got.Refresh != 0 {
		t.Errorf("Refresh = %v, want 0 (off)", got.Refresh)
	}
}

func TestParseWindowFlag(t *testing.T) {
	tests := map[string]time.Duration{
		"5m": 5 * time.Minute, "15m": 15 * time.Minute, "1h": time.Hour, "6h": 6 * time.Hour,
		"24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "90m": 90 * time.Minute, "2w": 14 * 24 * time.Hour,
	}
	for arg, span := range tests {
		got, err := parse(t, "--window", arg)
		if err != nil {
			t.Fatalf("Parse(--window %s) error = %v", arg, err)
		}
		if got.Range != timerange.Relative(span) {
			t.Errorf("Parse(--window %s).Range = %+v, want relative %v", arg, got.Range, span)
		}
	}
}

func TestParseRejectsMalformedWindow(t *testing.T) {
	for _, w := range []string{"1H", "", "0m", "10000m", "1h ", "1.5h", "1s"} {
		_, err := parse(t, "--window", w)
		if err == nil {
			t.Errorf("Parse(--window %q) error = nil, want an error", w)
			continue
		}
		if !strings.HasPrefix(err.Error(), "--window") || !strings.Contains(err.Error(), "<1-9999><m|h|d|w>") {
			t.Errorf("Parse(--window %q) error = %q, want it to name the flag and the accepted form", w, err)
		}
	}
}

func TestParseFromToReadsLocalOrUTC(t *testing.T) {
	from, to := "2026/12/18 14:00:00", "2026-12-18T15:00:00"
	got, err := parse(t, "--from", from, "--to", to)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	want := timerange.Fixed(time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC), time.Date(2026, 12, 18, 11, 0, 0, 0, time.UTC))
	if !got.Range.IsFixed() || !got.Range.From.Equal(want.From) || !got.Range.To.Equal(want.To) {
		t.Errorf("Parse(local) Range = %+v, want %+v", got.Range, want)
	}

	got, err = parse(t, "--utc", "--from", from, "--to", to)
	if err != nil {
		t.Fatalf("Parse(--utc) error = %v", err)
	}
	if !got.UTC || !got.Range.From.Equal(time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)) {
		t.Errorf("Parse(--utc) = UTC %v, From %v; want true, 14:00Z", got.UTC, got.Range.From)
	}

	// An offset wins over the zone.
	got, err = parse(t, "--from", "2026-12-18T14:00:00Z", "--to", "2026-12-18T15:00:00Z")
	if err != nil || !got.Range.From.Equal(time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)) {
		t.Errorf("Parse(offsets) = %+v, %v", got.Range, err)
	}
}

func TestParseRefusesB3Cases(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"only --from", []string{"--from", "2026/12/18 14:00:00"}, "--from and --to go together"},
		{"only --to", []string{"--to", "2026/12/18 14:00:00"}, "--from and --to go together"},
		{"with --window", []string{"--window", "1h", "--from", "2026/12/18 14:00:00", "--to", "2026/12/18 15:00:00"}, "--window can't be used with --from and --to"},
		{"start not before end", []string{"--from", "2026/12/18 15:00:00", "--to", "2026/12/18 15:00:00"}, "--from must be before --to"},
		{"end in the future", []string{"--from", "2026/12/20 15:00:00", "--to", "2026/12/20 17:00:00"}, "--to is in the future"},
		{"malformed --from", []string{"--from", "yesterday", "--to", "2026/12/18 15:00:00"}, "--from"},
		{"malformed --to", []string{"--from", "2026/12/18 14:00:00", "--to", "2026-W51"}, "--to"},
		{"year out of range", []string{"--from", "0001/01/01 00:00:00", "--to", "2026/12/18 15:00:00"}, "--from"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parse(t, tc.args...)
			var ue *UsageError
			if !errors.As(err, &ue) {
				t.Fatalf("Parse(%q) error = %v, want a *UsageError", tc.args, err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Parse(%q) error = %q, want it to contain %q", tc.args, err, tc.want)
			}
		})
	}
}

func TestParseRefusesNonexistentLocalTime(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	env := testEnv()
	env.Local = ny
	// New York's clocks jumped from 02:00 to 03:00 on 2026-03-08.
	_, err = Parse([]string{"--from", "2026/03/08 02:30:00", "--to", "2026/03/08 04:00:00"}, env)
	if err == nil || !strings.Contains(err.Error(), "daylight-saving") {
		t.Errorf("Parse() error = %v, want the daylight-saving gap named", err)
	}
}

func TestParseFutureEndUsesInjectedClock(t *testing.T) {
	// 13:00 UTC is in the future only for a clock at 12:00 UTC.
	args := []string{"--utc", "--from", "2026/12/20 11:00:00", "--to", "2026/12/20 13:00:00"}
	if _, err := parse(t, args...); err == nil {
		t.Fatal("Parse() accepted an end after the injected now")
	}
	env := testEnv()
	env.Now = func() time.Time { return testNow.Add(2 * time.Hour) }
	if _, err := Parse(args, env); err != nil {
		t.Errorf("Parse() with a later clock error = %v", err)
	}
}

func TestParseRejectsRefreshUnder30s(t *testing.T) {
	for _, d := range []string{"5s", "29s", "29.9s", "0s", "-1m"} {
		_, err := parse(t, "--refresh", d)
		if err == nil {
			t.Errorf("Parse(--refresh %s) error = nil, want an error", d)
			continue
		}
		if !strings.Contains(err.Error(), "30s") {
			t.Errorf("Parse(--refresh %s) error = %q, want it to name the 30s minimum", d, err)
		}
	}
}

func TestParseAcceptsRefreshOf30sOrMore(t *testing.T) {
	for _, tc := range []struct {
		arg  string
		want time.Duration
	}{{"30s", 30 * time.Second}, {"1m", time.Minute}, {"2m30s", 150 * time.Second}} {
		got, err := parse(t, "--refresh", tc.arg)
		if err != nil {
			t.Fatalf("Parse(--refresh %s) error = %v", tc.arg, err)
		}
		if got.Refresh != tc.want {
			t.Errorf("Parse(--refresh %s).Refresh = %v, want %v", tc.arg, got.Refresh, tc.want)
		}
	}
}

func TestParseRejectsMalformedRefresh(t *testing.T) {
	for _, d := range []string{"30", "soon", "1x"} {
		if _, err := parse(t, "--refresh", d); err == nil {
			t.Errorf("Parse(--refresh %q) error = nil, want an error", d)
		}
	}
}

func TestParseChartsFlag(t *testing.T) {
	for _, tc := range []struct {
		args   []string
		blocks bool
	}{{nil, false}, {[]string{"--charts", "braille"}, false}, {[]string{"--charts", "blocks"}, true}} {
		got, err := parse(t, tc.args...)
		if err != nil {
			t.Fatalf("Parse(%q) error = %v", tc.args, err)
		}
		if got.BlockCharts != tc.blocks {
			t.Errorf("Parse(%q).BlockCharts = %v, want %v (R3 spec T7)", tc.args, got.BlockCharts, tc.blocks)
		}
	}
	for _, v := range []string{"", "Blocks", "lines"} {
		_, err := parse(t, "--charts", v)
		var ue *UsageError
		if !errors.As(err, &ue) || !strings.Contains(ue.Msg, "braille or blocks") {
			t.Errorf("Parse(--charts %q) error = %v, want a *UsageError naming braille or blocks", v, err)
		}
	}
}

func TestParseKeepsProfileRegionAndInstance(t *testing.T) {
	got, err := parse(t, "--profile", "prod", "--region", "eu-west-1", "--instance", "db-1")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if got.Profile != "prod" || got.Region != "eu-west-1" || got.Instance != "db-1" {
		t.Errorf("Parse() = %+v, want profile prod, region eu-west-1, instance db-1", got)
	}
}

func TestParseRecognisesVersionAndHelp(t *testing.T) {
	for _, tc := range []struct {
		arg           string
		version, help bool
	}{{"--version", true, false}, {"--help", false, true}, {"-h", false, true}} {
		got, err := parse(t, tc.arg)
		if err != nil {
			t.Fatalf("Parse(%s) error = %v", tc.arg, err)
		}
		if got.Version != tc.version || got.Help != tc.help {
			t.Errorf("Parse(%s) = Version %v, Help %v; want %v, %v", tc.arg, got.Version, got.Help, tc.version, tc.help)
		}
	}
}

func TestParseRejectsUnknownFlagAndPositionalArgs(t *testing.T) {
	for _, args := range [][]string{{"--nope"}, {"db-1"}, {"--window", "1h", "extra"}} {
		if _, err := parse(t, args...); err == nil {
			t.Errorf("Parse(%q) error = nil, want an error", args)
		}
	}
}

func TestParseReturnsUsageErrorForInvalidInput(t *testing.T) {
	for _, args := range [][]string{{"--nope"}, {"--window", "2x"}, {"--refresh", "5s"}, {"extra"}} {
		_, err := parse(t, args...)
		var ue *UsageError
		if !errors.As(err, &ue) {
			t.Errorf("Parse(%q) error = %v (%T), want a *UsageError", args, err, err)
		}
	}
}

func TestUsageNamesEveryFlag(t *testing.T) {
	var b strings.Builder
	Usage(&b)
	for _, f := range []string{"--profile", "--region", "--instance", "--window", "--from", "--to", "--utc", "--refresh", "--charts", "--version", "--help"} {
		if !strings.Contains(b.String(), f) {
			t.Errorf("Usage() doesn't mention %s:\n%s", f, b.String())
		}
	}
}
