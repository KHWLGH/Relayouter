package ledger

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

const CustomPeriod = "自定义日期"

var requestMeasures = []widgets.NamedValue{
	{Value: "", Name: "全部请求"}, {Value: "cache-read", Name: "读取缓存"}, {Value: "cache-write", Name: "写入缓存"},
	{Value: "cache-miss", Name: "未命中缓存"}, {Value: "cache-unknown", Name: "未提供缓存读数"},
	{Value: "reasoning", Name: "含推理 Token"}, {Value: "timed", Name: "有首字耗时"}, {Value: "unpriced", Name: "未计价"},
}

type filterForm struct {
	Period   string
	window   string
	From, To time.Time
	Timed    bool
	Extra    stats.Query
	minTTFT  string
	maxTPS   string
	issue    string
}

func (d *Explorer) SearchRequests(term string) {
	if d.RequestJump {
		q := d.Query
		q.Search = term
		d.keepManualFilters(q)
	}
	d.RequestPeek = false
	d.Query.Search = term
	d.Query.Offset = 0
	d.Selected, d.SelectedOnRead = 0, 0
	d.RequestList.ScrollTo(0, ui.Start)
	if d.Win == nil {
		return
	}
	if d.CancelRead != nil {
		d.CancelRead()
	}
	if d.SearchTimer != nil {
		d.SearchTimer.Stop()
	}
	if term == "" {
		d.Host.Read()
		return
	}
	q := d.Query
	var timer *time.Timer
	timer = time.AfterFunc(90*time.Millisecond, func() {
		if d.Ctx.Err() == nil {
			d.Win.Update(func() {
				if d.SearchTimer == timer && d.Query == q {
					d.Host.Read()
				}
			})
		}
	})
	d.SearchTimer = timer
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

func FilterDescription(q stats.Query) string {
	var parts []string
	if q.MCPServer != "" {
		parts = append(parts, "服务器 "+mcpServerName(q.MCPServer))
	}
	if q.MCPTool != "" {
		parts = append(parts, "工具 "+mcpToolName(q.MCPTool))
	}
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
	if q.Label != "" {
		parts = append(parts, "标签 "+q.Label)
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
		parts = append(parts, widgets.NameOf(requestMeasures, q.Measure))
	}
	if q.MinTTFT > 0 {
		parts = append(parts, fmt.Sprintf("首字 ≥ %d ms", q.MinTTFT))
	}
	if q.MaxTPS > 0 {
		parts = append(parts, i18n.F("输出 ≤ %g Token/s", q.MaxTPS))
	}
	switch q.Computer {
	case "":
	case usage.ThisComputer:
		parts = append(parts, "本机")
	case usage.OtherComputers:
		parts = append(parts, "其他设备")
	default:
		parts = append(parts, "指定设备")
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

func (d *Explorer) OpenFilters() {
	if d.Page == nil {
		return
	}
	d.ShowFilters = true
	d.Filters = RangeForm(d.Query, time.Now().In(usage.Zone("")))
	d.ReadKeyChoices(true)
	d.LoadRequestChoices(true)
}

// Drilling into a chart narrows an existing range. Both editors must
// open on the selected bucket, including windows spanning midnight.
func RangeForm(q stats.Query, now time.Time) filterForm {
	f := filterForm{Period: widgets.PeriodName(q.Period), Extra: q, From: now.AddDate(0, 0, -6), To: now}
	if q.MinTTFT > 0 {
		f.minTTFT = strconv.FormatInt(q.MinTTFT, 10)
	}
	if q.MaxTPS > 0 {
		f.maxTPS = strconv.FormatFloat(q.MaxTPS, 'f', -1, 64)
	}
	switch {
	case q.Since != 0 || q.Before != 0:
		if q.Since != 0 {
			f.From = time.Unix(0, q.Since).In(now.Location())
		}
		if q.Before != 0 {
			f.To = time.Unix(0, q.Before).In(now.Location())
			if q.Since == 0 {
				f.From = f.To.AddDate(0, 0, -7)
			}
		}
		if q.Since == 0 || q.Before == 0 {
			f.window = FilterDescription(stats.Query{Since: q.Since, Before: q.Before})
			f.Period = f.window
		}
	case q.Period.IsRange():
		f.From = q.Period.Since(now)
		f.To = q.Period.Until(now)
	default:
		return f
	}
	if f.window == "" {
		f.Period = CustomPeriod
	}
	f.Timed = f.From.Hour()+f.From.Minute()+f.From.Second()+f.From.Nanosecond()+f.To.Hour()+f.To.Minute()+f.To.Second()+f.To.Nanosecond() != 0
	if !f.Timed {
		f.To = f.To.AddDate(0, 0, -1)
	}
	return f
}

func (d *Explorer) ReadKeyChoices(force bool) {
	core.LoadData(d.Runtime, &d.KeyChoices, force, func(ctx context.Context) (*[]widgets.NamedValue, error) {
		keys, err := access.List()
		if err != nil {
			return nil, err
		}
		values := []widgets.NamedValue{{Value: "", Name: "所有网关密钥"}, {Value: usage.NoCallerKey, Name: "无网关密钥"}}
		for _, k := range keys {
			values = append(values, widgets.NamedValue{Value: stats.SessionID("caller", k.ID), Name: k.Name + "   " + k.Masked})
		}
		return &values, ctx.Err()
	})
}

func (f *filterForm) Dates(c *ui.Context) {
	widgets.Row(c, 68).Gap(12).Children(func() {
		for _, v := range []struct {
			name string
			t    *time.Time
		}{{"开始", &f.From}, {"结束", &f.To}} {
			widgets.Label(c, v.name, 14, widgets.Body)
			widgets.Flex(ui.DateInput(c.Key(v.name), v.t).Label(i18n.T(v.name))).Height(42)
		}
	})
	widgets.Checked(c, "指定时分（截止时间不含当前分钟）", &f.Timed)
	if f.Timed {
		widgets.Row(c, 60).Gap(18).Children(func() {
			widgets.Flex(ui.TimeInput(c.Key("起点"), &f.From).Label(i18n.T("开始时间"))).Height(42)
			widgets.Flex(ui.TimeInput(c.Key("终点"), &f.To).Label(i18n.T("结束时间"))).Height(42)
		})
	}
}

func (d *Explorer) extraFilters(c *ui.Context, f *filterForm, p *stats.Page) {
	q := &f.Extra
	choices := []widgets.NamedValue{{Value: "", Name: "全部用途"}}
	for _, v := range p.Purposes {
		choices = append(choices, widgets.NamedValue{Value: v, Name: purposeLabel(v)})
	}
	widgets.NamedChoice(c, "用途", &q.Purpose, choices)
	mcp := d.adjustedFilters(*q).PicksMCP()
	if mcp || q.Purpose == "" && q.Source == "" && !q.Through && slices.Contains(p.Purposes, usage.PurposeOf(usage.KindMCP)) {
		d.mcpFilters(c, f)
	}
	widgets.NamedChoice(c, "用量指标", &q.Measure, requestMeasures)
	if !mcp {
		ui.Row(c).FillWidth().Gap(12).Shrink(0).Children(func() {
			widgets.Flex(ui.Column(c)).Children(func() {
				widgets.Input(c, "首字耗时 ≥（ms）", "不限", &f.minTTFT).OnSubmit(d.ApplyFilters)
			})
			widgets.Flex(ui.Column(c)).Children(func() {
				widgets.Input(c, "实测输出速度 ≤（Token/s）", "不限", &f.maxTPS).OnSubmit(d.ApplyFilters)
			})
		})
	}
	d.deviceAndLabelFilters(c, q)
	if keys := d.callerChoices(p.Callers, q.Caller); len(keys) > 0 {
		widgets.NamedChoice(c, "网关密钥", &q.Caller, keys)
	}
	if d.KeyChoices.Issue != "" {
		widgets.Paragraph(c, d.KeyChoices.Issue)
	}
	widgets.Checked(c, "只看记录了脱敏耗时的请求", &q.Masked)
	if len(p.Accounts) > 0 {
		accounts := []widgets.NamedValue{{Value: "", Name: "所有订阅账号"}}
		for _, g := range p.Accounts {
			accounts = append(accounts, widgets.NamedValue{Value: g.ID, Name: d.groupName("订阅账号", g)})
		}
		if q.Account != "" && widgets.NameOf(accounts, q.Account) == q.Account {
			accounts = append(accounts, widgets.NamedValue{Value: q.Account, Name: widgets.OpaqueName(q.Account)})
		}
		widgets.NamedChoice(c, "订阅账号", &q.Account, accounts)
	} else if q.Account != "" {
		widgets.LinkRow(c, "指定订阅账号", "移除此限制", func() { q.Account = "" })
	}
	if q.Session != "" {
		widgets.LinkRow(c, "指定会话", "移除此限制", func() { q.Session = "" })
	}
	if q.UpstreamKey != "" {
		widgets.LinkRow(c, "指定上游密钥", "移除此限制", func() { q.UpstreamKey = "" })
	}
	if q.Route != 0 {
		widgets.LinkRow(c, fmt.Sprintf("路由 #%d", q.Route), "移除此限制", func() { q.Route = 0 })
	}
}

func (d *Explorer) ApplyFilters() {
	if q, ok := d.filterQuery(&d.Filters); ok {
		d.FilterRequests(q)
	}
}

func (d *Explorer) filterQuery(f *filterForm) (stats.Query, bool) {
	f.issue = ""
	q := d.adjustedFilters(f.Extra)
	q.Offset, q.Since, q.Before = 0, 0, 0
	q.MinTTFT, q.MaxTPS = 0, 0
	if value := strings.TrimSpace(f.minTTFT); value != "" && !q.PicksMCP() {
		ms, err := strconv.ParseInt(value, 10, 64)
		if err != nil || ms <= 0 {
			f.issue = "首字耗时请填写正整数，单位为毫秒"
			return stats.Query{}, false
		}
		q.MinTTFT = ms
	}
	if value := strings.TrimSpace(f.maxTPS); value != "" && !q.PicksMCP() {
		speed, err := strconv.ParseFloat(value, 64)
		if err != nil || speed <= 0 || math.IsNaN(speed) || math.IsInf(speed, 0) {
			f.issue = "输出速度请填写大于 0 的数字，单位为 Token/s"
			return stats.Query{}, false
		}
		q.MaxTPS = speed
	}
	if f.window != "" && f.Period == f.window {
		q.Since, q.Before = f.Extra.Since, f.Extra.Before
	}
	for period, name := range widgets.Periods {
		if name == f.Period {
			q.Period = period
		}
	}
	if f.Period == CustomPeriod {
		if f.Extra.Since != 0 && f.Extra.Before != 0 {
			original := RangeForm(f.Extra, time.Now().In(f.From.Location()))
			if f.Timed == original.Timed && f.From.Equal(original.From) && f.To.Equal(original.To) {
				q.Since, q.Before = f.Extra.Since, f.Extra.Before
				return q, true
			}
		}
		start, end := f.From.Truncate(time.Minute), f.To.Truncate(time.Minute)
		if !f.Timed {
			start = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, start.Location())
			end = time.Date(end.Year(), end.Month(), end.Day()+1, 0, 0, 0, 0, end.Location())
		}
		if !end.After(start) || start.Year() < 1678 || end.Year() > 2261 {
			f.issue = "请选择有效的起止日期，截止时间需晚于开始时间。"
			return stats.Query{}, false
		}
		if q.Period.IsRange() {
			layout := time.DateOnly
			if f.Timed {
				layout = "2006-01-02T15:04"
			}
			period, ok := usage.RangeOf(f.From.Format(layout), f.To.Format(layout))
			if !ok {
				f.issue = "请检查日期与截止时间"
				return stats.Query{}, false
			}
			q.Period = period
		} else {
			q.Since, q.Before, q.Period = start.UnixNano(), end.UnixNano(), usage.All
		}
	}
	return q, true
}

func (d *Explorer) exportRequests() {
	d.exportCSV(d.Query, false)
}

func (d *Explorer) exportCSV(q stats.Query, tools bool) {
	if d.Index == nil || d.Win == nil || d.exporting {
		return
	}
	title, prefix, unit := "导出筛选范围内的全部请求", "Relayouter-", " 条请求"
	save := d.Index.SaveCSV
	if tools {
		title, prefix, unit = "导出 MCP 工具统计", "Relayouter-MCP-", " 条工具统计"
		save = d.Index.SaveMCPCSV
	}
	d.exporting = true
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: d.Win, Title: title, DefaultPath: prefix + time.Now().Format("20060102-1504") + ".csv", Filters: []mygo.FileFilter{{Name: "CSV 文件", Extensions: []string{"csv"}}}})
		count := 0
		if path != "" && err == nil {
			count, err = save(d.Ctx, q, path)
		}
		if d.Ctx.Err() != nil {
			return
		}
		d.Win.Update(func() {
			d.exporting = false
			if err != nil {
				d.ReportError(err)
			} else if path != "" {
				d.Tell("已导出 " + widgets.Number(count) + unit + "至 " + filepath.Base(path))
			}
		})
	}()
}

