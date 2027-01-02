package widgets

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func KeyValue(c *ui.Context, name, value string) {
	RawKeyValue(c, i18n.T(name), i18n.T(value))
}

// RawKeyValue keeps names, paths and identifiers intact in the row and its tooltip.
func RawKeyValue(c *ui.Context, name, value string) {
	value = Display(value)
	Row(c, 36).Gap(10).Children(func() {
		RawTip(c, RawLabel(c, name, 14, Body).MaxWidthPercent(48), name)
		RawTip(c, Flex(RawLabel(c, value, 14, Ink)).TextAlign(ui.End), value)
	})
}

func Fallback(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// Magpie puts account, installation and pool qualifiers into display names.
// Keep the original values for lookups, history and configuration writes.
func MagpieCaption(text string) string {
	name, detail, ok := strings.Cut(text, " · ")
	if !ok {
		return text
	}
	return name + "（" + strings.ReplaceAll(detail, " · ", "，") + "）"
}

type NamedValue struct{ Value, Name string }

var ModelNameFormats = []NamedValue{
	{provider.SuffixOn, "附加供应商"}, {provider.SuffixOwn, "自定义名称除外"},
	{provider.SuffixOff, "仅模型名"}, {provider.SuffixID, "使用模型 ID"}, {provider.SuffixFirst, "供应商在前"},
}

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

// Dynamic uses a group's classifier. Providers and gateway keys cannot
// apply it, and must continue to use their own subset of Routes.
var GroupRoutes = append([]NamedValue{Routes[0], {provider.Dynamic, "动态路由"}}, Routes[1:]...)

func RouteLabel(id string) string { return NameOf(GroupRoutes, id) }

const CaptionHeight = 34

var SearchIcon = Symbol("M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0 M15 15l6 6")

var CloseIcon = Symbol("M5 5L19 19M5 19L19 5")

func MoreMenu(c *ui.Context, key string, menu func(*ui.Menu)) ui.Element {
	label := i18n.Action(key)
	b := RawTip(c, ui.ButtonBase(c.Key(key)).Label(label), label).Size(34, 32).Radius(4).Cursor(ui.CursorPointer).PopoverMenuButton(menu)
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

// MyGo overlays the thumb and its full hit target on the scroll viewport.
// Use the existing gap beside a page or pane for both. Equal padding keeps
// rows aligned with the fixed toolbar even while the thumb is hidden.
const ScrollGutter = 10

func scrollPane(e ui.Element) ui.Element {
	return e.AlignSelf(ui.Stretch).MarginRight(-ScrollGutter).PaddingRight(ScrollGutter).
		MinHeight(0).Basis(0).Grow(1)
}

func Scroll(c *ui.Context) ui.Element { return scrollPane(ui.Scroll(c)) }

func List(c *ui.Context, state *ui.ListState, count int, row func(int)) ui.Element {
	return scrollPane(ui.List(c, state, count, row))
}

func ScrollPage(c *ui.Context, id string, fn func()) ui.Element {
	return Scroll(c.Key(id)).Children(func() {
		ui.Column(c).FillWidth().PaddingBottom(28).Shrink(0).Children(fn)
	})
}

type Item struct{ ID, Name, Note string }

func SearchField(c *ui.Context, key string, value *string, hint string) ui.Element {
	return ui.TextInput(c.Key(key), value).Height(30).FontSize(13).FillWidth().Placeholder(i18n.T(hint)).
		Background(Soft).BorderWidth(0, 0, 1, 0).BorderColor(Dim).Radius(Tokens.Sizes.CornerRadius)
}

// Swap ink and paper as the thumb travels, including in the dark theme.
func Switch(c *ui.Context, on *bool) ui.Element {
	sw := ui.SwitchBase(c, on).Size(36, 20).Radius(10)
	target := float32(0)
	if *on {
		target = 1
	}
	position := sw.Animate("slide", target, 140*time.Millisecond)
	sw.Background(Paper.Mix(Ink, position)).Border(1, Dim.Mix(Ink, position))
	thumb := Body.Mix(Reverse, position)
	if c.Direction() == ui.RightToLeft {
		position = 1 - position
	}
	return sw.Draw(func(p *ui.Painter, r ui.Rect) {
		box := ui.Rect{X: r.X + 4 + position*(r.W-r.H), Y: r.Y + 4, W: r.H - 8, H: r.H - 8}
		p.Fill(box, thumb, box.H/2)
	})
}

// A setting's label and its control share the same inset, including when
// the row is highlighted. Leave four pixels above and below the highlight.
const (
	SettingInset        = 10
	SettingControlWidth = 240
)

func SettingRow(c *ui.Context) ui.Element {
	return Row(c, 46).PaddingX(SettingInset)
}

func SettingAction(c *ui.Context, key string, run func()) ui.Element {
	return Action(c, key, run).FillWidth().Height(38).MarginY(4).PaddingX(SettingInset).Gap(10).Shrink(0)
}

func SwitchRow(c *ui.Context, title string, current, busy bool, change func(bool)) {
	switchRow(c, Row(c, 38).MarginY(4).PaddingRight(SettingInset), SettingInset, title, current, busy, change)
	Rule(c)
}

// The dialog reserves space outside the form for row highlights. Keep both
// edges of the row's content aligned with fields and section headings.
func sheetRow(c *ui.Context) ui.Element {
	return ui.Row(c).AlignSelf(ui.Stretch).MarginX(-SettingInset).PaddingX(SettingInset).
		Height(38).MarginY(4).Shrink(0).AlignItems(ui.Center).Radius(Tokens.Sizes.CornerRadius)
}

func SheetSwitch(c *ui.Context, title string, current, busy bool, change func(bool)) {
	switchRow(c, sheetRow(c), 0, title, current, busy, change)
}

func SheetAction(c *ui.Context, key string, open, body func()) ui.Element {
	var button ui.Element
	row := sheetRow(c)
	row.Children(func() {
		button = ui.ButtonBase(c.Key(key)).Label(i18n.T(key)).Cursor(ui.CursorPointer).OnClick(open).Fill().Gap(10)
		if button.Hovered() {
			row.Background(Shade)
		}
		button.Children(body)
	})
	return button
}

func SheetLink(c *ui.Context, title, note string, open func()) ui.Element {
	button := SheetAction(c, title, open, func() {
		Tip(c, Label(c, title, 14, Ink).MaxWidthPercent(55), title)
		Tip(c, Flex(Label(c, note, 14, Body)).TextAlign(ui.End), note)
		Icon(c, "next", 16, Body)
	})
	Rule(c)
	return button
}

func switchRow(c *ui.Context, row ui.Element, inset float32, title string, current, busy bool, change func(bool)) {
	toggle := func() { change(!current) }
	row.Radius(Tokens.Sizes.CornerRadius)
	if !busy && row.Hovered() {
		row.Background(Shade)
	}
	row.Children(func() {
		label := ui.ButtonBase(c.Key(title)).Label(i18n.T(title)).OnClick(toggle).Cursor(ui.CursorPointer).Disabled(busy)
		Flex(label).FillHeight().PaddingLeft(inset).PaddingRight(SettingInset).Justify(ui.Start).Children(func() {
			Flex(Label(c, title, 14, Ink))
		})
		on := current
		Switch(c.Key("开关 "+title), &on).Label(i18n.T("开关") + " " + i18n.T(title)).Disabled(busy).OnChange(toggle)
	})
}

func Matches(query string, values ...string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	for _, s := range values {
		if strings.Contains(strings.ToLower(s), q) || (i18n.Lang() != "zh" && strings.Contains(strings.ToLower(i18n.T(s)), q)) {
			return true
		}
	}
	return false
}

func TitleRow(c *ui.Context, title, sub string, buttons func()) {
	RawTitleRow(c, i18n.T(title), i18n.T(sub), buttons)
}

func RawTitleRow(c *ui.Context, title, sub string, buttons func()) {
	Row(c, 50).Gap(8).Children(func() {
		Flex(ui.Column(c)).Gap(5).Children(func() {
			RawTip(c, RawLabel(c, title, 18, Ink).LetterSpacing(-.6).FontWeight(700), title)
			if sub != "" {
				RawTip(c, RawLabel(c, sub, 13, Body), sub)
			}
		})
		if buttons != nil {
			buttons()
		}
	})
}

func LinkRow(c *ui.Context, title, note string, fn func()) {
	Action(c, title, fn).FillWidth().Height(40).MarginY(3).PaddingX(SettingInset).Gap(12).Children(func() {
		Tip(c, Label(c, title, 14, Ink).Width(144), title)
		Tip(c, Flex(Label(c, note, 14, Body)), note)
		Icon(c, "next", 17, Ink)
	})
	Rule(c)
}

func Paragraph(c *ui.Context, text string) {
	RawParagraph(c, i18n.T(text))
}

func RawParagraph(c *ui.Context, text string) {
	ui.Text(c, text).FillWidth().Font(c.Theme().Font).FontSize(15).LineHeight(1.6).TextColor(Ink).MarginBottom(14).Selectable()
}

func Input(c *ui.Context, title, hint string, value *string) ui.Element {
	Label(c, title, 14, Body).MarginTop(14).MarginBottom(8)
	return ui.TextInput(c.Key(title), value).Label(i18n.T(title)).Placeholder(i18n.T(hint)).FillWidth().Height(38).PaddingX(10).Border(1, Line).Background(Soft).Radius(Tokens.Sizes.CornerRadius)
}

func Area(c *ui.Context, title string, value *string, height float32) {
	Label(c, title, 14, Body).MarginTop(16).MarginBottom(8)
	ui.TextArea(c.Key(title), value).Label(i18n.T(title)).FillWidth().Height(height).Padding(12).Border(1, Line).Background(Soft).Radius(Tokens.Sizes.CornerRadius).FontSize(14)
}

func SectionLabel(c *ui.Context, title string) {
	Row(c, 49).PaddingTop(6).Children(func() { Heading(c, title) })
	Rule(c)
}

func Checked(c *ui.Context, title string, value *bool) ui.Element {
	return ui.Checkbox(c.Key(title), value, i18n.T(title)).MarginTop(16).MarginBottom(6)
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
