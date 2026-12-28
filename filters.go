package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

const customPeriod = "自定义日期"

var requestMeasures = []namedValue{
	{"", "全部请求"}, {"cache-read", "读取缓存"}, {"cache-write", "写入缓存"},
	{"cache-miss", "未命中缓存"}, {"cache-unknown", "未提供缓存读数"},
	{"reasoning", "含推理 Token"}, {"timed", "有首字耗时"}, {"unpriced", "未计价"},
}

type filterForm struct {
	Period   string
	window   string
	from, to time.Time
	timed    bool
	extra    stats.Query
	issue    string
}

func (d *desktop) searchRequests(term string) {
	if d.requestJump {
		q := d.query
		q.Search = term
		d.keepManualFilters(q)
	}
	d.query.Search = term
	d.query.Offset = 0
	d.selected, d.selectedOnRead = 0, 0
	d.requestList.ScrollTo(0, ui.Start)
	if d.win == nil {
		return
	}
	if d.cancelRead != nil {
		d.cancelRead()
	}
	if d.searchTimer != nil {
		d.searchTimer.Stop()
	}
	q := d.query
	d.searchTimer = time.AfterFunc(160*time.Millisecond, func() {
		if d.ctx.Err() == nil {
			d.win.Update(func() {
				if d.query == q {
					d.read()
				}
			})
		}
	})
}

func purposeLabel(id string) string {
	if label, ok := purposeNames[id]; ok {
		return label
	}
	return strings.TrimPrefix(id, "kind:")
}

var purposeNames = map[string]string{
	"unmarked": "未标注", "kind:provider_test": "供应商测试", "kind:api_detect": "接口探测", "kind:model_list": "拉取模型",
	"kind:web_search": "联网搜索", "kind:mcp": "MCP 工具", "kind:compact": "上下文压缩", "kind:guardian": "审批检查",
	"kind:review": "审查", "kind:routing": "路由判断", "kind:vision": "图片描述", "kind:thread_title": "会话标题",
	"kind:thread_summary": "会话摘要", "kind:collab_spawn": "子 Agent", "kind:memory_consolidation": "记忆整理",
	"kind:web_fetch": "读取网页", "kind:group_review": "路由组审查",
}

func filterDescription(q stats.Query) string {
	var parts []string
	if q.Rank.By != "" {
		parts = append(parts, rankDescription(q.Rank))
	}
	if q.Since != 0 && q.Before != 0 {
		zone := usage.Zone("")
		start := time.Unix(0, q.Since).In(zone)
		end := time.Unix(0, q.Before).In(zone)
		if start.Hour() == 0 && start.Minute() == 0 && end.Hour() == 0 && end.Minute() == 0 {
			parts = append(parts, start.Format("2006/01/02")+" – "+end.AddDate(0, 0, -1).Format("2006/01/02"))
		} else {
			parts = append(parts, start.Format("01/02 15:04")+" – "+end.Format("01/02 15:04"))
		}
	} else if q.Since != 0 {
		parts = append(parts, time.Unix(0, q.Since).In(usage.Zone("")).Format("2006/01/02 15:04 起"))
	} else if q.Before != 0 {
		parts = append(parts, time.Unix(0, q.Before).In(usage.Zone("")).Format("2006/01/02 15:04 前"))
	}
	if q.Session != "" {
		parts = append(parts, "指定会话")
	}
	if q.Account != "" {
		parts = append(parts, "指定订阅账号")
	}
	if q.Answer != "" {
		parts = append(parts, "实际模型 "+q.Answer)
	}
	if q.Caller == usage.NoCallerKey {
		parts = append(parts, "无网关密钥")
	} else if q.Caller != "" {
		parts = append(parts, "指定网关密钥")
	}
	if q.UpstreamKey != "" {
		parts = append(parts, "指定上游密钥")
	}
	if q.Masked {
		parts = append(parts, "含脱敏耗时")
	}
	if q.Measure != "" {
		parts = append(parts, nameOf(requestMeasures, q.Measure))
	}
	switch q.Computer {
	case usage.ThisComputer:
		parts = append(parts, "本机")
	case usage.OtherComputers:
		parts = append(parts, "其他设备")
	}
	if q.Route != 0 {
		parts = append(parts, fmt.Sprintf("路由 #%d", q.Route))
	}
	for _, v := range []string{q.Model, q.Provider, q.Agent, purposeLabel(q.Purpose)} {
		if v != "" {
			parts = append(parts, strings.ReplaceAll(v, usage.PickSep, "、"))
		}
	}
	if q.Source != "" {
		parts = append(parts, sourceName(q.Source))
	}
	for _, v := range outcomes {
		if q.Outcome != "" && q.Outcome == v.id {
			parts = append(parts, v.name)
		}
	}
	return strings.Join(parts, "  /  ")
}

