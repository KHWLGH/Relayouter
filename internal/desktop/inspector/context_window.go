package inspector

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

var promptKinds = []string{
	gateway.PartSystem, gateway.PartTools, gateway.PartSkills, gateway.PartMemory,
	gateway.PartFiles, gateway.PartResults, gateway.PartChat, gateway.PartUpstream,
}

var partNames = map[string]string{
	gateway.PartSystem: "系统提示", gateway.PartTools: "工具定义", gateway.PartSkills: "技能", gateway.PartMemory: "记忆",
	gateway.PartFiles: "文件", gateway.PartResults: "工具结果", gateway.PartChat: "对话", gateway.PartUpstream: "上游附加",
	"": "可用空间",
}

var partNotes = map[string]string{
	gateway.PartSystem:   "Agent 自带的系统指令",
	gateway.PartTools:    "本次请求中可调用的工具定义",
	gateway.PartSkills:   "Agent 能加载的技能名称与说明",
	gateway.PartMemory:   "指令文件、记忆与提醒",
	gateway.PartFiles:    "本轮携带的文件与图片",
	gateway.PartResults:  "已调用工具返回的内容",
	gateway.PartChat:     "用户与模型各轮对话",
	gateway.PartUpstream: "供应商计入的额外内容，可能来自服务端、插件或网关",
	"":                   "当前模型窗口剩余的 Token 数",
}

var contextFactNotes = map[string]string{
	"典型提示词": "每次请求的提示词 Token 中位数",
	"P90":   "90% 的请求中，提示词长度低于或等于这个数值",
	"启动基线":  "每次请求携带的系统提示、工具定义和记忆",
	"中位增长":  "相邻请求之间提示词增加的 Token 中位数",
	"缓存命中":  "供应商从缓存读取的提示词比例",
	"窗口":    "这个 Agent 使用过的模型中最大的上下文窗口",
}

func promptShares(c *ui.Context, shares map[string]float64) {
	if len(shares) == 0 {
		return
	}
	bar := ui.Box(c.Key("提示词占比")).Label("提示词占比").FillWidth().Height(12).MarginTop(9)
	mx, _, over := bar.PointerPosition()
	width := bar.Bounds().W
	var focus promptHighlight
	var end float32
	var notes []string
	for _, kind := range promptKinds {
		if share := shares[kind]; share > 0 {
			notes = append(notes, partNames[kind]+" "+widgets.Pct(share))
			end += float32(share) * width
			if over && !focus.active && mx < end {
				focus = promptHighlight{promptCategory(kind), true}
			}
		}
	}
	tip := strings.Join(notes, "   ·   ")
	widgets.Tip(c, bar, tip).Draw(func(p *ui.Painter, r ui.Rect) {
		x := r.X
		for _, kind := range promptKinds {
			w := float32(shares[kind]) * r.W
			if w > 0 {
				paintPart(p, ui.Rect{X: x, Y: r.Y, W: max(1, w-2), H: r.H}, kind, focus.emphasis(promptCategory(kind)))
				x += w
			}
		}
	})
	widgets.Tip(c, ui.Row(c).FillWidth().Wrap().Gap(4).PaddingY(8), tip).Children(func() {
		for _, kind := range promptKinds {
			if shares[kind] < .01 {
				continue
			}
			row := ui.Row(c.Key("占比 " + kind)).Gap(6).PaddingX(8).Height(26).Shrink(0).AlignItems(ui.Center)
			linkPromptRow(row, promptCategory(kind), &focus)
			row.Children(func() {
				partSwatch(c, kind)
				widgets.Label(c, partNames[kind]+" "+widgets.Pct(shares[kind]), 13, widgets.Body)
			})
		}
	})
}

type promptCell struct {
	kind string
	item int
}

func promptCategory(kind string) promptCell {
	return promptCell{kind: kind, item: -1}
}

func (cell promptCell) opens() bool {
	return cell.kind != "" && cell.kind != gateway.PartUpstream
}

