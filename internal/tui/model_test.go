package tui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
	"github.com/arinpro/cwdi/internal/timerange"
)

func testConfig(f *awstest.Fake) Config {
	return Config{
		Instances: f, Insights: f, VCPUs: f, CloudWatch: f, Events: f, Now: func() time.Time { return testNow },
		Region: "eu-west-1", Profile: "dev", Range: timerange.Relative(time.Hour), Location: time.UTC,
	}
}

// press builds the message Bubble Tea sends for a key press: "q", "?",
// "ctrl+c", "esc", "enter", "tab", "shift+tab", "up", "down", "left",
// "right", "pgup" or "pgdown".
func press(s string) tea.KeyPressMsg {
	switch s {
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	}
	r := []rune(s)[0]
	return tea.KeyPressMsg{Code: r, Text: s}
}

// sized returns a model already told its terminal is 100×30.
func sized(t *testing.T, c Config) *Model {
	t.Helper()
	m := New(c)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return m
}

// isQuit reports whether cmd is tea.Quit. It compares the functions
// rather than running cmd: some commands deliver only once (tea.Tick's
// timer starts when it's built), so running one here would steal the
// message from the driver that runs it next.
func isQuit(cmd tea.Cmd) bool {
	return cmd != nil && reflect.ValueOf(cmd).Pointer() == reflect.ValueOf(tea.Quit).Pointer()
}

// blockedListing starts a fetch that lists through f, which blocks until
// cancelled, and returns the command that runs it.
func blockedListing(m *Model, f *awstest.Fake) tea.Cmd {
	_, cmd := m.startFetch(func(ctx context.Context) tea.Msg {
		_, err := f.List(ctx, func(aws.Page) error { return nil })
		return err
	})
	return cmd
}

func TestQuitCancelsInFlightFetchesAndQuits(t *testing.T) {
	for _, k := range []string{"q", "ctrl+c"} {
		t.Run(k, func(t *testing.T) {
			f := &awstest.Fake{Block: make(chan struct{})}
			defer close(f.Block)
			m := sized(t, testConfig(f))
			done := runAsync(blockedListing(m, f))
			waitFor(t, func() bool { return f.Calls("List") == 1 })

			_, cmd := m.Update(press(k))
			if !isQuit(cmd) {
				t.Fatalf("Update(%s) didn't quit", k)
			}
			<-done // the listing returns once its context is cancelled
			if got := f.Cancelled(); got != 1 {
				t.Errorf("Cancelled() = %d after %s, want 1", got, k)
			}
		})
	}
}

func TestSpinnerShowsOnlyWhileFetching(t *testing.T) {
	f := &awstest.Fake{Block: make(chan struct{})}
	m := sized(t, testConfig(f))
	idle := m.View().Content

	cmd := blockedListing(m, f)
	if busy := m.View().Content; busy == idle || !strings.Contains(busy, m.spinner.View()) {
		t.Errorf("View() while fetching doesn't show the spinner:\n%s", busy)
	}
	close(f.Block)
	m.Update(cmd()) // the fetch's result arrives
	if got := m.View().Content; got != idle {
		t.Errorf("View() after the fetch =\n%s\nwant the idle view\n%s", got, idle)
	}
}

func TestSpinnerTicksOnlyWhileFetching(t *testing.T) {
	f := &awstest.Fake{}
	m := sized(t, testConfig(f))
	list := func(ctx context.Context) tea.Msg {
		_, err := f.List(ctx, func(aws.Page) error { return nil })
		return err
	}

	_, cmd := m.fetch(list)
	first, ok := cmd().(tea.BatchMsg)
	if !ok || len(first) != 2 {
		t.Fatalf("first fetch = %T, want a batch of the call and the spinner's tick", first)
	}
	var tick spinner.TickMsg
	var done []tea.Msg
	for _, cmd := range first {
		switch msg := cmd().(type) {
		case spinner.TickMsg:
			tick = msg
		default:
			done = append(done, msg)
		}
	}
	if _, second := m.fetch(list); !isDone(second()) {
		t.Error("a second fetch in flight started the spinner again, want only the call")
	}
	if _, cmd := m.Update(tick); cmd == nil {
		t.Error("tick while fetching returned no next tick")
	}

	m.cancelAll()
	if _, cmd := m.Update(tick); cmd != nil {
		t.Error("tick with nothing in flight returned a next tick, want the spinner to stop")
	}
	if len(done) != 1 {
		t.Errorf("first fetch's batch ran %d calls, want 1", len(done))
	}
}

func TestEscCancelsInFlightFetches(t *testing.T) {
	f := &awstest.Fake{Block: make(chan struct{})}
	defer close(f.Block)
	m := sized(t, testConfig(f))
	done := runAsync(blockedListing(m, f))
	waitFor(t, func() bool { return f.Calls("List") == 1 })

	if _, cmd := m.Update(press("esc")); isQuit(cmd) {
		t.Fatal("Esc quit, want it to cancel only")
	}
	<-done
	if got := f.Cancelled(); got != 1 {
		t.Errorf("Cancelled() = %d after Esc, want 1", got)
	}
}

