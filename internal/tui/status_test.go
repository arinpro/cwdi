package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

// clockAt makes the model's clock read testNow plus d from now on.
func (d *driver) clockAt(after time.Duration) {
	d.m.cfg.Now = func() time.Time { return testNow.Add(after) }
}

func TestFreshnessCountsUp(t *testing.T) {
	d := open(t, hourFake())
	d.resize(120, 40)
	for _, s := range []struct {
		after time.Duration
		want  string
	}{{12 * time.Second, "● 12s ago"}, {75 * time.Second, "● 1m ago"}, {2*time.Hour + time.Minute, "● 2h ago"}} {
		d.clockAt(s.after)
		d.send(clockMsg{})
		if bar := plain(lastLine(d.view())); !strings.Contains(bar, s.want) || strings.Contains(bar, "next in") {
			t.Errorf("after %v: key bar %q, want %q and no next refresh (auto-refresh is off)", s.after, bar, s.want)
		}
	}

	d = openConfig(t, hourFake(), func(c *Config) { c.Refresh = time.Minute })
	d.resize(120, 40)
	d.clockAt(12 * time.Second)
	d.send(clockMsg{})
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "● 12s ago · next in 48s") {
		t.Errorf("with --refresh 1m: key bar %q, want 12s ago · next in 48s", bar)
	}
	d.resize(80, 24)
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "● 12s") || strings.Contains(bar, "next in") {
		t.Errorf("at 80 columns: key bar %q, want the short ● 12s", bar)
	}
}

func TestStaleDataShowsInTheKeyBar(t *testing.T) {
	f := hourFake()
	d := open(t, f)
	d.resize(120, 40)
	f.Errs = map[string]error{"TopSQL": &aws.Error{Kind: aws.KindThrottled, Op: "pi:DescribeDimensionKeys"}}
	d.clockAt(2 * time.Minute)
	d.send(press("r"))
	d.settleAll()
	bar := plain(lastLine(d.view()))
	if !strings.Contains(bar, "▲ refresh failed (throttled) · data 2m old") {
		t.Errorf("key bar %q, want the failed refresh and the data's age", bar)
	}
}

func TestClockStopsWhenTheViewIsLeft(t *testing.T) {
	d := open(t, hourFake())
	if _, cmd := d.m.Update(clockMsg{}); cmd == nil {
		t.Fatal("on the view, a clock tick scheduled no next one")
	}
	d.send(press("esc"))
	d.settleAll()
	if _, cmd := d.m.Update(clockMsg{}); cmd != nil {
		t.Error("on the list, a clock tick scheduled another: the clock runs only on a view")
	}
}

func TestNoticeShowsThenExpires(t *testing.T) {
	tools := &copyTools{found: true}
	d := openDetail(t, fakeDetail(), func(c *Config) { c.Copier = tools.copier() })
	d.resize(120, 40)
	d.send(press("y"))
	d.drain()
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "✓ "+copiedText) {
		t.Fatalf("key bar %q, want the copy confirmed", bar)
	}
	d.clockAt(2 * time.Second)
	d.send(clockMsg{})
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, copiedText) {
		t.Errorf("after 2s: key bar %q, want the confirmation still up", bar)
	}
	d.clockAt(4 * time.Second)
	d.send(clockMsg{})
	if bar := plain(lastLine(d.view())); strings.Contains(bar, copiedText) {
		t.Errorf("after 4s: key bar %q, want the confirmation gone", bar)
	}
}

func TestRangeAndZoneChangesAreConfirmed(t *testing.T) {
	d := open(t, hourFake())
	d.resize(120, 40)
	pick(d, 3*time.Hour)
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "✓ range 3h") {
		t.Errorf("key bar %q, want the new range confirmed", bar)
	}
	d.send(press("z"))
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "✓ times in UTC") {
		t.Errorf("key bar %q, want the zone confirmed", bar)
	}
	d.send(press("esc"))
	d.settleAll()
	d.send(press("z")) // the list confirms too, and the clock runs until it's gone
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "✓ times in local") {
		t.Errorf("list key bar %q, want the zone confirmed", bar)
	}
	if _, cmd := d.m.Update(clockMsg{}); cmd == nil {
		t.Error("on the list with a confirmation up, the clock stopped before it expired")
	}
}