// An empty kind is the free space in a real window. A separate flag
// distinguishes hovering that area from having no selection.
type promptHighlight struct {
	promptCell
	active bool
}

func partTip(p *gateway.Prompt, part gateway.PromptPart, index int) string {
	title := widgets.Fallback(partNames[part.Kind], part.Kind) + "   ·   " + widgets.Number(part.Tokens) + " Token"
	if part.Kind != "" && p.Tokens > 0 {
		title += "   ·   占提示词 " + widgets.Pct(float64(part.Tokens)/float64(p.Tokens))
	}
	lines := []string{title}
	if index >= 0 && index < len(part.Items) {
		it := part.Items[index]
		lines = append(lines, promptItemName(promptEntry(it))+"   "+widgets.Number(it.Tokens)+" Token")
	}
	for i, it := range part.Items {
		if len(lines) == 5 {
			break
		}
		if i != index {
			lines = append(lines, promptItemName(promptEntry(it))+"   "+widgets.Number(it.Tokens)+" Token")
		}
	}
	if len(part.Items) > 4 {
		lines = append(lines, fmt.Sprintf("另有 %d 项", len(part.Items)-4))
	}
	if note := partNotes[part.Kind]; note != "" {
		lines = append(lines, note)
	}
	return strings.Join(lines, "\n")
}

const gridSide = 20

const gridCount = gridSide * gridSide

// Allocate whole cells by largest remainder. Very small components get
// one visible cell, taken from the larger components when possible.
func promptCells(prompt *gateway.Prompt) [gridCount]promptCell {
	var cells [gridCount]promptCell
	for i := range cells {
		cells[i].item = -1
	}
	if prompt == nil || prompt.Tokens <= 0 {
		return cells
	}
	type portion struct {
		part      gateway.PromptPart
		count     int
		remainder float64
	}
	var parts []portion
	total := 0
	for _, kind := range promptKinds {
		for _, part := range prompt.Parts {
			if part.Kind == kind && part.Tokens > 0 {
				parts = append(parts, portion{part: part})
				total += part.Tokens
				break
			}
		}
	}
	if total == 0 {
		return cells
	}
	scale := max(prompt.Window, prompt.Tokens)
	used := max(len(parts), int(math.Round(float64(prompt.Tokens)*gridCount/float64(scale))))
	left := used
	order := make([]int, len(parts))
	for i := range parts {
		f := &parts[i]
		want := float64(f.part.Tokens) * float64(used) / float64(total)
		f.count = max(1, int(want))
		f.remainder = want - math.Floor(want)
		left -= f.count
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		switch {
		case parts[a].remainder > parts[b].remainder:
			return -1
		case parts[a].remainder < parts[b].remainder:
			return 1
		}
		return 0
	})
	for i := 0; i < left; i++ {
		parts[order[i]].count++
	}
	for i := len(parts) - 1; i >= 0 && left < 0; i-- {
		n := min(parts[i].count-1, -left)
		parts[i].count -= n
		left += n
	}
	idx := 0
	for _, p := range parts {
		items := p.part.Items
		itemTotal := 0
		for _, item := range items {
			itemTotal += item.Tokens
		}
		item, start := 0, 0
		for n := 0; n < p.count; n++ {
			cell := promptCategory(p.part.Kind)
			if len(items) > 0 {
				mid := (float64(n) + .5) * float64(itemTotal) / float64(p.count)
				for item+1 < len(items) && float64(start+items[item].Tokens) < mid {
					start += items[item].Tokens
					item++
				}
				cell.item = item
			}
			cells[idx] = cell
			idx++
		}
	}
	return cells
}

