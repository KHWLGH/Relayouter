package inspector

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/maskrec"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type privacyLog struct {
	Masks      core.Dataset[MaskView]
	maskMenu   core.Collection
	maskBefore []int64
	maskFilter maskrec.Filter
	MaskTarget core.MaskTarget
}

type MaskView struct {
	Items   []widgets.Item
	Records map[string]maskrec.Record
	Summary maskrec.Summary
	more    bool
	last    int64
}

func (d *Inspector) OpenMaskedRecord(key int64) {
	d.openMaskTarget(core.MaskTarget{Key: key})
}

func (d *Inspector) openMaskTarget(target core.MaskTarget) {
	d.Host.Navigate(core.Location{Section: "02-Requests", Sub: "脱敏记录", Tab: "概览", Query: d.Base(), MaskTarget: target})
}

const maskPageSize = 50

// A notification may arrive while a request is still in flight, or after
// its record has moved off the first page. Trace links use the route ID.
func maskRecords(ctx context.Context, target core.MaskTarget, before int64, filter maskrec.Filter, query string) ([]maskrec.Record, bool) {
	if target.Key != 0 {
		if r, ok := maskrec.Get(target.Key); ok {
			return []maskrec.Record{r}, false
		}
		if target.Route == 0 {
			return nil, false
		}
	}
	if target.Route != 0 {
		if r, ok := maskrec.OfRoute(target.Route); ok {
			return []maskrec.Record{r}, false
		}
		// OfRoute only checks memory. A saved trace from an older session
		// can have a route ID but no record key. Look in the full log.
		before, filter = 0, maskrec.Filter{}
	}
	query = strings.TrimSpace(query)
	if query == "" && target.Route == 0 {
		return maskrec.List(before, maskPageSize, filter)
	}
	// List applies the structured filters before paging. Read further until
	// the next matching record is known, keeping only a page of results.
	var matches []maskrec.Record
	for ctx.Err() == nil {
		batch, more := maskrec.List(before, 1024, filter)
		for _, r := range batch {
			if target.Route != 0 {
				if r.Route == target.Route {
					return []maskrec.Record{r}, false
				}
				continue
			}
			if maskMatches(r, query) {
				if len(matches) == maskPageSize {
					return matches, true
				}
				matches = append(matches, r)
			}
		}
		if !more || len(batch) == 0 {
			break
		}
		before = batch[len(batch)-1].Key
	}
	return matches, false
}

func maskNote(r maskrec.Record) string {
	if r.Blocked {
		return "已拦截"
	}
	if r.N > 0 {
		return fmt.Sprintf("替换 %d 处", r.N)
	}
	for _, v := range r.Values {
		if v.Action == maskrec.Unread {
			return "图片未识别"
		}
	}
	return "仅提醒"
}

// Search only the identifiers and metadata the log can show. Never resolve
// placeholders, load a request body or inspect the text around a match.
func maskMatches(r maskrec.Record, query string) bool {
	if widgets.Matches(query, r.Model, r.Agent, r.Provider, r.What, strconv.FormatInt(r.Key, 10),
		r.Time.In(widgets.DisplayZone()).Format(time.DateTime), maskNote(r)) {
		return true
	}
	if r.Route != 0 && widgets.Matches(query, "#"+RouteKey(r.Route)) {
		return true
	}
	for _, v := range r.Values {
		if widgets.Matches(query, v.Placeholder, v.Kind, widgets.MaskKindName(v.Kind), v.By, maskFinder[v.By], v.Action, maskActions[v.Action]) {
			return true
		}
	}
	return false
}

var maskActions = map[string]string{"": "替换", "warn": "仅提醒", "block": "拦截", "unread": "图片未识别"}
var maskFinder = map[string]string{"rule": "内置规则", "yours": "自定义规则", "model": "模型", "word": "敏感词", "known": "已识别"}

func (d *Inspector) LoadMasks(force bool) {
	d.loadMasks(force || d.MaskTarget != (core.MaskTarget{}), false)
}

func (d *Inspector) loadMasks(force, typing bool) {
	filter, target, query := d.maskFilter, d.MaskTarget, d.maskMenu.Search
	var before int64
	if n := len(d.maskBefore); n > 0 {
		before = d.maskBefore[n-1]
	}
	core.LoadData(d.Runtime, &d.Masks, force, func(ctx context.Context) (*MaskView, error) {
		if typing {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(160 * time.Millisecond):
			}
		}
		records, more := maskRecords(ctx, target, before, filter, query)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		v := &MaskView{Summary: maskrec.Sum(7), Records: map[string]maskrec.Record{}, more: more}
		for _, r := range records {
			id := strconv.FormatInt(r.Key, 10)
			note := maskNote(r)
			v.Items = append(v.Items, widgets.Item{ID: id, Name: widgets.Fallback(r.Model, widgets.Fallback(r.Agent, r.What)), Note: r.Time.In(widgets.DisplayZone()).Format("01/02 15:04") + "  " + note})
			// Text is obtained separately, after checking the current policy.
			r.Snips = nil
			r.Sent = ""
			v.Records[id] = r
			v.last = r.Key
		}
		return v, ctx.Err()
	})
}