func TestHeaderShowsEndpointOnlyWhenOverridden(t *testing.T) {
	c := testConfig(&awstest.Fake{})
	if got := sized(t, c).View().Content; strings.Contains(got, "endpoint") {
		t.Errorf("View() without an override mentions an endpoint:\n%s", got)
	}
	c.Endpoint = "https://127.0.0.1:9297"
	got := sized(t, c).View().Content
	if !strings.Contains(got, "endpoint: https://127.0.0.1:9297") {
		t.Errorf("View() with an override =\n%s\nwant it to show the endpoint", got)
	}
	for _, want := range []string{"eu-west-1", "dev", "1h"} {
		if !strings.Contains(got, want) {
			t.Errorf("View() header lacks %q:\n%s", want, got)
		}
	}
}

func TestHeaderNamesTheSDKDefaultWithoutAProfile(t *testing.T) {
	c := testConfig(&awstest.Fake{})
	c.Profile = ""
	if got := plain(sized(t, c).View().Content); !strings.Contains(got, "default (SDK)") {
		t.Errorf("View() without a profile =\n%s\nwant it to say \"default (SDK)\"", got)
	}
}

func TestHeaderSanitisesConfiguredStrings(t *testing.T) {
	for _, set := range []func(*Config, string){
		func(c *Config, s string) { c.Region = s },
		func(c *Config, s string) { c.Profile = s },
		func(c *Config, s string) { c.Endpoint = s },
	} {
		c := testConfig(&awstest.Fake{})
		set(&c, "evil\x1b]52;c;eA==\x07")
		if got := sized(t, c).View().Content; strings.Contains(got, "\x1b]52") {
			t.Errorf("View() passed an OSC 52 sequence through:\n%q", got)
		}
	}
}

func TestTooSmallTerminalShowsMessageAndResizeDoesNotRefetch(t *testing.T) {
	f := &awstest.Fake{}
	m := New(testConfig(f))
	for _, size := range []tea.WindowSizeMsg{{Width: 79, Height: 30}, {Width: 100, Height: 23}} {
		if _, cmd := m.Update(size); cmd != nil {
			t.Errorf("Update(%v) returned a command, want only a redraw", size)
		}
		if got := m.View().Content; !strings.Contains(got, "terminal too small (need 80×24)") {
			t.Errorf("View() at %dx%d =\n%s\nwant the too-small message", size.Width, size.Height, got)
		}
	}
	if _, cmd := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24}); cmd != nil {
		t.Error("growing to 80x24 returned a command, want only a redraw")
	}
	if got := m.View().Content; strings.Contains(got, "too small") {
		t.Errorf("View() at 80x24 still says too small:\n%s", got)
	}
	if n := f.Calls("List"); n != 0 {
		t.Errorf("resizing made %d List calls, want 0", n)
	}
}

func TestHelpTogglesWithQuestionMark(t *testing.T) {
	m := sized(t, testConfig(&awstest.Fake{}))
	short := m.View().Content
	m.Update(press("?"))
	full := m.View().Content
	if full == short || !strings.Contains(full, "quit") || !strings.Contains(full, "filter") {
		t.Errorf("View() after ? =\n%s\nwant the full key help", full)
	}
	m.Update(press("?"))
	if got := m.View().Content; got != short {
		t.Errorf("View() after ? twice =\n%s\nwant\n%s", got, short)
	}
}

func TestViewUsesTheAlternateScreen(t *testing.T) {
	if !sized(t, testConfig(&awstest.Fake{})).View().AltScreen {
		t.Error("View().AltScreen = false, want true (spec section 4)")
	}
}

// laterMsg arrives 100ms after a test program starts, once Bubble Tea has
// drawn a frame: it renders at a frame rate, not on every update.
type laterMsg struct{}

func later() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return laterMsg{} })
}

// panicky draws a frame, then panics, standing in for a bug in the UI.
type panicky struct{}

func (panicky) Init() tea.Cmd { return later() }
func (p panicky) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(laterMsg); ok {
		panic("boom")
	}
	return p, nil
}
func (panicky) View() tea.View {
	v := tea.NewView("x")
	v.AltScreen = true
	return v
}