func (d *desktop) openFilters() {
	if d.page == nil {
		return
	}
	d.showFilters = true
	d.filters = rangeForm(d.query, time.Now().In(usage.Zone("")))
	d.readKeyChoices(true)
}

// Drilling into a chart narrows an existing range. Both editors must
// open on the selected bucket, including windows spanning midnight.
func rangeForm(q stats.Query, now time.Time) filterForm {
	f := filterForm{Period: periodName(q.Period), extra: q, from: now.AddDate(0, 0, -6), to: now}
	switch {
	case q.Since != 0 || q.Before != 0:
		if q.Since != 0 {
			f.from = time.Unix(0, q.Since).In(now.Location())
		}
		if q.Before != 0 {
			f.to = time.Unix(0, q.Before).In(now.Location())
			if q.Since == 0 {
				f.from = f.to.AddDate(0, 0, -7)
			}
		}
		if q.Since == 0 || q.Before == 0 {
			f.window = filterDescription(stats.Query{Since: q.Since, Before: q.Before})
			f.Period = f.window
		}
	case q.Period.IsRange():
		f.from = q.Period.Since(now)
		f.to = q.Period.Until(now)
	default:
		return f
	}
	if f.window == "" {
		f.Period = customPeriod
	}
	f.timed = f.from.Hour()+f.from.Minute()+f.from.Second()+f.from.Nanosecond()+f.to.Hour()+f.to.Minute()+f.to.Second()+f.to.Nanosecond() != 0
	if !f.timed {
		f.to = f.to.AddDate(0, 0, -1)
	}
	return f
}

func (d *desktop) readKeyChoices(force bool) {
	loadData(d, &d.keyChoices, force, func(ctx context.Context) (*[]namedValue, error) {
		keys, err := access.List()
		if err != nil {
			return nil, err
		}
		values := []namedValue{{"", "所有网关密钥"}, {usage.NoCallerKey, "无网关密钥"}}
		for _, k := range keys {
			values = append(values, namedValue{stats.SessionID("caller", k.ID), k.Name + "   " + k.Masked})
		}
		return &values, ctx.Err()
	})
}

func (f *filterForm) dates(c *ui.Context) {
	row(c, 68).Gap(12).Children(func() {
		for _, v := range []struct {
			name string
			t    *time.Time
		}{{"开始", &f.from}, {"结束", &f.to}} {
			label(c, v.name, 14, body)
			flex(ui.DateInput(c.Key(v.name), v.t).Label(v.name)).Height(42)
		}
	})
	checked(c, "指定时分（截止时间不含当前分钟）", &f.timed)
	if f.timed {
		row(c, 60).Gap(18).Children(func() {
			flex(ui.TimeInput(c.Key("起点"), &f.from).Label("开始时间")).Height(42)
			flex(ui.TimeInput(c.Key("终点"), &f.to).Label("结束时间")).Height(42)
		})
	}
}

func (d *desktop) extraFilters(c *ui.Context, f *filterForm, p *stats.Page) {
	q := &f.extra
	choices := []namedValue{{"", "全部用途"}}
	for _, v := range p.Purposes {
		choices = append(choices, namedValue{v, purposeLabel(v)})
	}
	namedChoice(c, "用途", &q.Purpose, choices)
	namedChoice(c, "用量指标", &q.Measure, requestMeasures)
	namedChoice(c, "设备", &q.Computer, []namedValue{{"", "所有设备"}, {usage.ThisComputer, "本机"}, {usage.OtherComputers, "其他设备"}})
	if keys := d.keyChoices.data; keys != nil {
		namedChoice(c, "网关密钥", &q.Caller, *keys)
	} else if d.keyChoices.issue != "" {
		paragraph(c, d.keyChoices.issue)
	}
	checked(c, "只看记录了脱敏耗时的请求", &q.Masked)
	if len(p.Accounts) > 0 {
		accounts := []namedValue{{"", "所有订阅账号"}}
		for _, g := range p.Accounts {
			accounts = append(accounts, namedValue{g.ID, d.groupName("订阅账号", g)})
		}
		if q.Account != "" && nameOf(accounts, q.Account) == q.Account {
			accounts = append(accounts, namedValue{q.Account, opaqueName(q.Account)})
		}
		namedChoice(c, "订阅账号", &q.Account, accounts)
	} else if q.Account != "" {
		linkRow(c, "指定订阅账号", "移除此限制", func() { q.Account = "" })
	}
	if q.Session != "" {
		linkRow(c, "指定会话", "移除此限制", func() { q.Session = "" })
	}
	if q.UpstreamKey != "" {
		linkRow(c, "指定上游密钥", "移除此限制", func() { q.UpstreamKey = "" })
	}
	if q.Route != 0 {
		linkRow(c, fmt.Sprintf("路由 #%d", q.Route), "移除此限制", func() { q.Route = 0 })
	}
}

