package main

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/usage"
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

func partColor(kind string) ui.Color {
	switch kind {
	case "system":
		return ink
	case "tools":
		return ink.Alpha(.84)
	case "skills":
		return ink.Alpha(.7)
	case "memory":
		return ink.Alpha(.57)
	case "files":
		return ink.Alpha(.47)
	case "results":
		return ink.Alpha(.37)
	case "chat":
		return ink.Alpha(.28)
	case "upstream":
		return ink.Alpha(.19)
	default:
		return shade
	}
}

func promptShares(c *ui.Context, shares map[string]float64) {
	if len(shares) == 0 {
		return
	}
	var notes []string
	for _, kind := range promptKinds {
		if share := shares[kind]; share > 0 {
			notes = append(notes, partNames[kind]+" "+pct(share))
		}
	}
	tip := strings.Join(notes, "   ·   ")
	ui.Box(c).FillWidth().Height(10).MarginTop(9).Tooltip(tip).Draw(func(p *ui.Painter, r ui.Rect) {
		x := r.X
		for _, kind := range promptKinds {
			w := float32(shares[kind]) * r.W
			if w > 0 {
				p.Fill(ui.Rect{X: x, Y: r.Y, W: max(1, w-2), H: r.H}, partColor(kind), 1)
				x += w
			}
		}
	})
	ui.Row(c).FillWidth().Wrap().Gap(15).PaddingY(10).Tooltip(tip).Children(func() {
		for _, kind := range promptKinds {
			if shares[kind] < .01 {
				continue
			}
			ui.Row(c).Gap(6).Shrink(0).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(9, 9).Background(partColor(kind))
				label(c, partNames[kind]+" "+pct(shares[kind]), 13, body)
			})
		}
	})
}

type promptCell struct {
	kind string
	item int
}

// An empty kind is the free space in a real window. A separate flag
// distinguishes hovering that area from having no selection.
type promptHighlight struct {
	promptCell
	active bool
}

func (f promptHighlight) matches(cell promptCell) bool {
	return !f.active || f.kind == cell.kind && (f.item < 0 || cell.item < 0 || f.item == cell.item)
}

func partTip(p *gateway.Prompt, part gateway.PromptPart, index int) string {
	title := fallback(partNames[part.Kind], part.Kind) + "   ·   " + number(part.Tokens) + " Token"
	if part.Kind != "" && p.Tokens > 0 {
		title += "   ·   占提示词 " + pct(float64(part.Tokens)/float64(p.Tokens))
	}
	lines := []string{title}
	if index >= 0 && index < len(part.Items) {
		it := part.Items[index]
		lines = append(lines, promptItemName(promptEntry(it))+"   "+number(it.Tokens)+" Token")
	}
	for i, it := range part.Items {
		if len(lines) == 5 {
			break
		}
		if i != index {
			lines = append(lines, promptItemName(promptEntry(it))+"   "+number(it.Tokens)+" Token")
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
			cell := promptCell{kind: p.part.Kind, item: -1}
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

func (d *desktop) contextSpark(c *ui.Context, s *contextSession, key string, width float32) {
	if len(s.Points) == 0 {
		ui.Box(c).Width(width)
		return
	}
	name := "窗口趋势 " + key
	b := ui.Box(c.Key(name)).Label(name).Size(width, 36)
	mx, _, hover := b.PointerPosition()
	relative := (mx - 3) / max(1, b.Bounds().W-6)
	i := max(0, min(len(s.Points)-1, int(math.Round(float64(relative)*float64(len(s.Points)-1)))))
	pt := s.Points[i]
	if hover {
		note := fmt.Sprintf("第 %d 次请求   ·   %s Token", max(0, s.Requests-len(s.Points))+i+1, number(pt.Tokens))
		if pt.Window > 0 {
			note += "   ·   " + pct(float64(pt.Tokens)/float64(pt.Window))
		}
		b.Tooltip(note + "\n" + pt.Time.Local().Format(time.DateTime) + "\n点击查看请求路由，右键查看上下文或回复")
	}
	b.Cursor(ui.CursorPointer).OnClick(func() {
		d.openRoute(stats.Request{Route: pt.ID, At: pt.Time})
	})
	d.contextPointMenu(b, name, s, pt)
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		step := (r.W - 6) / float32(max(1, len(s.Points)-1))
		top := max(1, float32(s.Peak)*1.2)
		if s.Window > 0 && float32(s.Peak) > float32(s.Window)*.6 {
			top = float32(max(s.Peak, s.Window))
			y := r.Y + r.H - 4 - (r.H-8)*float32(s.Window)/top
			p.Line(r.X, y, r.X+r.W, y, 1, line)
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
				p.Fill(ui.Rect{X: x - 2.5, Y: y - 2.5, W: 5, H: 5}, ink, 2.5)
			}
		}
		p.StrokePath(&path, 1.55, body)
	})
}

