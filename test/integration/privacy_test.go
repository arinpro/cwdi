//go:build integration

package integration

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/creack/pty"
	"github.com/jackc/pgx/v5"

	"github.com/arinpro/cwdi/test/integration/emulator"
)

// sentinel is a literal only a statement's full text holds: the digest
// top SQL lists has a placeholder in its place. Short and without
// spaces, so a redraw or a wrap doesn't split it on the screen.
const sentinel = "zqsentinel41"

// lockedBuffer is a bytes.Buffer the binary's stderr and the test share.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// TestStatementTextStaysOnScreenAndClipboard runs the race-built binary in
// a terminal against the emulator (AC20 end to end, F11). It opens a
// statement whose literal is the sentinel and copies it with y through a
// fake clipboard tool. The sentinel must reach the screen and the tool,
// and nothing else: not stderr, and no file under the binary's HOME or
// TMPDIR.
func TestStatementTextStaysOnScreenAndClipboard(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	e := emulator.Start(t)
	r := rds.NewFromConfig(e.SetupConfig(t))
	createInstance(t, ctx, r, "privacy-1")
	port := waitAvailable(t, ctx, r, "privacy-1")
	runSentinelStatements(t, ctx, e, port)

	// The fake tool keeps what it's given outside HOME and TMPDIR, to
	// show the copy happened; PATH holds nothing else.
	home, tmp, bin, clip := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	copied := filepath.Join(clip, "copied")
	tool := fmt.Sprintf("#!/bin/sh\n/bin/cat > '%s'\n", copied)
	for _, name := range []string{"pbcopy", "xclip"} { // macOS, then X11
		if err := os.WriteFile(filepath.Join(bin, name), []byte(tool), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	e.UseFor(t, e.Endpoint, "")
	cmd := exec.Command(binary)
	cmd.Env = append(os.Environ(),
		"HOME="+home, "TMPDIR="+tmp, "PATH="+bin,
		"DISPLAY=:0", "WAYLAND_DISPLAY=", "SSH_TTY=", "SSH_CONNECTION=", "TERM_PROGRAM=")
	stderr := &lockedBuffer{}
	cmd.Stderr = stderr // pty leaves a stream set by the caller alone
	term, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 30, Cols: 110})
	if err != nil {
		t.Fatalf("start cwdi in a terminal: %v", err)
	}
	defer term.Close()
	s := &screen{}
	go func() { _, _ = io.Copy(s, term) }()
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	t.Cleanup(func() {
		select {
		case <-exited:
		default:
			_ = cmd.Process.Kill()
			<-exited
		}
	})
	press := func(k string) {
		t.Helper()
		if _, err := term.Write([]byte(k)); err != nil {
			t.Fatal(err)
		}
	}

	waitForText(t, s, "privacy-1")
	press("\r")
	waitForText(t, s, "Top SQL · Top waits") // the tab bar, the panel's title since R2
	// Performance Insights takes a while to show new activity: refresh
	// until the sentinel statements' digest is listed, not only the
	// setup's.
	deadline := time.Now().Add(2 * time.Minute)
	for !strings.Contains(s.text(), "INSERT INTO cwdi_orders") {
		if time.Now().After(deadline) {
			t.Fatalf("top SQL never listed the INSERT digest; the screen showed:\n%s", s.text())
		}
		press("r")
		time.Sleep(5 * time.Second)
	}
	if strings.Contains(s.text(), sentinel) {
		t.Fatal("the sentinel showed before any detail opened: it's no full-text-only literal")
	}

	// Focus starts on the Top SQL tab, where no row is chosen and enter
	// only shows the selection (T29): go down to the rows first.
	press("j")
	time.Sleep(300 * time.Millisecond)
	// Open rows from the top until one is the sentinel's statement; the
	// setup's CREATE is a digest of its own.
	opened := false
	for row := 0; row < 6 && !opened; row++ {
		before := len(s.text())
		press("\r")
		end := time.Now().Add(15 * time.Second)
		for time.Now().Before(end) {
			if strings.Contains(s.text()[before:], sentinel) {
				opened = true
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if !opened {
			press("\x1b") // Esc, back to the view
			time.Sleep(300 * time.Millisecond)
			press("j")
		}
	}
	if !opened {
		t.Fatalf("no statement's detail showed the sentinel; the screen showed:\n%s", s.text())
	}
	press("y")
	waitForText(t, s, "copied")
	if b, err := os.ReadFile(copied); err != nil || !strings.Contains(string(b), sentinel) {
		t.Errorf("the clipboard tool got %q, %v; want the raw statement", b, err)
	}
	press("q")
	select {
	case <-exited:
	case <-time.After(10 * time.Second):
		t.Fatalf("cwdi didn't exit on q; it showed:\n%s", s.text())
	}

	if strings.Contains(stderr.String(), sentinel) {
		t.Errorf("stderr holds the statement's text:\n%s", stderr)
	}
	for _, dir := range []string{home, tmp} {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if bytes.Contains(b, []byte(sentinel)) {
				t.Errorf("%s holds the statement's text", p)
			}
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	}
}

// runSentinelStatements runs statements on the instance whose literal is
// the sentinel, so Performance Insights records them.
func runSentinelStatements(t *testing.T, ctx context.Context, e *emulator.Emulator, port int32) {
	t.Helper()
	conn, err := pgx.Connect(ctx, fmt.Sprintf("postgres://cwdi:%s@127.0.0.1:%d/app?sslmode=verify-full&sslrootcert=%s",
		testPassword, port, url.QueryEscape(e.CAFile)))
	if err != nil {
		t.Fatalf("connect to the emulated postgres: %v", err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, "CREATE TABLE cwdi_orders (id int, note text)"); err != nil {
		t.Fatalf("create table: %v", err)
	}
	// Literals inline, as an application sending plain SQL would. The
	// emulator samples writes like these reliably, unlike quick reads.
	for i := range 20 {
		if _, err := conn.Exec(ctx, fmt.Sprintf("INSERT INTO cwdi_orders VALUES (%d, '%s')", i, sentinel)); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
}