func (d *Inspector) contextSpark(c *ui.Context, s *ContextSession, key string, width float32) {
	if len(s.Points) == 0 {
		ui.Box(c).Width(width)
		return
	}
	name := "窗口趋势 " + key
	b := ui.Box(c.Key(name)).Label(name).Size(width, 36)
	mx, _, hover := widgets.ChartPointer(c, b)
	relative := (mx - 3) / max(1, b.Bounds().W-6)
	i := max(0, min(len(s.Points)-1, int(math.Round(float64(relative)*float64(len(s.Points)-1)))))
	pt := s.Points[i]
	if hover {
		note := fmt.Sprintf("第 %d 次请求   ·   %s Token", max(0, s.Requests-len(s.Points))+i+1, widgets.Number(pt.Tokens))
		if pt.Window > 0 {
			note += "   ·   " + widgets.Pct(float64(pt.Tokens)/float64(pt.Window))
		}
		widgets.Tip(c, b, note+"\n"+pt.Time.In(widgets.DisplayZone()).Format(time.DateTime)+"\n点击查看请求路由，右键查看上下文或回复")
	}
	b.Cursor(ui.CursorPointer).OnClick(func() {
		d.OpenRoute(stats.Request{Route: pt.ID, At: pt.Time})
	})
	d.contextPointMenu(b, name, s, pt)
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		step := (r.W - 6) / float32(max(1, len(s.Points)-1))
		top := max(1, float32(s.Peak)*1.2)
		if s.Window > 0 && float32(s.Peak) > float32(s.Window)*.6 {
			top = float32(max(s.Peak, s.Window))
			y := r.Y + r.H - 4 - (r.H-8)*float32(s.Window)/top
			p.Line(r.X, y, r.X+r.W, y, 1, widgets.Line)
		}
		var path ui.Path
		for j, pt := range s.Points {
			x, y := r.X+3+float32(j)*step, r.Y+r.H-4-(r.H-8)*float32(pt.Tokens)/top
			if len(s.Points) == 1 {
				x = r.X + r.W/2
			}
			if j == 0 {
				path.MoveTo(x, y)
			} else {
				path.LineTo(x, y)
			}
			if hover && j == i || !hover && j == len(s.Points)-1 {
				p.Fill(ui.Rect{X: x - 2.5, Y: y - 2.5, W: 5, H: 5}, widgets.Ink, 2.5)
			}
		}
		p.StrokePath(&path, 1.55, widgets.Body)
	})
}

func (d *Inspector) contextTimeline(c *ui.Context, s *ContextSession, id int64) {
	n := len(s.Points)
	if n == 0 {
		return
	}
	pts := s.Points
	b := ui.Box(c.Key("请求时间线")).Label("请求时间线").FillWidth().Height(60)
	mx, _, hover := widgets.ChartPointer(c, b)
	at := min(n-1, max(0, int(mx/max(1, b.Bounds().W)*float32(n))))
	point := pts[at]
	if hover {
		text := fmt.Sprintf("%s   ·   #%d\n%s Token", point.Time.In(widgets.DisplayZone()).Format(time.DateTime), point.ID, widgets.Number(point.Tokens))
		if point.Window > 0 {
			text += "   ·   " + widgets.Pct(float64(point.Tokens)/float64(point.Window))
		}
		if !point.CacheUnknown {
			text += "   ·   读取 " + widgets.Number(point.Cache)
		}
		if !d.Focus.Active() || point.ID == id {
			text += "\n点击查看本次请求的路由"
		} else {
			text += "\n点击切换窗口，右键查看路由"
		}
		widgets.Tip(c, b, text)
	}
	b.Cursor(ui.CursorPointer).OnClick(func() {
		if !d.Focus.Active() || point.ID == id {
			d.OpenRoute(stats.Request{Route: point.ID, At: point.Time})
			return
		}
		d.selectContextPoint(s, point)
	})
	d.contextPointMenu(b, "请求时间线", s, point)
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		step := r.W / float32(n)
		w := max(.65, min(26, step*.77))
		base := r.Y + r.H - 1
		p.Line(r.X, base, r.X+r.W, base, 1, widgets.Line)
		for i, pt := range pts {
			h := (r.H - 4) * min(1, float32(pt.Tokens)/float32(max(s.Peak, 1)))
			x := r.X + (float32(i)+.5)*step
			col := widgets.Dim
			if pt.ID == id || hover && i == at {
				col = widgets.Ink
			}
			p.Fill(ui.Rect{X: x - w/2, Y: base - h, W: w, H: max(h, 1)}, col, 1)
		}
	})
	widgets.Row(c, 30).Children(func() {
		widgets.Label(c, pts[0].Time.In(widgets.DisplayZone()).Format("01/02 15:04"), 12, widgets.Body)
		ui.Spacer(c)
		i := slices.IndexFunc(pts, func(pt ContextPoint) bool { return pt.ID == id })
		if i >= 0 && n > 1 {
			for j, key := range []string{"prev", "next"} {
				if j == 1 {
					d.contextPointPicker(c, s, i)
				}
				next := i + 2*j - 1
				title := []string{"上一次请求", "下一次请求"}[j]
				widgets.Tip(c, widgets.Action(c, title, func() {
					if next >= 0 && next < n {
						d.selectContextPoint(s, pts[next])
					}
				}).Size(30, 28).Disabled(next < 0 || next >= n), title+"   "+[]string{"←", "→"}[j]).Children(func() { widgets.Icon(c, key, 15, widgets.Body) })
			}
			ui.Spacer(c)
		}
		if n > 1 {
			widgets.Label(c, pts[n-1].Time.In(widgets.DisplayZone()).Format("01/02 15:04"), 12, widgets.Body)
		}
	})
}