func (d *desktop) contextTimeline(c *ui.Context, s *contextSession, id int64) {
	n := len(s.Points)
	if n == 0 {
		return
	}
	pts := s.Points
	b := ui.Box(c.Key("请求时间线")).Label("请求时间线").FillWidth().Height(60)
	mx, _, hover := b.PointerPosition()
	at := min(n-1, max(0, int(mx/max(1, b.Bounds().W)*float32(n))))
	point := pts[at]
	if hover {
		text := fmt.Sprintf("%s   ·   #%d\n%s Token", point.Time.Local().Format(time.DateTime), point.ID, number(point.Tokens))
		if point.Window > 0 {
			text += "   ·   " + pct(float64(point.Tokens)/float64(point.Window))
		}
		if !point.CacheUnknown {
			text += "   ·   读取 " + number(point.Cache)
		}
		if !d.focus.active() || point.ID == id {
			text += "\n点击查看本次请求的路由"
		} else {
			text += "\n点击切换窗口，右键查看路由"
		}
		b.Tooltip(text)
	}
	b.Cursor(ui.CursorPointer).OnClick(func() {
		if !d.focus.active() || point.ID == id {
			d.openRoute(stats.Request{Route: point.ID, At: point.Time})
			return
		}
		d.selectContextPoint(s, point)
	})
	d.contextPointMenu(b, "请求时间线", s, point)
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		step := r.W / float32(n)
		w := max(.65, min(26, step*.77))
		base := r.Y + r.H - 1
		p.Line(r.X, base, r.X+r.W, base, 1, line)
		for i, pt := range pts {
			h := (r.H - 4) * min(1, float32(pt.Tokens)/float32(max(s.Peak, 1)))
			x := r.X + (float32(i)+.5)*step
			col := dim
			if pt.ID == id || hover && i == at {
				col = ink
			}
			p.Fill(ui.Rect{X: x - w/2, Y: base - h, W: w, H: max(h, 1)}, col, 1)
		}
	})
	row(c, 30).Children(func() {
		label(c, pts[0].Time.Local().Format("01/02 15:04"), 12, body)
		ui.Spacer(c)
		i := slices.IndexFunc(pts, func(pt contextPoint) bool { return pt.ID == id })
		if i >= 0 && n > 1 {
			for j, key := range []string{"prev", "next"} {
				if j == 1 {
					d.contextPointPicker(c, s, i)
				}
				next := i + 2*j - 1
				title := []string{"上一次请求", "下一次请求"}[j]
				action(c, title, func() {
					if next >= 0 && next < n {
						d.selectContextPoint(s, pts[next])
					}
				}).Size(30, 28).Disabled(next < 0 || next >= n).Tooltip(title + "   " + []string{"←", "→"}[j]).Children(func() { icon(c, key, 15, body) })
			}
			ui.Spacer(c)
		}
		if n > 1 {
			label(c, pts[n-1].Time.Local().Format("01/02 15:04"), 12, body)
		}
	})
}

