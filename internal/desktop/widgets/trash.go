package widgets

import (
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
)

// TrashSelection is scoped to a loaded snapshot and its visible filter.
// Names can repeat across deletions. Only immutable deletion IDs are selected.
type TrashSelection struct {
	snapshot any
	filter   [2]string
	checked  map[string]bool
	anchor   string
	order    []string
}

func (s *TrashSelection) Bind(snapshot any, query, category string, count int, key func(int) string) {
	filter := [2]string{query, category}
	if s.snapshot != snapshot || s.filter != filter {
		*s = TrashSelection{snapshot: snapshot, filter: filter, checked: make(map[string]bool)}
	}
	s.order = s.order[:0]
	for i := range count {
		s.order = append(s.order, key(i))
	}
}

func (s *TrashSelection) Clear() bool {
	had := len(s.checked) > 0
	clear(s.checked)
	s.anchor = ""
	return had
}

// Keep even large confirmations fully reviewable without rendering thousands
// of rows. Only the worker advances processed while the sheet is busy.
type TrashReview struct {
	first     int
	processed atomic.Int64
}

func (r *TrashReview) List(c *ui.Context, total int, row func(int)) {
	const size = 8
	end := min(total, r.first+size)
	if total > size {
		Row(c, 40).Gap(8).Children(func() {
			Flex(Label(c, fmt.Sprintf("第 %d–%d 项，共 %d 项", r.first+1, end, total), 13, Body))
			Quick(c, "prev", "上一页清单", func() { r.first = max(0, r.first-size) }).Disabled(r.first == 0)
			Quick(c, "next", "下一页清单", func() {
				if end < total {
					r.first = end
				}
			}).Disabled(end == total)
		})
	}
	for i := r.first; i < end; i++ {
		row(i)
	}
}

func (r *TrashReview) Step() {
	if r != nil {
		r.processed.Add(1)
	}
}

func (r *TrashReview) Progress(title string, total int) func(*ui.Context) {
	return func(c *ui.Context) {
		n := int(r.processed.Load())
		KeyValue(c, title, fmt.Sprintf("%d / %d", n, total))
		Meter(c, float64(n)/float64(max(total, 1)), 5)
		c.After(150 * time.Millisecond)
	}
}

func (s *TrashSelection) Count() int         { return len(s.checked) }
func (s *TrashSelection) Has(id string) bool { return s.checked[id] }

func (s *TrashSelection) All() {
	s.Clear()
	for _, id := range s.order {
		s.checked[id] = true
	}
}

func (s *TrashSelection) Pick(id string, on, span bool) {
	set := func(k string) {
		if on {
			s.checked[k] = true
		} else {
			delete(s.checked, k)
		}
	}
	if span && s.anchor != "" {
		a, b := slices.Index(s.order, s.anchor), slices.Index(s.order, id)
		if a >= 0 && b >= 0 {
			for _, k := range s.order[min(a, b) : max(a, b)+1] {
				set(k)
			}
			return
		}
	}
	set(id)
	s.anchor = id
}

func (s *TrashSelection) Checkbox(c *ui.Context, id, name string) {
	on := s.Has(id)
	check := Tip(c, ui.Checkbox(c.Key(id), &on, "").Label("选择回收记录 "+id), name+"   Shift 连选")
	check.OnChange(func() {
		s.Pick(id, on, check.ClickModifiers()&ui.Shift != 0)
	})
}

// Keep the batch actions separate from Empty Trash, even if every item matches.
func (s *TrashSelection) Bar(c *ui.Context, busy bool, restore, purge func()) {
	n, total := s.Count(), len(s.order)
	Row(c, 40).Gap(7).Children(func() {
		all := n == total && n > 0
		label := fmt.Sprintf("全选  %d 项", total)
		if n > 0 {
			label = fmt.Sprintf("已选 %d / %d", n, total)
		}
		Tip(c, ui.Checkbox(c.Key("全选回收记录"), &all, label).Label("全选回收记录"), "全选当前结果   Ctrl+A").OnChange(func() {
			if all {
				s.All()
			} else {
				s.Clear()
			}
		})
		ui.Spacer(c)
		if n == 0 {
			Label(c, "Shift 连选", 12, Body)
			return
		}
		b := Button(c, "恢复所选", true, restore).Disabled(busy || restore == nil)
		if restore == nil {
			Tip(c, b, "清理中断的记录只能继续删除")
		}
		b = Button(c, "永久删除", false, purge).Label("永久删除所选").Disabled(busy || purge == nil)
		if purge == nil {
			Tip(c, b, "请先恢复移入中断的记录")
		}
		Quick(c, "close", "取消选择", func() { s.Clear() })
	})
	Rule(c)
}