func (d *Inspector) MaskSummary(c *ui.Context, s maskrec.Summary, available float32) {
	full := i18n.F("近 7 天   请求 %s   替换 %s 处   拦截 %s   提醒 %s",
		widgets.Number(s.Requests), widgets.Number(s.N), widgets.Number(s.Blocked), widgets.Number(s.Warned))
	if s.Unread > 0 {
		full += "   " + i18n.F("图片未识别 %s 张", widgets.Number(s.Unread))
	}
	// Reserve the tabs and the clear action even with all five counters.
	fits := func(text string) bool {
		width, _ := c.MeasureText(0, ui.Span{Text: text, Size: 13, Font: c.Theme().Font})
		return width <= available
	}
	if fits(full) {
		widgets.Label(c, full, 13, widgets.Body)
	} else {
		first := i18n.F("7 天   %s 请求   %s 替换", widgets.ShortNum(s.Requests), widgets.ShortNum(s.N))
		second := i18n.F("%s 拦截   %s 提醒", widgets.ShortNum(s.Blocked), widgets.ShortNum(s.Warned))
		if s.Unread > 0 {
			second += "   " + widgets.ShortNum(s.Unread) + " " + i18n.T("未识别")
		}
		if compact := first + "   " + second; fits(compact) {
			widgets.Tip(c, widgets.Label(c, compact, 13, widgets.Body), full)
		} else {
			widgets.Tip(c, ui.Column(c).AlignItems(ui.End).MinWidth(0).Shrink(1), full).Children(func() {
				widgets.Label(c, first, 13, widgets.Body)
				widgets.Label(c, second, 13, widgets.Body)
			})
		}
	}
	if d.MaskTarget == (core.MaskTarget{}) {
		widgets.Quick(c, "trash", "清空脱敏记录", d.clearMasks).Disabled(d.Saving || d.Masks.Busy)
	}
}

func (d *Inspector) clearMasks() {
	sheet := core.Confirmation("清空脱敏记录", "清空本机所有日期的脱敏记录、留存的请求文本和检查计数，包括筛选范围外的记录。此操作无法撤销。", "清空", func() error {
		err := maskrec.Clear()
		if err != nil && d.Win != nil {
			// Some days may already have been removed.
			d.Win.Update(func() {
				if d.Ctx.Err() == nil {
					d.changeMaskPage(nil, false)
				}
			})
		}
		return err
	})
	sheet.Success = func(string) {
		d.maskMenu, d.maskFilter, d.maskBefore = core.Collection{}, maskrec.Filter{}, nil
		core.DiscardData(&d.Masks)
		d.Tell("已清空脱敏记录")
	}
	d.Host.PromptSheet(sheet)
}

func (d *Inspector) changeMaskPage(before []int64, typing bool) {
	d.maskBefore = before
	d.maskMenu = core.Collection{Search: d.maskMenu.Search}
	d.loadMasks(true, typing)
}

func (d *Inspector) MaskShortcuts(c *ui.Context) {
	if d.MaskTarget != (core.MaskTarget{}) {
		if c.Shortcut(0, ui.KeyEscape) {
			d.Host.Back(false)
		}
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyF) {
		d.maskMenu.FocusSearch = true
	}
	if c.Shortcut(0, ui.KeyEscape) && d.maskMenu.Search != "" {
		d.maskMenu.Search = ""
		d.changeMaskPage(nil, false)
	}
}