func (d *desktop) contextPointPicker(c *ui.Context, s *contextSession, current int) {
	const key = "定位上下文请求"
	n := len(s.Points)
	offset := max(0, s.Requests-n)
	which := offset + current + 1
	tip := "按序号、时间或路由 ID 跳转"
	if offset > 0 {
		tip += fmt.Sprintf("\n时间线包含最近 %d 次请求，从第 %d 次开始", n, offset+1)
	}
	p := &d.picker
	anchor := action(c, key, func() {
		if p.open && p.key == key {
			p.open = false
			return
		}
		opts := make([]item, n)
		for i, point := range s.Points {
			id := routeKey(point.ID)
			name := fmt.Sprintf("%d   %s   #%s", i+offset+1, point.Time.Local().Format("01/02 15:04:05"), id)
			opts[i] = item{id, name, shortNum(point.Tokens)}
		}
		*p = usagePicker{key: key, open: true, focus: true, cursor: current, options: opts, visible: slices.Clone(opts)}
		p.list.ScrollIntoView(current)
	}).Height(28).Gap(4).PaddingX(5).Tooltip(tip)
	anchor.Children(func() {
		label(c, fmt.Sprintf("%d / %d", which, offset+n), 13, ink)
		ui.Icon(c, downIcon).Size(12, 12).TextColor(body)
	})
	if p.open && p.key == key {
		p.popup(c, anchor, "序号、时间或路由 ID", routeKey(s.Points[current].ID), false, true, func(id string) {
			for _, pt := range s.Points {
				if routeKey(pt.ID) == id {
					d.selectContextPoint(s, pt)
					break
				}
			}
		})
	}
}

func (d *desktop) contextPointMenu(b ui.Element, name string, s *contextSession, pt contextPoint) {
	// The menu gets rebuilt as the pointer moves onto its items. Keep the
	// request under the original press, even if another bar is underneath.
	open := false
	b.PopoverMenu(func(m *ui.Menu) {
		open = true
		if d.menuPointKey != name {
			d.menuPoint, d.menuPointKey = pt, name
		}
		pt := d.menuPoint
		if m.Item("请求路由 · #" + routeKey(pt.ID)).Chosen() {
			d.openRoute(stats.Request{Route: pt.ID, At: pt.Time})
		}
		if m.Item("查看这一轮的上下文").Chosen() {
			d.selectContextPoint(s, pt)
		}
		if m.Item("查看模型回复").Chosen() {
			d.openPromptReply(pt)
		}
	})
	if !open && d.menuPointKey == name {
		d.menuPointKey = ""
	}
}

func (d *desktop) stepContext(delta int) {
	v := d.contextDetail.data
	if v == nil || v.series == nil {
		return
	}
	s := v.series
	i := slices.IndexFunc(s.Points, func(p contextPoint) bool { return p.ID == v.point.ID })
	if i >= 0 && i+delta >= 0 && i+delta < len(s.Points) {
		d.selectContextPoint(s, s.Points[i+delta])
	}
}

func (d *desktop) selectContextPoint(s *contextSession, pt contextPoint) {
	if pt.ID <= 0 {
		return
	}
	d.lastSeries = s
	f := s.target()
	f.at, f.route = pt.Time, pt.ID
	if d.focus.active() && d.contextDetail.data != nil && d.contextDetail.data.series != nil && d.contextDetail.data.series.Key == s.Key && d.contextDetail.data.series.Agent == s.Agent {
		d.next = nil
		d.arrive(location{section: "01-Usage", tab: "上下文", query: d.base(), focus: f})
		return
	}
	d.showContext(f)
}

func contextHeadroom(p *gateway.Prompt, s *contextSession) string {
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
	return "剩余 " + shortNum(free) + " Token"
}