func (d *desktop) applyFilters() {
	f := &d.filters
	q := f.extra
	q.Offset, q.Since, q.Before = 0, 0, 0
	if f.window != "" && f.Period == f.window {
		q.Since, q.Before = f.extra.Since, f.extra.Before
	}
	for period, name := range periods {
		if name == f.Period {
			q.Period = period
		}
	}
	if f.Period == customPeriod {
		if f.extra.Since != 0 && f.extra.Before != 0 {
			original := rangeForm(f.extra, time.Now().In(f.from.Location()))
			if f.timed == original.timed && f.from.Equal(original.from) && f.to.Equal(original.to) {
				q.Since, q.Before = f.extra.Since, f.extra.Before
				d.filterRequests(q)
				return
			}
		}
		start, end := f.from.Truncate(time.Minute), f.to.Truncate(time.Minute)
		if !f.timed {
			start = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, start.Location())
			end = time.Date(end.Year(), end.Month(), end.Day()+1, 0, 0, 0, 0, end.Location())
		}
		if !end.After(start) || start.Year() < 1678 || end.Year() > 2261 {
			f.issue = "请选择有效的起止日期，截止时间需晚于开始时间。"
			return
		}
		if q.Period.IsRange() {
			layout := time.DateOnly
			if f.timed {
				layout = "2006-01-02T15:04"
			}
			period, ok := usage.RangeOf(f.from.Format(layout), f.to.Format(layout))
			if !ok {
				f.issue = "请检查日期与截止时间"
				return
			}
			q.Period = period
		} else {
			q.Since, q.Before, q.Period = start.UnixNano(), end.UnixNano(), usage.All
		}
	}
	d.filterRequests(q)
}

func (d *desktop) exportRequests() {
	if d.index == nil || d.exporting {
		return
	}
	q, idx := d.query, d.index
	d.exporting = true
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: d.win, Title: "导出筛选范围内的全部请求", DefaultPath: "Relayouter-" + time.Now().Format("20060102-1504") + ".csv", Filters: []mygo.FileFilter{{Name: "CSV 文件", Extensions: []string{"csv"}}}})
		count := 0
		if path != "" && err == nil {
			count, err = idx.SaveCSV(d.ctx, q, path)
		}
		if d.ctx.Err() != nil {
			return
		}
		d.win.Update(func() {
			d.exporting = false
			if err != nil {
				d.tell(errorText(err))
			} else if path != "" {
				d.tell("已导出 " + number(count) + " 条请求至 " + filepath.Base(path))
			}
		})
	}()
}

func (d *desktop) inspectTiming(r stats.Request) {
	d.promptSheet(&sheet{title: "请求诊断", body: func(c *ui.Context) {
		keyValue(c, "时间", r.At.Format("2006-01-02 15:04:05.000"))
		keyValue(c, "状态", r.Status)
		for _, v := range [][2]string{{"错误类型", r.Reason}, {"请求模型", r.Requested}, {"路由模型", r.Model}, {"上游模型名", r.Wire}, {"应答模型", r.Served}, {"推理强度", r.Effort}, {"上游服务", r.Target}, {"协议路径", r.Endpoint}} {
			if v[1] != "" {
				keyValue(c, v[0], v[1])
			}
		}
		if r.Swapped {
			paragraph(c, "供应商返回的模型与请求模型不同。")
		}
		if r.Attempt > 0 {
			keyValue(c, "重试次数", number(r.Attempt-1))
		}
		sectionLabel(c, "分段耗时")
		for _, v := range []struct {
			name string
			ms   int64
		}{{"总耗时", r.Duration}, {"首个 Token", r.TTFT}, {"首段正文", r.FirstText}, {"网关处理", r.Own}, {"其中脱敏", r.Masking}, {"排队", r.Queued}, {"重试与等待", r.Retried}} {
			if v.ms > 0 {
				keyValue(c, v.name, number(int(v.ms))+" ms")
			}
		}
		if r.Route != 0 {
			linkRow(c, "同一路由的请求", fmt.Sprintf("#%d", r.Route), func() {
				d.dialog = nil
				d.requests(stats.Query{Period: usage.All, Route: r.Route})
			})
		}
		if r.Caller != "" {
			linkRow(c, "同一网关密钥", "查看请求", func() {
				d.dialog = nil
				d.requests(stats.Query{Period: usage.All, Caller: r.Caller})
			})
		}
		if r.UpstreamKey != "" {
			linkRow(c, "同一上游密钥", "查看请求", func() {
				d.dialog = nil
				d.requests(stats.Query{Period: usage.All, Provider: r.Provider, UpstreamKey: r.UpstreamKey})
			})
		}
	}})
}
