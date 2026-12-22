package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
)

// pageMsg carries one page of the listing id. ch is where the next message
// of that listing will arrive.
type pageMsg struct {
	id   int
	rows []aws.Instance
	// account is the page's account, or "" (B17).
	account string
	ch      <-chan tea.Msg
}

// listDoneMsg ends the listing id: how many instances of unsupported
// engines it hid (AC3), or why it failed.
type listDoneMsg struct {
	id      int
	skipped int
	err     error
}

// startListing cancels any listing in flight and starts a new one. Pages
// arrive one by one, so the list is usable after the first (F9).
//
// The call hands each page over an unbuffered channel and waits until the
// UI has taken it; the end of the listing goes over the same channel, so
// it can never overtake the last page. A send gives up when the call is
// cancelled, so the call can't outlive Esc, refresh or quitting.
func (m *Model) startListing() tea.Cmd {
	m.cancelListing()
	m.listed = true
	instances := m.cfg.Instances // read here, never from the call's goroutine
	ch := make(chan tea.Msg)
	// The call reads id, which is set below before Bubble Tea can run the
	// command, so the read never races the write.
	var id int
	id, cmd := m.fetch(func(ctx context.Context) tea.Msg {
		defer close(ch)
		send := func(msg tea.Msg) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			select {
			case ch <- msg:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		skipped, err := instances.List(ctx, func(p aws.Page) error {
			return send(pageMsg{id: id, rows: p.Instances, account: p.Account, ch: ch})
		})
		_ = send(listDoneMsg{id: id, skipped: skipped, err: err}) // fails only once cancelled, when nobody's waiting
		return nil
	})
	m.list = listState{id: id, loading: true, filter: m.list.filter}
	return tea.Batch(cmd, next(ch))
}

// next waits for a listing's next message; nil once the listing has ended.
func next(ch <-chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

// cancelListing cancels the listing in flight, if any, and forgets it, so
// any page it already sent is dropped.
func (m *Model) cancelListing() {
	if cancel, ok := m.fetches[m.list.id]; ok {
		cancel()
		delete(m.fetches, m.list.id)
	}
	m.list.id = noListing
	m.list.loading = false
}
