package connections

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Keep original indexes so filtering never changes the meaning of an
// up/down action. Only mount one page of controls in the outer scroller.
type groupBrowser struct {
	query, last string
	page        int
}

const groupPageSize = 12

func (v *groupBrowser) indexes(rows int, text func(int) string) []int {
	q := strings.ToLower(strings.TrimSpace(v.query))
	if v.last != q {
		v.last, v.page = q, 0
	}
	matches := make([]int, 0, rows)
	for i := 0; i < rows; i++ {
		if q == "" || strings.Contains(strings.ToLower(text(i)), q) {
			matches = append(matches, i)
		}
	}
	v.page = min(v.page, max(0, (len(matches)-1)/groupPageSize))
	return matches
}

func groupRows(c *ui.Context, id string, rows int, text func(int) string, row func(int)) {
	if rows <= groupPageSize {
		for i := 0; i < rows; i++ {
			row(i)
		}
		return
	}
	bar := widgets.Row(c.Key(id), 46).Gap(6)
	v := ui.Local(bar, "members", func() groupBrowser { return groupBrowser{} })
	idx := v.indexes(rows, text)
	start := v.page * groupPageSize
	end := min(start+groupPageSize, len(idx))
	bar.Children(func() {
		widgets.Flex(widgets.SearchField(c, id, &v.query, "搜索").Label(id))
		if v.query != "" {
			widgets.Quick(c, "close", "清空"+id, func() { v.query = "" })
		}
		if n := len(idx); n > 0 {
			widgets.Label(c, fmt.Sprintf("%d–%d / %d", start+1, end, n), 12, widgets.Body)
		}
		for _, step := range []int{-1, 1} {
			title, mark, off := "上一页", "‹", start == 0
			if step > 0 {
				title, mark, off = "下一页", "›", end == len(idx)
			}
			widgets.Tip(c, widgets.Action(c, id+title, func() { v.page += step }), title).Size(27, 28).Disabled(off).Children(func() {
				color := widgets.Ink
				if off {
					color = widgets.Dim
				}
				widgets.Label(c, mark, 18, color)
			})
		}
	})
	if len(idx) == 0 {
		providerHint(c, "没有匹配项，请更换关键词。")
	}
	for _, i := range idx[start:end] {
		row(i)
	}
}
