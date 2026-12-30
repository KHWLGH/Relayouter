package connections

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// The native Agent settings arrive after the tab opens. Start the timer
// when the field is mounted, and let the user scroll freely after that.
type fieldTarget struct {
	name  string
	until time.Time
}

func (t *fieldTarget) reveal(c *ui.Context, name string, element ui.Element) {
	if t.name == "" || name != t.name {
		return
	}
	now := c.Now()
	if t.until.IsZero() {
		element.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter})
		t.until = now.Add(2 * time.Second)
		c.After(2 * time.Second)
	}
	if now.Before(t.until) {
		element.Background(widgets.SelectedFill).Radius(5)
	} else {
		*t = fieldTarget{}
	}
}