func TestPanicInUpdateRestoresTerminalBeforeReturning(t *testing.T) {
	var out bytes.Buffer
	err := runProgram(context.Background(), panicky{}, tea.WithInput(strings.NewReader("")), tea.WithOutput(&out),
		tea.WithWindowSize(100, 30))
	if !errors.Is(err, tea.ErrProgramPanic) {
		t.Fatalf("runProgram() error = %v, want tea.ErrProgramPanic", err)
	}
	got := out.String()
	enter, leave := strings.LastIndex(got, "\x1b[?1049h"), strings.LastIndex(got, "\x1b[?1049l")
	if enter < 0 || leave < enter {
		t.Errorf("output doesn't leave the alternate screen after entering it (enter %d, leave %d):\n%q", enter, leave, got)
	}
	if !strings.Contains(got[max(leave, 0):], "\x1b[?25h") {
		t.Errorf("output doesn't show the cursor again after leaving the alternate screen:\n%q", got)
	}
}

// styled draws one coloured word and quits.
type styled struct{}

func (styled) Init() tea.Cmd { return later() }
func (s styled) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(laterMsg); ok {
		return s, tea.Quit
	}
	return s, nil
}
func (styled) View() tea.View {
	return tea.NewView(lipgloss.NewStyle().Foreground(lipgloss.Color("#ff0000")).Render("red"))
}

func TestNoColorTurnsOffColour(t *testing.T) {
	for _, tc := range []struct {
		name      string
		env       []string
		wantColor bool
	}{
		// The output is a buffer; colorprofile's TTY_FORCE makes it count
		// as the terminal it stands in for.
		{"colour terminal", []string{"TTY_FORCE=1", "TERM=xterm-256color", "COLORTERM=truecolor"}, true},
		{"NO_COLOR set", []string{"TTY_FORCE=1", "TERM=xterm-256color", "COLORTERM=truecolor", "NO_COLOR=1"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := runProgram(context.Background(), styled{}, tea.WithInput(strings.NewReader("")), tea.WithOutput(&out),
				tea.WithEnvironment(tc.env), tea.WithWindowSize(100, 30))
			if err != nil {
				t.Fatalf("runProgram() error = %v", err)
			}
			if got := strings.Contains(out.String(), "38;"); got != tc.wantColor {
				t.Errorf("output has a foreground colour = %v, want %v:\n%q", got, tc.wantColor, out.String())
			}
		})
	}
}

// runAsync runs cmd in a goroutine and closes the returned channel when it
// returns.
func runAsync(cmd tea.Cmd) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		cmd()
	}()
	return done
}

// waitFor polls cond for up to 5s; tests use it to wait for a fetch's
// goroutine to reach the fake.
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met within 5s")
		}
		time.Sleep(time.Millisecond)
	}
}

// syncBuffer is a bytes.Buffer safe to read while Bubble Tea writes it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// typeOnceDrawn returns input that types keys once out shows the program
// on the alternate screen, and stays open until the test ends. Waiting for
// the frame, not a fixed time, keeps a slow runner from typing too early.
func typeOnceDrawn(t *testing.T, out *syncBuffer, keys string) io.Reader {
	t.Helper()
	r, w := io.Pipe()
	t.Cleanup(func() { _ = w.Close() }) // a closed pipe only ends input
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for !strings.Contains(out.String(), "\x1b[?1049h") && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		_, _ = w.Write([]byte(keys)) // fails only once the program has ended
	}()
	return r
}

func TestRunQuitsOnKeyAndRestoresTerminal(t *testing.T) {
	for name, keys := range map[string]string{"q": "q", "ctrl+c": "\x03"} {
		t.Run(name, func(t *testing.T) {
			out := &syncBuffer{}
			err := Run(context.Background(), testConfig(&awstest.Fake{}),
				tea.WithInput(typeOnceDrawn(t, out, keys)), tea.WithOutput(out), tea.WithWindowSize(100, 30))
			if err != nil {
				t.Fatalf("Run() error = %v, want nil for a normal quit (AC18)", err)
			}
			got := out.String()
			enter, leave := strings.LastIndex(got, "\x1b[?1049h"), strings.LastIndex(got, "\x1b[?1049l")
			if enter < 0 || leave < enter || !strings.Contains(got[leave:], "\x1b[?25h") {
				t.Errorf("output doesn't leave the alternate screen and show the cursor:\n%q", got)
			}
		})
	}
}

// interrupter draws a frame, then gets the message Bubble Tea sends for
// SIGINT.
type interrupter struct{}

func (interrupter) Init() tea.Cmd { return later() }
func (i interrupter) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(laterMsg); ok {
		return i, tea.Interrupt
	}
	return i, nil
}
func (interrupter) View() tea.View { return tea.NewView("x") }

func TestInterruptIsANormalQuit(t *testing.T) {
	var out bytes.Buffer
	err := runProgram(context.Background(), interrupter{}, tea.WithInput(strings.NewReader("")), tea.WithOutput(&out),
		tea.WithWindowSize(100, 30))
	if err != nil {
		t.Errorf("runProgram() error = %v after SIGINT, want nil: an interrupt quits like Ctrl-C (AC18)", err)
	}
}

func isDone(msg tea.Msg) bool {
	_, ok := msg.(fetchDoneMsg)
	return ok
}