func (d *Inspector) contextPointPicker(c *ui.Context, s *ContextSession, current int) {
	const key = "定位上下文请求"
	n := len(s.Points)
	offset := max(0, s.Requests-n)
	which := offset + current + 1
	tip := "按序号、时间或路由 ID 跳转"
	if offset > 0 {
		tip += fmt.Sprintf("\n时间线包含最近 %d 次请求，从第 %d 次开始", n, offset+1)
	}
	p := &d.Picker
	anchor := widgets.Tip(c, widgets.Action(c, key, func() {
		if p.Open && p.Key == key {
			p.Open = false
			return
		}
		opts := make([]widgets.Item, n)
		for i, point := range s.Points {
			id := RouteKey(point.ID)
			name := fmt.Sprintf("%d   %s   #%s", i+offset+1, point.Time.In(widgets.DisplayZone()).Format("01/02 15:04:05"), id)
			opts[i] = widgets.Item{ID: id, Name: name, Note: widgets.ShortNum(point.Tokens)}
		}
		*p = widgets.UsagePicker{Key: key, Open: true, Focus: true, Cursor: current, Options: opts, Visible: slices.Clone(opts)}
		p.List.ScrollIntoView(current)
	}).Height(28).Gap(4).PaddingX(5), tip)
	anchor.Children(func() {
		widgets.Label(c, fmt.Sprintf("%d / %d", which, offset+n), 13, widgets.Ink)
		ui.Icon(c, widgets.DownIcon).Size(12, 12).TextColor(widgets.Body)
	})
	if p.Open && p.Key == key {
		p.Popup(c, anchor, "序号、时间或路由 ID", RouteKey(s.Points[current].ID), false, true, func(id string) {
			for _, pt := range s.Points {
				if RouteKey(pt.ID) == id {
					d.selectContextPoint(s, pt)
					break
				}
			}
		})
	}
}

func (d *Inspector) contextPointMenu(b ui.Element, name string, s *ContextSession, pt ContextPoint) {
	// The menu gets rebuilt as the pointer moves onto its items. Keep the
	// request under the original press, even if another bar is underneath.
	open := false
	b.PopoverMenu(func(m *ui.Menu) {
		open = true
		if d.MenuPointKey != name {
			d.menuPoint, d.MenuPointKey = pt, name
		}
		pt := d.menuPoint
		if m.Item("请求路由 · #" + RouteKey(pt.ID)).Chosen() {
			d.OpenRoute(stats.Request{Route: pt.ID, At: pt.Time})
		}
		if m.Item("查看这一轮的上下文").Chosen() {
			d.selectContextPoint(s, pt)
		}
		if m.Item("查看模型回复").Chosen() {
			d.OpenPromptReply(pt)
		}
	})
	if !open && d.MenuPointKey == name {
		d.MenuPointKey = ""
	}
}

