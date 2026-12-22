package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

const acct = "123456789012"

// headerLine is the screen's first line, without colour.
func headerLine(d *driver) string { return plain(strings.SplitN(d.view(), "\n", 2)[0]) }

func acctInst(id string) aws.Instance {
	i := inst(id, "postgres")
	i.Account = acct
	return i
}

func TestHeaderShowsAPlaceholderWhileListing(t *testing.T) {
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{acctInst("a")}}, Block: make(chan struct{})})
	d.resize(120, 40)
	if h := headerLine(d); !strings.Contains(h, "account …") {
		t.Errorf("header %q while listing, want account …", h)
	}
}

func TestHeaderShowsTheAccountFromTheListing(t *testing.T) {
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{acctInst("a")}}})
	d.settleAll()
	d.resize(120, 40)
	if h := headerLine(d); !strings.Contains(h, "region eu-west-1   profile dev   account "+acct) {
		t.Errorf("header %q, want region, profile and account labelled", h)
	}
}

func TestAccountFromAnUnsupportedOnlyPage(t *testing.T) {
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{nil}, PageAccounts: []string{acct}, Skipped: 3})
	d.settleAll()
	d.resize(120, 40)
	if h := headerLine(d); !strings.Contains(h, "account "+acct) {
		t.Errorf("header %q, want the account from a page of skipped engines", h)
	}
}

func TestFailedListingShowsNoAccount(t *testing.T) {
	f := &awstest.Fake{Pages: [][]aws.Instance{{acctInst("a")}}, Errs: map[string]error{"List": errors.New("boom")}}
	d := drive(t, f)
	d.settleAll()
	d.resize(120, 40)
	if h := headerLine(d); strings.Contains(h, "account") {
		t.Errorf("header %q after a failed listing, want no account", h)
	}
	f.Errs = nil
	d.send(press("r"))
	d.settleAll()
	if h := headerLine(d); !strings.Contains(h, "account "+acct) {
		t.Errorf("header %q after the next listing, want the account", h)
	}
}

func TestAccountSurvivesALaterFailedListing(t *testing.T) {
	f := &awstest.Fake{Pages: [][]aws.Instance{{acctInst("a")}}}
	d := drive(t, f)
	d.settleAll()
	f.Errs = map[string]error{"List": errors.New("boom")}
	d.send(press("r"))
	d.settleAll()
	d.resize(120, 40)
	if h := headerLine(d); !strings.Contains(h, "account "+acct) {
		t.Errorf("header %q after a later failed listing, want the account kept", h)
	}
}

func TestInstanceFlagGivesTheAccount(t *testing.T) {
	f := &awstest.Fake{Described: map[string]aws.Instance{"a": acctInst("a")}}
	d := driveConfig(t, f, func(c *Config) { c.Instance = "a" })
	d.settleAll()
	d.resize(120, 40)
	if h := headerLine(d); !strings.Contains(h, "account "+acct) {
		t.Errorf("header %q after --instance, want the account", h)
	}

	// An unsupported engine: the account comes with the error, and the
	// listing cwdi falls back to doesn't need to supply it.
	f = &awstest.Fake{Described: map[string]aws.Instance{"a": {Account: acct}}, Errs: map[string]error{"Describe": &aws.Error{Kind: aws.KindUnsupported, Code: "docdb"}}}
	d = driveConfig(t, f, func(c *Config) { c.Instance = "a" })
	d.settleAll()
	d.resize(120, 40)
	if h := headerLine(d); !strings.Contains(h, "account "+acct) {
		t.Errorf("header %q after an unsupported --instance, want the account", h)
	}

	// A lookup that ended without a readable account shows none, rather
	// than a pending one: no listing runs until Esc.
	f = &awstest.Fake{Described: map[string]aws.Instance{"a": inst("a", "postgres")}}
	d = driveConfig(t, f, func(c *Config) { c.Instance = "a" })
	d.settleAll()
	d.resize(120, 40)
	if h := headerLine(d); strings.Contains(h, "account") {
		t.Errorf("header %q after --instance without an account, want none", h)
	}
}

func TestHeaderNarrowsAccountLast(t *testing.T) {
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{acctInst("a")}}})
	d.settleAll()
	for _, s := range []struct {
		width   int
		profile string
		want    string
	}{
		{120, "dev", "region eu-west-1   profile dev   account " + acct},
		{80, "dev", "region eu-west-1   profile dev   account " + acct}, // it all fits
		{80, "payments-prod-admin", "eu-west-1 · payments-prod-admin · " + acct},
		{80, "prod-payments-admin-readonly-breakglass", "eu-west-1 · " + acct},
	} {
		d.m.cfg.Profile = s.profile
		d.resize(s.width, 30)
		h := headerLine(d)
		if !strings.Contains(h, s.want) {
			t.Errorf("at %d with profile %q: header %q, want %q", s.width, s.profile, h, s.want)
		}
		if w := ansi.StringWidth(h); w > s.width {
			t.Errorf("at %d: header is %d wide", s.width, w)
		}
	}
}

func TestAPageWithoutAnAccountKeepsIt(t *testing.T) {
	// The second page's ARNs were unreadable: the account stays.
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{acctInst("a")}, {inst("b", "postgres")}}})
	d.settleAll()
	d.resize(120, 40)
	if h := headerLine(d); !strings.Contains(h, "account "+acct) {
		t.Errorf("header %q, want the first page's account kept", h)
	}
}

func TestCancelledListingShowsNoPendingAccount(t *testing.T) {
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{acctInst("a")}}, Block: make(chan struct{})})
	d.resize(120, 40)
	d.send(press("esc")) // cancels the listing in flight (AC17)
	if h := headerLine(d); strings.Contains(h, "account") {
		t.Errorf("header %q after Esc cancelled the listing, want no pending account", h)
	}
}