func (d *desktop) promptActions(c *ui.Context, point contextPoint) {
	button(c, "请求路由", false, func() { d.openRoute(stats.Request{Route: point.ID, At: point.Time}) }).Disabled(point.ID <= 0).MarginRight(10)
	button(c, "查看回复", false, func() { d.openPromptReply(point) }).Disabled(point.ID <= 0).MarginRight(10)
}

func (d *desktop) promptWindow(c *ui.Context, r requestPrompt, s *contextSession) {
	p := r.prompt
	if p == nil {
		return
	}
	used := shortNum(p.Tokens)
	title := "提示词 Token"
	if p.Window > 0 {
		ratio := float64(p.Tokens) / float64(p.Window)
		used = pct(ratio)
		switch {
		case ratio >= .9:
			title = "上下文接近上限"
		case ratio >= .75:
			title = "上下文空间偏紧"
		default:
			title = "上下文占用"
		}
	}
	ui.Row(c).FillWidth().Padding(10, 17).Gap(24).MarginTop(2).Border(1, line).Background(soft).Radius(5).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(154).Gap(4).Children(func() {
			label(c, title, 14, body)
			label(c, used, 30, ink).FontWeight(700).LetterSpacing(-.8)
			room := contextHeadroom(p, s)
			label(c, room, 13, body).Tooltip("按时间线上提示词正增长量的中位数估算")
		})
		flex(ui.Column(c)).Children(func() {
			if s != nil && len(s.Points) > 1 {
				d.contextTimeline(c, s, r.point.ID)
				return
			}
			keyValue(c, "请求时间", r.point.Time.Local().Format(time.DateTime))
			keyValue(c, "Agent", contextAgentName(r.agent))
		})
	})
	amount := number(p.Tokens)
	if p.Window > 0 {
		amount += " / " + number(p.Window)
	}
	if !p.Counted {
		amount = "约 " + amount
	}
	row(c, 60).Gap(10).Children(func() {
		heading(c, "上下文窗口")
		source := "供应商计量，按实际请求估算各部分占比"
		if !p.Counted {
			source = "按 Agent 发出的请求内容估算"
		}
		flex(label(c, amount+" Token", 14, body)).Tooltip(amount + " Token   ·   " + source)
		total := r.point.cacheTotal
		if total == 0 {
			total = r.point.Tokens
		}
		if p.Counted && !r.point.CacheUnknown && total > 0 {
			label(c, "已读缓存 "+shortNum(r.point.Cache), 14, body).Tooltip(number(r.point.Cache) + " / " + number(total) + " · 命中 " + usage.HitPct(float64(r.point.Cache)/float64(total)))
		}
		for i, name := range []string{"方格", "矩形图"} {
			segment(c, "上下文"+name, name, d.options.ContextMap == (i == 1), func() { d.options.ContextMap = i == 1; d.savePreferences() })
		}
	})
	var focus promptHighlight
	d.preparePrompt(r)
	d.windowParts(c, r, &focus)
	row(c, 58).Gap(10).Children(func() {
		id := r.point.ID
		measured := "估算"
		if p.Counted {
			measured = "供应商计量"
		}
		meta := []string{r.point.Time.Local().Format("15:04:05"), "#" + routeKey(id), measured}
		if s != nil && s.Compacts > 0 {
			meta = append(meta, fmt.Sprintf("压缩 %d 次", s.Compacts))
		}
		if p.Turns > 0 {
			meta = append(meta, number(p.Turns)+" 轮对话")
		}
		if p.Held {
			meta = append(meta, "含上游保留的历史")
		}
		note := strings.Join(meta, "   ·   ")
		flex(label(c, note, 13, body)).Tooltip(note)
		if !d.focus.active() && !d.routeContext {
			d.promptActions(c, r.point)
		}
	})
	d.promptContents(c, r, &focus)
}