func (d *Inspector) StepContext(delta int) {
	v := d.ContextDetail.Data
	if v == nil || v.Series == nil {
		return
	}
	s := v.Series
	i := slices.IndexFunc(s.Points, func(p ContextPoint) bool { return p.ID == v.Point.ID })
	if i >= 0 && i+delta >= 0 && i+delta < len(s.Points) {
		d.selectContextPoint(s, s.Points[i+delta])
	}
}

func (d *Inspector) selectContextPoint(s *ContextSession, pt ContextPoint) {
	if pt.ID <= 0 {
		return
	}
	d.lastSeries = s
	f := s.Target()
	f.At, f.Route = pt.Time, pt.ID
	if d.Focus.Active() && d.ContextDetail.Data != nil && d.ContextDetail.Data.Series != nil && d.ContextDetail.Data.Series.Key == s.Key && d.ContextDetail.Data.Series.Agent == s.Agent {
		d.Next = nil
		d.Host.Arrive(core.Location{Section: "01-Usage", Tab: "上下文", Query: d.Base(), Focus: f})
		return
	}
	d.ShowContext(f)
}

func contextHeadroom(p *gateway.Prompt, s *ContextSession) string {
	if p.Window <= 0 {
		return "窗口大小未知"
	}
	free := max(0, p.Window-p.Tokens)
	if s != nil {
		var growth []int
		for i := 1; i < len(s.Points); i++ {
			if delta := s.Points[i].Tokens - s.Points[i-1].Tokens; delta > 0 {
				growth = append(growth, delta)
			}
		}
		if n := len(growth); n > 0 {
			// Magpie takes the upper middle positive step across the
			// session, even while inspecting an earlier request.
			slices.Sort(growth)
			left := free / growth[n/2]
			if left >= 999 {
				return "可用空间充足"
			}
			return fmt.Sprintf("预计可再请求 %d 次", left)
		}
	}
	return "剩余 " + widgets.ShortNum(free) + " Token"
}

func (d *Inspector) PromptActions(c *ui.Context, point ContextPoint) {
	widgets.Button(c, "请求路由", false, func() { d.OpenRoute(stats.Request{Route: point.ID, At: point.Time}) }).Disabled(point.ID <= 0).MarginRight(10)
	widgets.Button(c, "查看回复", false, func() { d.OpenPromptReply(point) }).Disabled(point.ID <= 0).MarginRight(10)
}

