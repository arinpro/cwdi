package tui

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

// sqlLabelWidth is the most cells a statement's series label takes: the
// digest's first words, as the console's legend shows them (spec D2).
const sqlLabelWidth = 24

// labelSet names the chart's series and the open tab's partitions, one
// label per key, so the chart, its legend, the rows' bars and w agree on
// a name and a colour. Labels are sanitised once, here.
type labelSet struct {
	// series follows v.load.data.BySlice, parts v.top.data.Partitions.
	series, parts []string
	// order is every label once, the chart's first: the colours' order.
	order []string
}

// labelsOf labels v's series and partitions. Keys tell apart series whose
// names repeat, as two digests' first words can; a repeated label takes
// " (2)", " (3)", … in the order the keys come, the chart's first.
func labelsOf(v *viewState) labelSet {
	sql := v.slice == aws.GroupSQL
	byKey := map[string]string{}
	taken := map[string]int{"other": 1}
	var set labelSet
	label := func(key, name string) string {
		key = cmp.Or(key, name)
		if l, ok := byKey[key]; ok {
			return l
		}
		l := sanitize.String(name)
		if sql {
			l = firstWords(l, sqlLabelWidth)
		}
		if n := taken[l]; n > 0 {
			taken[l] = n + 1
			l = fmt.Sprintf("%s (%d)", l, n+1)
		} else {
			taken[l] = 1
		}
		byKey[key] = l
		set.order = append(set.order, l)
		return l
	}
	for _, s := range v.load.data.BySlice {
		set.series = append(set.series, label(s.Key, s.Name))
	}
	t := v.top.data
	for k, name := range t.Partitions {
		key := ""
		if k < len(t.PartitionKeys) {
			key = t.PartitionKeys[k]
		}
		set.parts = append(set.parts, label(key, name))
	}
	return set
}

// firstWords is s's leading words that fit width cells, on one line, or
// its first word cut with … when even that doesn't fit.
func firstWords(s string, width int) string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return s
	}
	out := words[0]
	for _, w := range words[1:] {
		if len(out)+1+len(w) > width {
			break
		}
		out += " " + w
	}
	return truncate(out, width)
}