func TestOneClockTickAtATime(t *testing.T) {
	d := open(t, hourFake())
	if _, cmd := d.m.Update(clockMsg{}); cmd == nil {
		t.Fatal("a clock tick on the view scheduled no next one")
	}
	// A tick is on its way: no other message may start a second one, or
	// the ticks would double each second.
	for _, msg := range []tea.Msg{press("down"), press("up"), tea.WindowSizeMsg{Width: 120, Height: 40}} {
		if _, cmd := d.m.Update(msg); cmd != nil {
			t.Errorf("%T with a tick on its way returned a command: a second clock", msg)
		}
	}
}

func TestRefusedCopyShowsAsAFailure(t *testing.T) {
	tools := &copyTools{env: map[string]string{"TERM_PROGRAM": "Apple_Terminal"}}
	d := openDetail(t, fakeDetail(), func(c *Config) { c.Copier = tools.copier() })
	d.send(press("y"))
	d.drain()
	bar := lastLine(d.view())
	if p := plain(bar); !strings.Contains(p, "copy failed") || strings.Contains(p, "✓") {
		t.Errorf("key bar %q, want copy failed without a tick", p)
	}
	if want := d.m.st.err.Render("copy failed"); !strings.Contains(bar, want) {
		t.Errorf("key bar %q lacks copy failed in the error colour", bar)
	}
	// The reason is too long for the key bar at 80 columns: the detail
	// keeps it, whole, until the next copy or the detail closes.
	d.clockAt(time.Minute)
	d.send(clockMsg{})
	reason := d.m.detail.notice
	if reason == "" || !strings.Contains(strings.Join(strings.Fields(plain(d.view())), " "), strings.Join(strings.Fields(sanitize.String(reason)), " ")) {
		t.Errorf("a minute later the detail lacks the whole reason %q:\n%s", reason, plain(d.view()))
	}
}

func TestKeptFilterKeepsItsEscInANarrowBar(t *testing.T) {
	d := openConfig(t, sortFake(), func(c *Config) { c.Refresh = time.Minute })
	d.resize(80, 24)
	d.send(press("/"))
	d.typeText("alpha")
	d.send(press("enter"))
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc clear filter") {
		t.Errorf("key bar %q, want esc clear filter kept while a filter is", bar)
	}
}

func TestKeysHoldStillAsTheAgeGrows(t *testing.T) {
	d := openConfig(t, hourFake(), func(c *Config) { c.Refresh = time.Minute })
	d.resize(120, 40)
	keys := func(after time.Duration) string {
		d.clockAt(after)
		d.send(clockMsg{})
		keys, _, found := strings.Cut(plain(lastLine(d.view())), "●")
		if !found {
			t.Fatalf("after %v the key bar has no age", after)
		}
		return strings.TrimRight(keys, " ")
	}
	if a, b := keys(9*time.Second), keys(10*time.Second); a != b {
		t.Errorf("the keys changed as the age grew a digit:\n%q\n%q", a, b)
	}
}

func TestInputHintsWinOverAConfirmation(t *testing.T) {
	d := open(t, hourFake())
	d.resize(80, 24)
	d.m.setFlash(copiedText, true) // the longest confirmation
	d.send(press("t"))
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc cancel") {
		t.Errorf("picker key bar %q, want its hints whole over the confirmation", bar)
	}
}

func TestUnclassifiedFailureGivesNoReason(t *testing.T) {
	f := hourFake()
	d := open(t, f)
	d.resize(120, 40)
	f.Errs = map[string]error{"TopSQL": errors.New("dial tcp: connection reset")}
	d.clockAt(2 * time.Minute)
	d.send(press("r"))
	d.settleAll()
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "▲ refresh failed · data 2m old") {
		t.Errorf("key bar %q, want the failure without a made-up reason", bar)
	}
}