func (d *Inspector) promptWindow(c *ui.Context, r RequestPrompt, s *ContextSession) {
	p := r.Prompt
	if p == nil {
		return
	}
	used := widgets.ShortNum(p.Tokens)
	title := "提示词 Token"
	if p.Window > 0 {
		ratio := float64(p.Tokens) / float64(p.Window)
		used = widgets.Pct(ratio)
		switch {
		case ratio >= .9:
			title = "上下文接近上限"
		case ratio >= .75:
			title = "上下文空间偏紧"
		default:
			title = "上下文占用"
		}
	}
	ui.Row(c).FillWidth().Padding(10, 17).Gap(24).MarginTop(2).Border(1, widgets.Line).Background(widgets.Soft).Radius(5).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(154).Gap(4).Children(func() {
			widgets.Label(c, title, 14, widgets.Body)
			widgets.Label(c, used, 30, widgets.Ink).FontWeight(700).LetterSpacing(-.8)
			room := contextHeadroom(p, s)
			widgets.Tip(c, widgets.Label(c, room, 13, widgets.Body), "按时间线上提示词正增长量的中位数估算")
		})
		widgets.Flex(ui.Column(c)).Children(func() {
			if s != nil && len(s.Points) > 1 {
				d.contextTimeline(c, s, r.Point.ID)
				return
			}
			widgets.KeyValue(c, "请求时间", r.Point.Time.In(widgets.DisplayZone()).Format(time.DateTime))
			widgets.KeyValue(c, "Agent", widgets.ContextAgentName(r.agent))
		})
	})
	amount := widgets.Number(p.Tokens)
	if p.Window > 0 {
		amount += " / " + widgets.Number(p.Window)
	}
	if !p.Counted {
		amount = "约 " + amount
	}
	widgets.Row(c, 60).Gap(10).Children(func() {
		widgets.Heading(c, "上下文窗口")
		source := "供应商计量，按实际请求估算各部分占比"
		if !p.Counted {
			source = "按 Agent 发出的请求内容估算"
		}
		widgets.Tip(c, widgets.Flex(widgets.Label(c, amount+" Token", 14, widgets.Body)), amount+" Token   ·   "+source)
		total := r.Point.CacheTotal
		if total == 0 {
			total = r.Point.Tokens
		}
		if p.Counted && !r.Point.CacheUnknown && total > 0 {
			widgets.Tip(c, widgets.Label(c, "已读缓存 "+widgets.ShortNum(r.Point.Cache), 14, widgets.Body), widgets.Number(r.Point.Cache)+" / "+widgets.Number(total)+" · 命中 "+usage.HitPct(float64(r.Point.Cache)/float64(total)))
		}
		for i, name := range []string{"方格", "矩形图"} {
			widgets.Segment(c, "上下文"+name, name, d.Options.ContextMap == (i == 1), func() { d.Options.ContextMap = i == 1; d.Host.SavePreferences() })
		}
	})
	var focus promptHighlight
	d.PreparePrompt(r)
	d.windowParts(c, r, &focus)
	widgets.Row(c, 58).Gap(10).Children(func() {
		id := r.Point.ID
		measured := "估算"
		if p.Counted {
			measured = "供应商计量"
		}
		meta := []string{r.Point.Time.In(widgets.DisplayZone()).Format("15:04:05"), "#" + RouteKey(id), measured}
		if s != nil && s.Compacts > 0 {
			meta = append(meta, fmt.Sprintf("压缩 %d 次", s.Compacts))
		}
		if p.Turns > 0 {
			meta = append(meta, widgets.Number(p.Turns)+" 轮对话")
		}
		if p.Held {
			meta = append(meta, "含上游保留的历史")
		}
		note := strings.Join(meta, "   ·   ")
		widgets.Tip(c, widgets.Flex(widgets.Label(c, note, 13, widgets.Body)), note)
		if !d.Focus.Active() && !d.RouteContext {
			d.PromptActions(c, r.Point)
		}
	})
	d.promptContents(c, r, &focus)
}

func (d *Inspector) windowParts(c *ui.Context, r RequestPrompt, focus *promptHighlight) {
	if len(r.Prompt.Parts) == 0 {
		widgets.KeyValue(c, "提示词构成", "路由未保存分类")
		return
	}
	width, h := c.Size()
	if d.ContentWidth > 0 {
		width = d.ContentWidth
	}
	// Whole steps keep the gutters even across all twenty columns.
	step := float32(math.Round(float64(h) / 55))
	edge := gridSide * min(12, max(10, step))
	lineHeight := min(float32(38), max(29, h*.055))
	card := ui.Row(c).FillWidth().Gap(24).Border(1, widgets.Line).Background(widgets.Soft).Radius(5).Padding(14, 16).AlignItems(ui.Center)
	if width < 600 {
		edge = 200
		card.Gap(14).Padding(12)
	}
	if width < 490 {
		card.Column()
	}
	card.Children(func() {
		d.promptChart(c, r, edge, focus)
		legend := ui.Column(c)
		if width < 490 {
			legend.FillWidth()
		} else {
			widgets.Flex(legend)
		}
		legend.Children(func() {
			for _, part := range d.PromptLayout.parts {
				if part.Tokens > 0 {
					d.promptLegendRow(c, r, part, lineHeight, focus)
				}
			}
		})
	})
}

