package inspector

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/maskrec"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type privacyLog struct {
	Masks      core.Dataset[MaskView]
	maskMenu   core.Collection
	maskBefore []int64
	maskFilter maskrec.Filter
	maskTarget int64
}

type MaskView struct {
	Items   []widgets.Item
	Records map[string]maskrec.Record
	Summary maskrec.Summary
	more    bool
	last    int64
}

func (d *Inspector) OpenMaskedRecord(key int64) {
	d.maskTarget = key
	d.maskFilter = maskrec.Filter{}
	d.maskMenu = core.Collection{Selected: strconv.FormatInt(key, 10)}
	d.maskBefore = nil
	core.DiscardData(&d.Masks)
	d.Host.Visit("02-Requests", "脱敏记录")
}

// A notification can be clicked before a streaming request is on disk,
// or after the matching record has moved off the first page.
func maskRecords(target, before int64, filter maskrec.Filter) ([]maskrec.Record, bool) {
	if target == 0 {
		return maskrec.List(before, 50, filter)
	}
	r, ok := maskrec.Get(target)
	if !ok {
		return nil, false
	}
	return []maskrec.Record{r}, false
}

func (d *Inspector) LoadMasks(force bool) {
	filter, target := d.maskFilter, d.maskTarget
	var before int64
	if n := len(d.maskBefore); n > 0 {
		before = d.maskBefore[n-1]
	}
	core.LoadData(d.Runtime, &d.Masks, force, func(ctx context.Context) (*MaskView, error) {
		records, more := maskRecords(target, before, filter)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		v := &MaskView{Summary: maskrec.Sum(7), Records: map[string]maskrec.Record{}, more: more}
		for _, r := range records {
			id := strconv.FormatInt(r.Key, 10)
			note := fmt.Sprintf("替换 %d 处", r.N)
			if r.Blocked {
				note = "已拦截"
			}
			v.Items = append(v.Items, widgets.Item{ID: id, Name: widgets.Fallback(r.Model, widgets.Fallback(r.Agent, r.What)), Note: r.Time.In(widgets.DisplayZone()).Format("01/02 15:04") + " · " + note})
			// Text is obtained separately, after checking the current policy.
			r.Snips = nil
			r.Sent = ""
			v.Records[id] = r
			v.last = r.Key
		}
		return v, ctx.Err()
	})
}

func (d *Inspector) openMask(route int64) {
	d.Host.Prepare("脱敏记录", func(ctx context.Context) (*core.Sheet, error) {
		r, ok := maskrec.OfRoute(route)
		if !ok {
			return nil, fmt.Errorf("此请求的脱敏记录已不可用")
		}
		return &core.Sheet{Title: "脱敏记录", Body: func(c *ui.Context) { d.maskDetail(c, r, false) }}, ctx.Err()
	})
}

func (d *Inspector) MaskPage(c *ui.Context, v *MaskView) {
	s := v.Summary
	widgets.Row(c, 49).Gap(16).Children(func() {
		widgets.Label(c, "近 7 天", 14, widgets.Body)
		for _, m := range []struct {
			title string
			n     int
		}{{"请求", s.Requests}, {"已替换", s.N}, {"已拦截", s.Blocked}, {"仅提醒", s.Warned}} {
			widgets.Label(c, m.title+"  "+widgets.Number(m.n), 14, widgets.Ink).FontWeight(600)
		}
	})
	reset := func() {
		d.maskTarget = 0
		d.maskBefore = nil
		d.maskMenu = core.Collection{}
		d.LoadMasks(true)
	}
	widgets.Row(c, 46).Gap(8).Children(func() {
		if d.maskTarget != 0 {
			widgets.Button(c, "全部记录", false, reset)
			widgets.Label(c, "来自脱敏提醒", 13, widgets.Body)
			return
		}
		for _, f := range []struct {
			title   string
			field   *string
			choices []maskrec.Count
		}{
			{"全部类型", &d.maskFilter.Kind, s.Kinds}, {"全部 Agent", &d.maskFilter.Agent, s.Agents}, {"全部供应商", &d.maskFilter.Provider, s.Providers},
		} {
			options := []widgets.NamedValue{{Value: "", Name: f.title}}
			for _, k := range f.choices {
				if k.Name != "" {
					options = append(options, widgets.NamedValue{Value: k.Name, Name: k.Name})
				}
			}
			widgets.Flex(widgets.SelectValue(c, f.title, *f.field, options, func(value string) { *f.field = value; reset() }))
		}
		ui.Checkbox(c.Key("只看拦截"), &d.maskFilter.Blocked, "只看拦截").OnChange(reset)
		n := len(d.maskBefore)
		if n == 0 && !v.more {
			return
		}
		widgets.Quick(c, "prev", "上一页", func() {
			d.maskBefore = d.maskBefore[:n-1]
			d.maskMenu = core.Collection{}
			d.LoadMasks(true)
		}).Disabled(n == 0 || d.Masks.Busy)
		widgets.Quick(c, "next", "下一页", func() {
			d.maskBefore = append(d.maskBefore, v.last)
			d.maskMenu = core.Collection{}
			d.LoadMasks(true)
		}).Disabled(!v.more || d.Masks.Busy)
	})
	widgets.Rule(c)
	if len(v.Items) == 0 {
		if d.maskTarget != 0 {
			widgets.Empty(c, "这条脱敏记录已不可用")
			return
		}
		widgets.Empty(c, "当前没有匹配的脱敏记录")
		return
	}
	d.Split(c, &d.maskMenu, "脱敏记录", v.Items, nil, func(id string) {
		widgets.ScrollPage(c, "mask-"+id, func() { d.maskDetail(c, v.Records[id], true) })
	})
}

func (d *Inspector) maskDetail(c *ui.Context, r maskrec.Record, links bool) {
	status := "已处理"
	if r.Blocked {
		status = "已拦截"
	}
	widgets.TitleRow(c, widgets.Fallback(r.Model, r.What), r.Time.In(widgets.DisplayZone()).Format(time.DateTime), func() { widgets.Label(c, status, 14, widgets.Ink).FontWeight(600) })
	widgets.Rule(c)
	widgets.KeyValue(c, "Agent / 供应商", widgets.Display(r.Agent)+"   /   "+widgets.Display(r.Provider))
	widgets.KeyValue(c, "替换 / 耗时", fmt.Sprintf("%d 处   /   %.2f ms", r.N, float64(r.Took)/1000))
	if links && r.Route != 0 {
		widgets.Row(c, 48).Gap(8).Children(func() {
			widgets.Button(c, "关联请求", false, func() { d.Host.Requests(stats.Query{Period: usage.All, Route: r.Route}) })
			widgets.Button(c, "请求路由", false, func() { d.OpenRoute(stats.Request{Route: r.Route, At: r.Time}) })
			if !r.Blocked && d.Running != nil {
				widgets.Button(c, "查看发送内容", false, func() { d.sentText(r.Key) })
			}
		})
	}
	widgets.SectionLabel(c, "处理明细")
	for _, m := range r.Values {
		tag := map[string]string{"": "替换", "warn": "仅提醒", "block": "拦截", "unread": "图片未识别"}[m.Action]
		widgets.Row(c, 57).Gap(10).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				widgets.Label(c, m.Kind+"    /    "+widgets.Display(m.By), 14, widgets.Ink)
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
