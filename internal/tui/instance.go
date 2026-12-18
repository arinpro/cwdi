package tui

import (
	"fmt"

	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

// screen is which view the UI shows.
type screen int

const (
	screenList screen = iota
	screenInstance
)

// renderInstance draws the instance view. Its load chart and top SQL come
// with milestone M4; until then it names the instance (AC5).
func (m *Model) renderInstance() string {
	i := m.selected
	return fmt.Sprintf("%s\n%s · %s · %s\n\nload and top SQL aren't available yet\n",
		headerStyle.Render("instance "+sanitize.String(i.ID)),
		sanitize.String(i.Engine), sanitize.String(i.Class), sanitize.String(i.Status))
}