func (d *Inspector) promptChart(c *ui.Context, r RequestPrompt, edge float32, focus *promptHighlight) {
	grid := ui.Box(c.Key("上下文分布")).Label("上下文分布").Size(edge, edge).Shrink(0)
	cells, tiles, useMap := d.PromptLayout.Cells, d.PromptLayout.Tiles, d.Options.ContextMap
	grid.Draw(func(p *ui.Painter, b ui.Rect) {
		if useMap {
			paintMap(p, b, tiles, *focus)
		} else {
			paintGrid(p, b, cells, *focus)
		}
	})
	mx, my, hover := widgets.ChartPointer(c, grid)
	b := grid.Bounds()
	if !hover || b.W <= 0 || b.H <= 0 {
		return
	}
	x, y := mx/b.W, my/b.H
	var cell promptCell
	if useMap {
		cell = tileAt(tiles, x, y)
	} else {
		col := min(gridSide-1, max(0, int(x*gridSide)))
		row := min(gridSide-1, max(0, int(y*gridSide)))
		cell = cells[row*gridSide+col]
	}
	*focus = promptHighlight{cell, true}
	for _, part := range d.PromptLayout.parts {
		if part.Kind != cell.kind {
			continue
		}
		widgets.Tip(c, grid, partTip(r.Prompt, part, cell.item))
		if cell.opens() {
			grid.Cursor(ui.CursorPointer).OnClick(func() { d.openPromptItem(r.Point, part, cell.item) })
		}
		return
	}
}

func (d *Inspector) promptLegendRow(c *ui.Context, r RequestPrompt, part gateway.PromptPart, height float32, focus *promptHighlight) {
	cell := promptCategory(part.Kind)
	name := widgets.Fallback(partNames[part.Kind], part.Kind)
	row := ui.Row(c.Key("组成 " + part.Kind)).Label(name).FillWidth().Height(height).Gap(8).PaddingX(8).AlignItems(ui.Center)
	if cell.opens() {
		row.Cursor(ui.CursorPointer).OnClick(func() { d.openPromptPart(r.Point, part) })
	}
	linkPromptRow(row, cell, focus)
	widgets.Tip(c, row, partTip(r.Prompt, part, -1))
	row.Children(func() {
		partSwatch(c, part.Kind)
		widgets.Flex(widgets.Label(c, name, 14, widgets.Ink))
		widgets.Label(c, widgets.Number(part.Tokens), 14, widgets.Ink).Font(widgets.Tokens.Font.Mo).Shrink(0)
		if r.Prompt.Window > 0 {
			share := float64(part.Tokens) / float64(r.Prompt.Window)
			widgets.Label(c, widgets.Pct(share), 13, widgets.Body).Font(widgets.Tokens.Font.Mo).Width(58).Shrink(0).TextAlign(ui.End)
		}
		if cell.opens() {
			widgets.Icon(c, "next", 14, widgets.Body)
		} else {
			ui.Box(c).Size(14, 14).Shrink(0)
		}
	})
}

func paintGrid(p *ui.Painter, b ui.Rect, cells *[gridCount]promptCell, focus promptHighlight) {
	// A small item can fall between cell midpoints. Keep its category
	// visible without changing the exact item linked to the ranking.
	if focus.active && focus.item >= 0 && !slices.Contains(cells[:], focus.promptCell) {
		focus.item = -1
	}
	step := b.W / gridSide
	for i, cell := range cells {
		x, y := b.X+float32(i%gridSide)*step, b.Y+float32(i/gridSide)*step
		paintPart(p, ui.Rect{X: x + 1, Y: y + 1, W: step - 2, H: step - 2}, cell.kind, focus.emphasis(cell))
	}
}
