package widgets

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFilteredSelectionRanges(t *testing.T) {
	var sel FilteredSelection
	ids := []string{"z", "b", "a", "e", "k"}
	key := func(i int) string { return ids[i] }
	sel.Bind(nil, "", "", len(ids), key)
	sel.Pick("e", true, false)
	sel.Pick("b", true, true)
	if sel.Count() != 3 || !sel.Has("a") || !sel.Has("e") || !sel.Has("b") {
		t.Fatal("range must follow the visible order")
	}
	sel.Pick("a", false, true)
	if sel.Count() != 1 || !sel.Has("b") {
		t.Fatal("range did not keep original anchor")
	}
	sel.Bind(nil, "", "auto", len(ids), key)
	sel.Pick("z", true, true)
	if sel.Count() != 1 || !sel.Has("z") {
		t.Fatal("range anchor survived a filter")
	}
	sel.Bind(&ids, "", "auto", len(ids), key)
	if sel.Count() != 0 {
		t.Fatal("selection survived a new snapshot")
	}
}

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
