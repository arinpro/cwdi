package tui

import (
	"strings"
	"testing"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

func TestGJumpsToFirstAndLast(t *testing.T) {
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{inst("alpha", "mysql"), inst("beta", "mysql"), inst("gamma", "mysql")}}})
	d.settleAll()
	d.send(press("G"))
	if l := line(d.view(), "›"); !strings.Contains(l, "gamma") {
		t.Errorf("G on the list: cursor %q, want the last instance", l)
	}
	d.send(press("g"))
	if l := line(d.view(), "›"); !strings.Contains(l, "alpha") {
		t.Errorf("g on the list: cursor %q, want the first instance", l)
	}

	f := fakeDetail()
	f.SQLTexts["q1"] = aws.SQLText{Text: longText(200), Status: "AVAILABLE"}
	d = open(t, f)
	d.send(press("G"))
	if l := line(d.view(), "›"); !strings.Contains(l, "stock") {
		t.Errorf("G in top SQL: cursor %q, want the last statement", l)
	}
	d.send(press("g"))
	if l := line(d.view(), "›"); !strings.Contains(l, "orders") {
		t.Errorf("g in top SQL: cursor %q, want the first statement", l)
	}

	d.send(press("enter"))
	d.settleAll()
	d.send(press("G"))
	if !hasLine(d.view(), "line_200") {
		t.Errorf("G in the detail didn't reach the last line:\n%s", d.view())
	}
	d.send(press("g"))
	if !hasLine(d.view(), "line_1") {
		t.Errorf("g in the detail didn't return to the first line:\n%s", d.view())
	}
}