func (d *desktop) windowParts(c *ui.Context, r requestPrompt, focus *promptHighlight) {
	p := r.prompt
	if len(p.Parts) == 0 {
		keyValue(c, "提示词构成", "路由未保存分类")
		return
	}
	parts := d.promptLayout.parts
	_, h := c.Size()
	edge := min(float32(250), max(195, h*.365))
	lineHeight := min(float32(39), max(32, h*.055))
	ui.Row(c).FillWidth().Gap(27).Border(1, line).Background(soft).Radius(5).Padding(16, 18).AlignItems(ui.Center).Children(func() {
		grid := ui.Box(c.Key("上下文分布")).Label("上下文分布").Size(edge, edge)
		cells, tiles, useMap := d.promptLayout.cells, d.promptLayout.tiles, d.options.ContextMap
		mx, my, hover := grid.PointerPosition()
		if hover && grid.Bounds().W > 0 && grid.Bounds().H > 0 {
			x, y := mx/grid.Bounds().W, my/grid.Bounds().H
			var cell promptCell
			if useMap {
				cell = tileAt(tiles, x, y)
			} else {
				col := min(gridSide-1, max(0, int(x*gridSide)))
				row := min(gridSide-1, max(0, int(y*gridSide)))
				cell = cells[row*gridSide+col]
			}
			*focus = promptHighlight{cell, true}
			for _, v := range parts {
				if v.Kind != cell.kind {
					continue
				}
				grid.Tooltip(partTip(p, v, cell.item))
				if v.Kind != "" && v.Kind != gateway.PartUpstream {
					grid.Cursor(ui.CursorPointer).OnClick(func() { d.openPromptItem(r.point, v, cell.item) })
				}
				break
			}
		}
		flex(ui.Column(c)).Children(func() {
			for _, v := range parts {
				if v.Tokens <= 0 {
					continue
				}
				b := ui.Row(c.Key("组成 " + v.Kind)).FillWidth().Height(lineHeight).Gap(11).AlignItems(ui.Center).PaddingX(6)
				name := fallback(partNames[v.Kind], v.Kind)
				b.Label(name)
				if v.Kind != "" && v.Kind != gateway.PartUpstream {
					b.Cursor(ui.CursorPointer).OnClick(func() { d.openPromptPart(r.point, v) })
				}
				if b.Hovered() {
					*focus = promptHighlight{promptCell{kind: v.Kind, item: -1}, true}
					b.Tooltip(partTip(p, v, -1))
				}
				if focus.active && v.Kind == focus.kind {
					b.Background(shade)
				}
				b.Children(func() {
					ui.Box(c).Size(11, 11).Background(partColor(v.Kind))
					flex(label(c, name, 14, ink))
					label(c, number(v.Tokens), 14, ink).Font(tokens.Font.Mo)
					if p.Window > 0 {
						label(c, pct(float64(v.Tokens)/float64(p.Window)), 13, body).Width(65).TextAlign(ui.End)
					}
					if v.Kind != "" && v.Kind != gateway.PartUpstream {
						icon(c, "next", 14, body)
					} else {
						ui.Box(c).Size(14, 14)
					}
				})
			}
		})
		grid.Draw(func(paint *ui.Painter, b ui.Rect) {
			if useMap {
				paintMap(paint, b, tiles, *focus)
				return
			}
			step := b.W / gridSide
			var stripes ui.Path
			for i, cell := range cells {
				x, y := b.X+float32(i%gridSide)*step, b.Y+float32(i/gridSide)*step
				color := partColor(cell.kind)
				if !focus.matches(cell) {
					color = ink.Alpha(.055)
				} else if focus.active && cell.kind == "" {
					color = ink.Alpha(.25)
				}
				sz := step - 2
				if cell.kind == gateway.PartResults && focus.matches(cell) {
					for j := float32(0); j < sz-2; j += 3 {
						stripes.MoveTo(x+j, y+sz)
						stripes.LineTo(x+j+2.5, y)
					}
				} else {
					paint.Fill(ui.Rect{X: x, Y: y, W: sz, H: sz}, color, .6)
				}
			}
			paint.StrokePath(&stripes, 1, partColor(gateway.PartResults))
		})
	})
}