func (d *Inspector) MaskPage(c *ui.Context, v *MaskView) {
	if d.MaskTarget != (core.MaskTarget{}) {
		widgets.Row(c, 46).Gap(8).Children(func() {
			widgets.IconButton(c, "prev", "全部记录", false, func() {
				d.maskMenu, d.maskFilter, d.maskBefore = core.Collection{}, maskrec.Filter{}, nil
				d.Host.Visit("02-Requests", "脱敏记录")
			})
			if d.MaskTarget.Route != 0 {
				widgets.Label(c, "请求路由 #"+RouteKey(d.MaskTarget.Route), 13, widgets.Body)
			} else {
				widgets.Label(c, "来自脱敏提醒", 13, widgets.Body)
			}
		})
		widgets.Rule(c)
		if len(v.Items) == 0 {
			widgets.Empty(c, "这条脱敏记录已不可用")
			return
		}
		id := v.Items[0].ID
		widgets.ScrollPage(c, "mask-"+id, func() { d.maskDetail(c, v.Records[id]) })
		return
	}
	s := v.Summary
	reset := func() { d.changeMaskPage(nil, false) }
	onlyBlocked := i18n.T("只看拦截")
	checkWidth, _ := c.MeasureText(0, ui.Span{Text: onlyBlocked, Font: c.Theme().Font, Size: 14})
	room := d.ContentWidth - checkWidth - 58
	if len(d.maskBefore) > 0 || v.more {
		room -= 78
	}
	widgets.Row(c, 46).Gap(7).Children(func() {
		for _, f := range []struct {
			title   string
			short   string
			field   *string
			choices []maskrec.Count
		}{
			{"全部类型", "类型", &d.maskFilter.Kind, s.Kinds}, {"全部 Agent", "Agent", &d.maskFilter.Agent, s.Agents}, {"全部供应商", "供应商", &d.maskFilter.Provider, s.Providers},
		} {
			options := []widgets.NamedValue{{Value: "", Name: f.title}}
			for _, k := range f.choices {
				if k.Name == "" {
					continue
				}
				name := k.Name
				if f.field == &d.maskFilter.Kind {
					name = widgets.MaskKindName(k.Name)
				}
				options = append(options, widgets.NamedValue{Value: k.Name, Name: name})
			}
			name := widgets.NameOf(options, *f.field)
			if *f.field == "" {
				w, _ := c.MeasureText(0, ui.Span{Text: i18n.T(f.title), Font: c.Theme().Font, Size: 13})
				if w+44 > room/3 {
					name = f.short
				}
			}
			widgets.Flex(widgets.PickValue(c, f.title, "switch", name, *f.field, options, func(value string) { *f.field = value; reset() }))
		}
		ui.Checkbox(c.Key("只看拦截"), &d.maskFilter.Blocked, onlyBlocked).OnChange(reset)
		n := len(d.maskBefore)
		if n == 0 && !v.more {
			return
		}
		widgets.Quick(c, "prev", "上一页", func() {
			d.changeMaskPage(d.maskBefore[:n-1], false)
		}).Disabled(n == 0 || d.Masks.Busy)
		widgets.Quick(c, "next", "下一页", func() {
			d.changeMaskPage(append(d.maskBefore, v.last), false)
		}).Disabled(!v.more || d.Masks.Busy)
	})
	widgets.Rule(c)
	d.SplitPaged(c, &d.maskMenu, "脱敏记录", "模型、类型或占位符", v.Items, func() {
		d.changeMaskPage(nil, true)
	}, func(id string) {
		if id == "" {
			msg := "当前没有匹配的脱敏记录"
			if d.Masks.Busy {
				msg = "正在查找脱敏记录…"
			}
			widgets.Empty(c, msg)
			return
		}
		widgets.ScrollPage(c, "mask-"+id, func() { d.maskDetail(c, v.Records[id]) })
	})
}

func (d *Inspector) maskDetail(c *ui.Context, r maskrec.Record) {
	status := maskNote(r)
	if r.N > 0 && !r.Blocked {
		status = "已处理"
	}
	widgets.TitleRow(c, widgets.Fallback(r.Model, r.What), r.Time.In(widgets.DisplayZone()).Format(time.DateTime), func() { widgets.Label(c, status, 14, widgets.Ink).FontWeight(600) })
	widgets.Rule(c)
	widgets.KeyValue(c, "Agent / 供应商", widgets.Display(r.Agent)+"   /   "+widgets.Display(r.Provider))
	widgets.KeyValue(c, "替换 / 耗时", i18n.F("%d 处   /   %.2f ms", r.N, float64(r.Took)/1000))
	canRead := !r.Blocked && d.Running != nil
	if r.Route != 0 || canRead {
		widgets.Row(c, 48).Gap(8).Children(func() {
			if r.Route != 0 {
				widgets.Button(c, "关联请求", false, func() { d.Host.Requests(stats.Query{Period: usage.All, Route: r.Route}) })
				widgets.Button(c, "请求路由", false, func() { d.OpenRoute(stats.Request{Route: r.Route, At: r.Time}) })
			}
			if canRead {
				widgets.Button(c, "查看发送内容", false, func() { d.sentText(r.Key) })
			}
		})
	}
	widgets.SectionLabel(c, "处理明细")
	for _, m := range r.Values {
		tag := maskActions[m.Action]
		widgets.Row(c, 57).Gap(10).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				name := widgets.MaskKindName(m.Kind) + "    /    " + widgets.Fallback(maskFinder[m.By], widgets.Display(m.By))
				widgets.Tip(c, widgets.Label(c, name, 14, widgets.Ink), m.Kind+"  "+m.By)
				if m.Placeholder != "" {
					widgets.Tip(c, widgets.Label(c, m.Placeholder, 13, widgets.Body).Font(widgets.Tokens.Font.Mo), m.Placeholder)
				}
			})
			if back := r.Back[m.Placeholder]; back > 0 {
				widgets.Label(c, fmt.Sprintf("还原 %d 处", back), 13, widgets.Body)
			}
			widgets.Label(c, fmt.Sprintf("%s  × %d", widgets.Fallback(tag, m.Action), m.N), 14, widgets.Ink)
		})
		widgets.Rule(c)
	}
}

func (d *Inspector) sentText(key int64) {
	d.Host.Prepare("脱敏后发送的内容", func(ctx context.Context) (*core.Sheet, error) {
		if gateway.HidesRequestText() {
			return nil, fmt.Errorf("已关闭请求正文查看权限")
		}
		value, ok := maskrec.SentOf(key)
		if !ok {
			return nil, fmt.Errorf("当前网关内存中没有留存这条正文")
		}
		return &core.Sheet{Title: "脱敏后发送的内容", Body: func(c *ui.Context) { widgets.Paragraph(c, value) }}, ctx.Err()
	})
}
