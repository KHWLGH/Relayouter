package widgets

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
)

func KeyValue(c *ui.Context, name, value string) {
	Row(c, 36).Gap(10).Children(func() {
		Label(c, name, 14, Body).Shrink(0)
		Flex(Label(c, Display(value), 14, Ink)).TextAlign(ui.End).Tooltip(Display(value))
	})
}

func Fallback(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func Choice(c *ui.Context, title string, ptr *string, items []string) {
	Label(c, title, 14, Body).MarginTop(13).MarginBottom(6)
	ui.Select(c.Key(title), ptr, items).FillWidth().Height(36).Background(Soft).TextColor(Ink).Border(1, Line).Radius(4)
}

type NamedValue struct{ Value, Name string }

var Routes = []NamedValue{
	{"", "智能"}, {provider.Ordered, "按顺序"}, {provider.Rotate, "轮询"},
	{provider.LeastUsed, "用量最少"}, {provider.Pace, "按剩余额度分配"},
	{provider.Weighted, "加权分配"}, {provider.FreeFirst, "优先免费"},
	{provider.Fastest, "优先速度"}, {provider.Drain, "用尽后切换"}, {provider.PaceDrain, "按额度用尽后切换"},
	{provider.Cheapest, "优先低价"}, {provider.SmallFirst, "优先小窗口"}, {provider.FreeExpiring, "优先即将到期的免费额度"},
	{provider.FreeCheapest, "优先免费和低价"}, {provider.Manual, "手动指定"},
}

func NameOf(values []NamedValue, id string) string {
	for _, v := range values {
		if v.Value == id {
			return v.Name
		}
	}
	return id
}

func RouteLabel(id string) string { return NameOf(Routes, id) }

func NamedChoice(c *ui.Context, title string, value *string, values []NamedValue) {
	current := NameOf(values, *value)
	var labels []string
	for _, v := range values {
		labels = append(labels, v.Name)
	}
	if !slices.Contains(labels, current) {
		labels = append(labels, current)
	}
	Label(c, title, 14, Body).MarginTop(16).MarginBottom(8)
	ui.Select(c.Key(title), &current, labels).FillWidth().Height(44).Border(1, Line).Background(Soft).Radius(4).OnChange(func() {
		for _, v := range values {
			if v.Name == current {
				*value = v.Value
				return
			}
		}
		*value = current
	})
}

const CaptionHeight = 34

var SearchIcon = Symbol("M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0 M15 15l6 6")

var CloseIcon = Symbol("M5 5L19 19M5 19L19 5")

func MoreMenu(c *ui.Context, key string, menu func(*ui.Menu)) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Label(key).Tooltip(key).Size(34, 32).Radius(4).Cursor(ui.CursorPointer).PopoverMenuButton(menu)
	if b.Hovered() {
		b.Background(Shade)
	}
	return b.Children(func() { Label(c, "•••", 13, Body) })
}

func OpaqueName(id string) string {
	return "••• " + id[max(0, len(id)-5):]
}

func Meter(c *ui.Context, ratio float64, h float32) {
	ui.Box(c).FillWidth().Height(h).Background(Shade).Draw(func(p *ui.Painter, r ui.Rect) {
		r.W *= max(0, min(1, float32(ratio)))
		if r.W > 0 {
			p.Fill(r, Ink, 0)
		}
	})
}

func Empty(c *ui.Context, msg string) {
	Row(c, 110).Center().Children(func() { Label(c, msg, 15, Body) })
}

func ScrollPage(c *ui.Context, id string, fn func()) {
	ui.Scroll(c.Key(id)).FillWidth().MinHeight(0).Basis(0).Grow(1).Children(func() {
		ui.Column(c).FillWidth().PaddingBottom(28).Shrink(0).Children(fn)
	})
}

type Item struct{ ID, Name, Note string }

func SearchField(c *ui.Context, key string, value *string, hint string) ui.Element {
	return ui.TextInput(c.Key(key), value).Height(30).FontSize(13).FillWidth().Background(Soft).Border(1, Line).Radius(6).Placeholder(hint)
}

func Matches(query string, values ...string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	for _, s := range values {
		if strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	return false
}

func TitleRow(c *ui.Context, title, sub string, buttons func()) {
	Row(c, 50).Gap(8).Children(func() {
		Flex(ui.Column(c)).Gap(5).Children(func() {
			Label(c, title, 18, Ink).LetterSpacing(-.6).FontWeight(700).Tooltip(title)
			if sub != "" {
				Label(c, sub, 13, Body).Tooltip(sub)
			}
		})
		if buttons != nil {
			buttons()
		}
	})
}

func LinkRow(c *ui.Context, title, note string, fn func()) {
	Action(c, title, fn).FillWidth().Height(46).PaddingX(6).Gap(12).Children(func() {
		Label(c, title, 14, Ink).Width(144).Tooltip(title)
		Flex(Label(c, note, 14, Body)).Tooltip(note)
		Icon(c, "next", 17, Ink)
	})
	Rule(c)
}

func SelectValue(c *ui.Context, key, current string, values []NamedValue, change func(string)) ui.Element {
	labels := make([]string, 0, len(values))
	for _, v := range values {
		labels = append(labels, v.Name)
	}
	shown := Fallback(NameOf(values, current), "默认")
	return ui.Select(c.Key(key), &shown, labels).Label(key).Height(29).FontSize(13).Border(1, Line).Background(Soft).Radius(6).OnChange(func() {
		for _, v := range values {
			if v.Name == shown && v.Value != current {
				change(v.Value)
				return
			}
		}
	})
}

func Paragraph(c *ui.Context, text string) {
	ui.Text(c, text).FillWidth().Font("Noto Sans SC").FontSize(15).LineHeight(1.6).TextColor(Ink).MarginBottom(14).Selectable()
}

func Input(c *ui.Context, title, hint string, value *string) ui.Element {
	Label(c, title, 14, Body).MarginTop(14).MarginBottom(8)
	return ui.TextInput(c.Key(title), value).Placeholder(hint).FillWidth().Height(38).PaddingX(10).Border(1, Line).Background(Soft).Radius(4)
}

func Area(c *ui.Context, title string, value *string, height float32) {
	Label(c, title, 14, Body).MarginTop(16).MarginBottom(8)
	ui.TextArea(c.Key(title), value).FillWidth().Height(height).Padding(12).Border(1, Line).Background(Soft).Radius(4).FontSize(14)
}

func SectionLabel(c *ui.Context, title string) {
	Row(c, 49).PaddingTop(6).Children(func() { Heading(c, title) })
	Rule(c)
}

func Checked(c *ui.Context, title string, value *bool) ui.Element {
	return ui.Checkbox(c.Key(title), value, title).MarginTop(16).MarginBottom(6)
}

func EnabledText(on bool) string {
	if on {
		return "已启用"
	}
	return "已停用"
}

func SwitchText(on bool) string {
	if on {
		return "停用"
	}
	return "启用"
}

func SplitList(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == ',' || r == '，' || r == '\r' }) {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			out = append(out, v)
			seen[v] = true
		}
	}
	return out
}
