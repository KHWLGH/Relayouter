package widgets

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTrashReviewPaging(t *testing.T) {
	LoadDesign()
	var review TrashReview
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(WindowTheme)
		ui.Column(c).Fill().Children(func() {
			review.List(c, 17, func(i int) { KeyValue(c, "会话", fmt.Sprintf("item %d", i+1)) })
		})
	}, 360, 360)
	for i, want := range []int{8, 16, 8, 0} {
		label := "下一页清单"
		if i >= 2 {
			label = "上一页清单"
		}
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if review.first != want {
			t.Fatal(label, review.first, want)
		}
	}
}
