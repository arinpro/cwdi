package timerange

import (
	"errors"
	"fmt"
	"strconv"
	"time"
)

// units are the --window units, largest first so Name picks the largest
// that divides a span.
var units = [...]struct {
	letter byte
	d      time.Duration
}{{'w', week}, {'d', day}, {'h', time.Hour}, {'m', time.Minute}}

// maxCount is the largest number a window may have (spec B2).
const maxCount = 9999

// windowForm names what ParseWindow accepts, for its errors.
const windowForm = "<1-9999><m|h|d|w> (for example 30m, 3h, 2d or 1w)"

// ParseWindow parses a relative window: a whole number from 1 to 9999 and
// a unit, m, h, d or w (spec B2).
func ParseWindow(s string) (time.Duration, error) {
	bad := fmt.Errorf("%q isn't %s", s, windowForm)
	if len(s) < 2 {
		return 0, bad
	}
	digits, unit := s[:len(s)-1], s[len(s)-1]
	if len(digits) > 4 || digits[0] == '0' { // exactly <1-9999>, no padding
		return 0, bad
	}
	for _, c := range []byte(digits) {
		if c < '0' || c > '9' { // Atoi alone would also take a sign
			return 0, bad
		}
	}
	n, err := strconv.Atoi(digits)
	if err != nil || n < 1 || n > maxCount {
		return 0, bad
	}
	for _, u := range units {
		if u.letter == unit {
			return time.Duration(n) * u.d, nil
		}
	}
	return 0, bad
}

// Layouts ParseTime accepts. A form without an offset is a wall time, read
// in the zone the caller gives.
const (
	layoutSlash   = "2006/01/02 15:04:05"
	layoutLocal   = "2006-01-02T15:04:05"
	layoutRFC3339 = time.RFC3339
)

// The years ParseTime accepts. Far wider than any retention, so they refuse
// nothing useful; they keep zone arithmetic away from year 0 and leave the
// year four digits wide after any offset (spec threat model).
const (
	minYear = 1970
	maxYear = 9998
)

// errYear reports a time outside minYear to maxYear.
var errYear = fmt.Errorf("the year must be from %d to %d", minYear, maxYear)

// ParseTime parses an absolute time: YYYY/MM/DD hh:mm:ss, or RFC 3339 with
// or without the offset (spec B3). Without one, the time is read in loc. A
// local time that a daylight-saving change skipped is refused; one that
// happened twice is the earlier (FB7). Times outside the years 1970 to 9998
// are refused.
func ParseTime(s string, loc *time.Location) (time.Time, error) {
	t, err := parseTime(s, loc)
	if err != nil {
		return time.Time{}, err
	}
	if y := t.UTC().Year(); y < minYear || y > maxYear {
		return time.Time{}, errYear
	}
	return t, nil
}

func parseTime(s string, loc *time.Location) (time.Time, error) {
	if t, err := time.Parse(layoutRFC3339, s); err == nil {
		return t, nil
	}
	for _, layout := range []string{layoutSlash, layoutLocal} {
		// Parsed in UTC only to read the wall clock's fields.
		wall, err := time.Parse(layout, s)
		if err != nil {
			continue
		}
		if y := wall.Year(); y < minYear || y > maxYear { // before any zone arithmetic
			return time.Time{}, errYear
		}
		return inZone(wall, loc)
	}
	return time.Time{}, fmt.Errorf("%q isn't YYYY/MM/DD hh:mm:ss or RFC 3339 (for example 2026-12-18T14:00:00Z)", s)
}

// errSkipped reports a local time that a daylight-saving change skipped.
var errSkipped = errors.New("that local time doesn't exist (a daylight-saving gap)")

// inZone finds the instant whose wall clock in loc reads as wall does.
//
// time.Date can't be used: it moves a skipped time to a real one without
// saying so, and doesn't promise which of a repeated time's two instants it
// picks. So this tries each offset loc has in the days around the time,
// keeps the instants that read back as wall, and takes the earliest. (The
// probes run oldest first, so the first match is already the earliest;
// the comparison keeps that true if they're ever reordered.)
func inZone(wall time.Time, loc *time.Location) (time.Time, error) {
	var (
		found time.Time
		ok    bool
		tried = map[int]bool{}
	)
	// Zone offsets are within -12h to +14h of UTC, so probes a day either
	// side see the offset before and after any change near the time.
	for _, probe := range []time.Duration{-24 * time.Hour, 0, 24 * time.Hour} {
		_, offset := wall.Add(probe).In(loc).Zone()
		if tried[offset] {
			continue
		}
		tried[offset] = true
		t := wall.Add(-time.Duration(offset) * time.Second).In(loc)
		if sameWall(t, wall) && (!ok || t.Before(found)) {
			found, ok = t, true
		}
	}
	if !ok {
		return time.Time{}, errSkipped
	}
	return found, nil
}

func sameWall(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd &&
		a.Hour() == b.Hour() && a.Minute() == b.Minute() && a.Second() == b.Second() && a.Nanosecond() == b.Nanosecond()
}
