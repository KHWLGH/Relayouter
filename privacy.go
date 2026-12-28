package main

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/maskrec"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type privacyLog struct {
	masks      dataset[maskView]
	maskMenu   collection
	maskBefore []int64
	maskFilter maskrec.Filter
}

type maskView struct {
	items   []item
	records map[string]maskrec.Record
	summary maskrec.Summary
	more    bool
	last    int64
}

func (d *desktop) loadMasks(force bool) {
	filter := d.maskFilter
	var before int64
	if n := len(d.maskBefore); n > 0 {
		before = d.maskBefore[n-1]
	}
	loadData(d, &d.masks, force, func(ctx context.Context) (*maskView, error) {
		records, more := maskrec.List(before, 50, filter)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		v := &maskView{summary: maskrec.Sum(7), records: map[string]maskrec.Record{}, more: more}
		for _, r := range records {
			id := strconv.FormatInt(r.Key, 10)
			note := fmt.Sprintf("替换 %d 处", r.N)
			if r.Blocked {
				note = "已拦截"
			}
			v.items = append(v.items, item{id, fallback(r.Model, fallback(r.Agent, r.What)), r.Time.Local().Format("01/02 15:04") + "   /   " + note})
			// Text is obtained separately, after checking the current policy.
			r.Snips = nil
			r.Sent = ""
			v.records[id] = r
			v.last = r.Key
		}
		return v, ctx.Err()
	})
}

func (d *desktop) openMask(route int64) {
	d.prepare("脱敏记录", func(ctx context.Context) (*sheet, error) {
		r, ok := maskrec.OfRoute(route)
		if !ok {
			return nil, fmt.Errorf("此请求的脱敏记录已不可用")
		}
		return &sheet{title: "脱敏记录", body: func(c *ui.Context) { d.maskDetail(c, r, false) }}, ctx.Err()
	})
}

func (d *desktop) maskPage(c *ui.Context, v *maskView) {
	s := v.summary
	row(c, 49).Gap(16).Children(func() {
		label(c, "近 7 天", 14, body)
		for _, m := range []struct {
			title string
			n     int
		}{{"请求", s.Requests}, {"已替换", s.N}, {"已拦截", s.Blocked}, {"仅提醒", s.Warned}} {
			label(c, m.title+"  "+number(m.n), 14, ink).FontWeight(600)
		}
	})
	reset := func() { d.maskBefore = nil; d.maskMenu = collection{}; d.loadMasks(true) }
	row(c, 46).Gap(8).Children(func() {
		for _, f := range []struct {
			title   string
			field   *string
			choices []maskrec.Count
		}{
			{"全部类型", &d.maskFilter.Kind, s.Kinds}, {"全部 Agent", &d.maskFilter.Agent, s.Agents}, {"全部供应商", &d.maskFilter.Provider, s.Providers},
		} {
			options := []namedValue{{"", f.title}}
			for _, k := range f.choices {
				if k.Name != "" {
					options = append(options, namedValue{k.Name, k.Name})
				}
			}
			flex(selectValue(c, f.title, *f.field, options, func(value string) { *f.field = value; reset() }))
		}
		ui.Checkbox(c.Key("只看拦截"), &d.maskFilter.Blocked, "只看拦截").OnChange(reset)
		n := len(d.maskBefore)
		button(c, "上一页", false, func() { d.maskBefore = d.maskBefore[:n-1]; d.maskMenu = collection{}; d.loadMasks(true) }).Disabled(n == 0 || d.masks.busy)
		button(c, "下一页", false, func() { d.maskBefore = append(d.maskBefore, v.last); d.maskMenu = collection{}; d.loadMasks(true) }).Disabled(!v.more || d.masks.busy)
	})
	rule(c)
	if len(v.items) == 0 {
		empty(c, "当前没有匹配的脱敏记录")
		return
	}
	d.split(c, &d.maskMenu, "脱敏记录", v.items, nil, func(id string) {
		scrollPage(c, "mask-"+id, func() { d.maskDetail(c, v.records[id], true) })
	})
}

func (d *desktop) maskDetail(c *ui.Context, r maskrec.Record, links bool) {
	status := "已处理"
	if r.Blocked {
		status = "已拦截"
	}
	titleRow(c, fallback(r.Model, r.What), r.Time.Local().Format(time.DateTime), func() { label(c, status, 14, ink).FontWeight(600) })
	rule(c)
	keyValue(c, "Agent / 供应商", display(r.Agent)+"   /   "+display(r.Provider))
	keyValue(c, "替换 / 耗时", fmt.Sprintf("%d 处   /   %.2f ms", r.N, float64(r.Took)/1000))
	if links && r.Route != 0 {
		row(c, 48).Gap(8).Children(func() {
			button(c, "关联请求", false, func() { d.requests(stats.Query{Period: usage.All, Route: r.Route}) })
			button(c, "请求路由", false, func() { d.openRoute(stats.Request{Route: r.Route, At: r.Time}) })
			if !r.Blocked && d.running != nil {
				button(c, "查看发送内容", false, func() { d.sentText(r.Key) })
			}
		})
	}
	sectionLabel(c, "处理明细")
	for _, m := range r.Values {
		tag := map[string]string{"": "替换", "warn": "仅提醒", "block": "拦截", "unread": "图片未识别"}[m.Action]
		row(c, 57).Gap(10).Children(func() {
			flex(ui.Column(c)).Gap(3).Children(func() {
				label(c, m.Kind+"    /    "+display(m.By), 14, ink)
				if m.Placeholder != "" {
					label(c, m.Placeholder, 13, body).Font(tokens.Font.Mo).Tooltip(m.Placeholder)
				}
			})
			if back := r.Back[m.Placeholder]; back > 0 {
				label(c, fmt.Sprintf("还原 %d 处", back), 13, body)
			}
			label(c, fmt.Sprintf("%s  × %d", fallback(tag, m.Action), m.N), 14, ink)
		})
		rule(c)
	}
}

func (d *desktop) sentText(key int64) {
	d.prepare("脱敏后发送的内容", func(ctx context.Context) (*sheet, error) {
		if gateway.HidesRequestText() {
			return nil, fmt.Errorf("已关闭请求正文查看权限")
		}
		value, ok := maskrec.SentOf(key)
		if !ok {
			return nil, fmt.Errorf("当前网关内存中没有留存这条正文")
		}
		return &sheet{title: "脱敏后发送的内容", body: func(c *ui.Context) { paragraph(c, value) }}, ctx.Err()
	})
}