func (d *Explorer) inspectTiming(r stats.Request) {
	scope := d.Query.TimeRange()
	d.Host.PromptSheet(&core.Sheet{Title: "请求诊断", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "时间", r.At.In(widgets.DisplayZone()).Format("2006-01-02 15:04:05.000"))
		widgets.KeyValue(c, "状态", r.Status)
		if r.Source == usage.SourceMCP {
			widgets.KeyValue(c, "MCP 服务器", mcpServerName(r.MCPServer))
			widgets.KeyValue(c, "MCP 工具", mcpToolName(r.Requested))
		} else if r.Requested != "" {
			widgets.KeyValue(c, "请求模型", r.Requested)
		}
		for _, v := range [][2]string{{"错误类型", r.Reason}, {"路由模型", r.Model}, {"上游模型名", r.Wire}, {"应答模型", r.Served}, {"推理强度", r.Effort}, {"上游服务", r.Target}, {"协议路径", r.Endpoint}} {
			if v[1] != "" {
				widgets.KeyValue(c, v[0], v[1])
			}
		}
		if r.Swapped {
			widgets.Paragraph(c, "供应商返回的模型与请求模型不同。")
		}
		if r.Attempt > 0 {
			widgets.KeyValue(c, "重试次数", widgets.Number(r.Attempt-1))
		}
		widgets.SectionLabel(c, "分段耗时")
		for _, v := range []struct {
			name string
			ms   int64
		}{{"总耗时", r.Duration}, {"首个 Token", r.TTFT}, {"首段正文", r.FirstText}, {"网关处理", r.Own}, {"其中脱敏", r.Masking}, {"排队", r.Queued}, {"重试与等待", r.Retried}} {
			if v.ms > 0 {
				widgets.KeyValue(c, v.name, widgets.Number(int(v.ms))+" ms")
			}
		}
		if r.Route != 0 {
			widgets.LinkRow(c, "同一路由的请求", fmt.Sprintf("#%d", r.Route), func() {
				d.Host.PromptSheet(nil)
				q := scope
				q.Route, q.Computer = r.Route, r.Computer
				if !r.Remote {
					q.Computer = usage.ThisComputer
				}
				d.Host.Requests(q)
			})
		}
		if r.Caller != "" {
			widgets.LinkRow(c, "同一网关密钥", "查看请求", func() {
				d.Host.PromptSheet(nil)
				q := scope
				q.Caller = r.Caller
				d.Host.Requests(q)
			})
		}
		if r.UpstreamKey != "" {
			widgets.LinkRow(c, "同一上游密钥", "查看请求", func() {
				d.Host.PromptSheet(nil)
				q := scope
				q.Provider, q.UpstreamKey = r.Provider, r.UpstreamKey
				d.Host.Requests(q)
			})
		}
	}})
}
