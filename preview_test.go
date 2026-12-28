package main

import (
	"context"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	agentpkg "github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/maskrec"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/tune"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func fixture() *desktop {
	now := time.Now().Truncate(time.Minute)
	q := stats.Query{Period: usage.Today}
	m := stats.Metrics{P95: 1430, Errors: 32, Calls: 3218, Tokens: 13752092, Input: 8420826, Output: 1932725, Read: 3234392, Write: 164149, Reasoning: 74421, HasCache: true, HitRate: .274, TTFT: 740, Timed: 1814, Measured: 1388, TPS: 71.3, Cost: 39.24}
	p := &stats.Page{Query: q, Updated: now, Total: 3218, Selection: stats.KeyUse{Calls: m.Calls, Tokens: m.Tokens, Cost: m.Cost}, Compared: 11460000, ComparedIO: 9632010, Sum: m, Active: 18, Bucket: "hour", Hours: map[string][24]int{}}
	d := &desktop{ctx: context.Background(), section: "01-Usage", tab: "概览", query: q, page: p}
	for i, name := range []string{"GPT-5.4", "Claude Sonnet 4.6", "Gemini 3.1 Pro", "DeepSeek V4"} {
		split := [5]int{0, 52, 78, 92, 100}
		part := func(n int) int { return n*split[i+1]/100 - n*split[i]/100 }
		g := stats.Metrics{Input: part(m.Input), Output: part(m.Output), Read: part(m.Read), Write: part(m.Write),
			Calls: part(m.Calls), Errors: part(m.Errors), Reasoning: part(m.Reasoning), HasCache: true, HitRate: m.HitRate,
			Cost: m.Cost * float64(split[i+1]-split[i]) / 100, TTFT: int64(480 + i*157), Timed: part(m.Timed), TPS: 80.5 - float64(i)*8, Measured: part(m.Measured)}
		g.Tokens = g.Input + g.Output + g.Read + g.Write
		p.Models = append(p.Models, stats.Group{ID: name, Metrics: g})
	}
	d.providers.data = &providerCatalog{sources: map[string]providerInfo{}, presets: provider.Presets(), groups: map[string]provider.Group{}}
	d.agents.data = &agentCatalog{agents: map[string]agentInfo{}}
	group := provider.Group{ID: "group-1", Name: "默认路由", Routing: provider.Ordered, Affinity: provider.AffinitySession, Members: []string{"openai/gpt-5.4", "anthropic/claude-sonnet-4.6", "google/gemini-3.1-pro", "deepseek/deepseek-v4"}}
	d.providers.data.groups[group.ID] = group
	d.providers.data.stored = map[string]provider.Group{group.ID: group}
	d.providers.data.groupItems = []item{{group.ID, group.Name, "4 个成员   /   按顺序"}}
	var recent []int
	for i := 0; i < 60; i++ {
		v := 200
		if i == 0 || i == 26 {
			v = 429
		}
		recent = append(recent, v)
	}
	p.Keys = map[string]stats.KeyUse{stats.SessionID("provider", "first"): {Calls: 2310, Tokens: 2418103, Cost: 19.92}}
	for i, name := range []string{"OpenAI", "Anthropic", "Google AI", "DeepSeek"} {
		pid := []string{"openai", "anthropic", "google", "deepseek"}[i]
		p.Providers = append(p.Providers, stats.Group{ID: pid, Metrics: p.Models[i].Metrics, Recent: recent})
		d.providers.data.items = append(d.providers.data.items, item{pid, name, []string{"2 个密钥   /   可用", "1 个密钥   /   可用", "2 个密钥   /   可用", "1 个密钥   /   已停用"}[i]})
		info := providerInfo{id: pid, name: name, host: "api." + pid + ".com", ready: true, keys: []provider.KeyInfo{
			{ID: "first", Masked: "•••• 8F2A", Name: "Primary", Active: true, On: true, Weight: 1},
			{ID: "second", Masked: "•••• 7C73", Name: "Backup", On: true, Weight: 1}}}
		for _, id := range []string{"gpt-5.4", "gpt-5.4-mini", "gpt-5.4-nano", "gpt-5.3-codex", "gpt-5.2", "gpt-5.2-pro"} {
			info.models = append(info.models, item{id, id, "400K 上下文"})
		}
		info.mode = "listed"
		info.allowed = map[string]bool{}
		for _, m := range info.models {
			info.allowed[m.id] = true
		}
		info.allModels = info.models
		d.providers.data.sources[pid] = info
		agent := []string{"Codex", "Claude Code", "Gemini CLI", "OpenCode"}[i]
		a := agentInfo{id: agent, name: agent, choices: map[string][]namedValue{"model": {{p.Models[i].ID, name + "  /  " + p.Models[i].ID}, {"other", "Other model"}}, "effort": {{"高", "高"}, {"低", "低"}}}, connected: true, fields: []item{{"model", "主模型", p.Models[i].ID}, {"effort", "推理强度", "高"}}}
		d.agents.data.items = append(d.agents.data.items, item{agent, agent, "已接入   /   " + p.Models[i].ID})
		d.agents.data.agents[a.id] = a
		var picks []agentpkg.Option
		for _, model := range info.models {
			val := model.id
			if i == 0 && model.id == "gpt-5.4" {
				val = a.fields[0].note
			}
			picks = append(picks, agentpkg.Option{Ref: pid + "/" + model.id, Value: val})
		}
		picks = append(picks, agentpkg.Option{Ref: "group/group-1", Value: "group/group-1"})
		d.agents.data.addTargets(a.id, a.fields[0], picks)
		p.Agents = append(p.Agents, stats.Group{ID: agent, Metrics: p.Models[i].Metrics, Recent: recent})
		p.Hours[agent] = [24]int{0, 0, 0, 0, 0, 0, 0, 3, 6, 12 + i, 3, 19, 10, 6 + i, 2, 7, 9, 2, 0}
	}
	for i := 0; i < p.Active; i++ {
		entry := stats.Session{ID: fmt.Sprintf("%016x", 0xbe237ad849d3e10+i*53671), Agent: p.Agents[i%4].ID, Model: p.Models[i%4].ID, Calls: 94 - i, Tokens: 875234 - i*5712, Cost: 3.42 - .17*float64(i)}
		for j := 0; j < 24; j++ {
			entry.Prompts = append(entry.Prompts, stats.Prompt{At: now.Add(-time.Duration(j) * 3 * time.Minute), Model: entry.Model, Input: 12109 - 41*j, Read: 140021 - 5627*j, Write: 1642 + j})
		}
		p.Sessions = append(p.Sessions, entry)
	}
	for i := 0; i < 24; i++ {
		n := int(1e5 * (2 + math.Sin(float64(i)*.82)) * (1 + float64(i%4)) * 0.867)
		if i > now.Hour() {
			n = 0
		}
		hour := time.Date(now.Year(), now.Month(), now.Day(), i, 0, 0, 0, time.Local)

		point := stats.Point{
			At: hour, Tokens: n, Input: n * 63 / 100, Output: n * 15 / 100,
			Read: n * 20 / 100, Write: n * 2 / 100, Reasoning: n / 132,
			Cost: float64(n) * .000004, Calls: n / 1014,
			TTFT: int64(n / 575), HitRate: float64(n) / 1.6e6,
		}
		if n > 0 && i != 5 && i != 12 {
			point.HasCache = true
			point.Measured, point.Timed = n/3500, n/3000
			point.TPS = 42 + float64(n)/14812
		}
		p.Series = append(p.Series, point)
		p.Previous = append(p.Previous, stats.Point{At: hour.AddDate(0, 0, -1), Tokens: 80000 + (i%5)*102510, Input: 60000 + (i%5)*65010, Output: 10000 + (i%5)*11510})
	}
	for i := 0; i < stats.PageSize; i++ {
		j := []int{0, 1, 0, 2, 1, 3}[i%6]
		status, code := "成功", 200
		if i == 1 {
			status = "限流"
			code = 429
		}
		p.Rows = append(p.Rows, stats.Request{At: now.Add(-time.Duration(i*52) * time.Second), Source: usage.SourceGateway, Status: status, Model: p.Models[j].ID, Provider: p.Providers[j].ID, Agent: p.Agents[j].ID, Code: code, TTFT: 740, Duration: 2450, Input: 12850, Read: 9504, Output: 428, Cost: .0118, Priced: true, Session: "bed88cdb819ca14f", Route: int64(80422 - i)})
	}
	d.gate.data = &gatewayView{url: "http://127.0.0.1:9000", address: "127.0.0.1:9000", served: gateway.Served{Running: true, Version: "v0.1.7906"}, counted: true, callers: map[string]caller{}}
	for i, name := range []string{"CI Runner", "Workbench", "Playground"} {
		id := fmt.Sprint(i)
		k := caller{Key: access.Key{ID: id, Name: name, Masked: "mg-••••-391C", Limit: &access.Limit{Period: "month", Cost: 30}, Models: []string{"GPT-5.4", "Claude Sonnet 4.6"}}, spend: budget.Spending{Month: budget.Spend{Calls: 1235, Cost: 18.30, Tokens: 5812372}, Total: budget.Spend{Calls: 4118, Cost: 61.23, Tokens: 15816743}, Today: budget.Spend{Calls: 324, Cost: 4.68, Tokens: 1873522}}, used: []budget.Status{{Period: "month", Cost: 18.30, CostLimit: 30, Reset: time.Date(2027, 1, 1, 0, 0, 0, 0, time.Local)}}}
		d.gate.data.keys = append(d.gate.data.keys, item{id, name, "本机开发   /   已启用"})
		d.gate.data.callers[id] = k
	}
	lib := &resourceLibrary{categories: map[string][]resource{}, agents: []item{{"Codex", "Codex", ""}, {"Claude Code", "Claude Code", ""}}}
	for i, k := range []string{"技能", "指令集", "MCP 服务", "项目", "子 Agent", "命令", "规则", "Hooks", "环境变量", "插件"} {
		lib.menu = append(lib.menu, item{k, k, fmt.Sprintf("%d 项", []int{4, 2, 3, 1, 2, 0, 0, 0, 0, 0}[i])})
	}
	for i, name := range []string{"代码审查", "工作日志", "文档索引", "测试报告"} {
		lib.categories["技能"] = append(lib.categories["技能"], resource{name, []string{"检查变更并给出审查意见", "整理每日工作进度", "搜索项目技术文档", "生成本机测试报告"}[i], [][]string{{"Codex", "Claude Code"}, {"Claude Code"}, {"Codex"}, nil}[i]})
	}
	d.shelf.data = lib
	d.works.data = &artCollection{items: []item{{"1", "用量趋势对照", "已置顶   /   Codex"}, {"2", "请求时间分布", "Claude Code   /   今天"}}, byID: map[string]*artifact.Artifact{"1": {ID: "1", Title: "用量趋势对照", Pinned: true, Folder: "Relayouter", Updated: now, Versions: []artifact.Version{{N: 1, Label: "第一版", At: now.Add(-9 * time.Hour)}, {N: 2, Label: "加入本周与上周对比", At: now.Add(-time.Hour)}, {N: 3, Label: "补充缓存命中率", At: now}}}}}
	d.books.data = &conversations{items: []item{{"0", "用量页首次打开优化", "Codex   /   17:02"}, {"1", "调整图表刻度", "Claude Code   /   昨天"}}, byID: map[string]sessions.Session{"0": {ID: "0", Agent: "Codex", Title: "用量页首次打开优化", Cwd: "Relayouter", Resume: "codex resume <id>", Cost: 4.34, Tokens: sessions.Tokens{Input: 86201}}}}
	d.reader.data = &transcript{id: "0", Transcript: sessions.Transcript{Parts: []sessions.Part{{Role: "user", Text: "用量页首次打开时，能不能先看到今天的数字，再在后台同步？"}, {Role: "assistant", Text: "可以。先读取已保存的用量概览，再在后台找出新增记录。\n\n这样即使有很长的历史记录，也能先看今日统计。\n\n~~~go\nsummary := cache.Today()\n~~~"}, {Role: "user", Text: "保留近 7 天和全部历史的切换。"}}}}
	d.readingID = "0"
	cfg := &configuration{}
	for _, key := range []string{"theme", "contrast", "colorblind", "lang", "uiFont", "codeFont", "tray", "lightweight", "gpuRendering", "keepAwake", "keepAwakeDisplay", "sessionTerminal"} {
		v := settingLabels[key]
		f := preference{key: key, category: v.category, title: v.title, value: "默认"}
		if key == "theme" || key == "contrast" || key == "lang" || key == "tray" {
			f.inline = ""
		}
		if key == "lightweight" || key == "gpuRendering" || key == "keepAwake" || key == "keepAwakeDisplay" {
			f.inline = key == "gpuRendering"
		}
		cfg.fields = append(cfg.fields, f)
	}
	d.settings.data = cfg
	var state gateway.TraceState
	for i, r := range p.Rows {
		state.Routes = append([]gateway.Route{{ID: r.Route, Model: r.Model, Time: r.At, Status: r.Code, Done: true, Agent: r.Agent, Provider: r.Provider, Millis: r.Duration, TTFT: r.TTFT, Tokens: r.Input + r.Output, Group: &gateway.GroupRef{ID: "group-1", Name: "默认路由"}, Tries: []gateway.Try{{ID: "a", Status: r.Code, Model: r.Model, TTFT: r.TTFT, Done: true, Millis: r.Duration}}}}, state.Routes...)
		state.Totals.Requests = i + 1
	}
	d.live = true
	d.trace.data = mergeTrace(nil, state)
	d.masks.data = &maskView{items: []item{{"1", "Claude Sonnet 4.6", "12/28  17:16   /   替换 2 处"}}, records: map[string]maskrec.Record{"1": {Model: "Claude Sonnet 4.6", Agent: "Claude Code", Provider: "anthropic", Time: now, Route: 801, Took: 2100, N: 2, Values: []maskrec.Value{{Kind: "EMAIL", By: "rule", Placeholder: "{EMAIL_1}", N: 2}}}}, summary: maskrec.Summary{Requests: 326, N: 820, Blocked: 3, Warned: 1}}
	fixtureAnalysis(d, now)
	return d
}

func fixtureAnalysis(d *desktop, now time.Time) {
	when := now.Add(-2 * time.Minute)
	for i, name := range []string{"ChatGPT", "Claude", "GitHub Copilot", "Gemini CLI"} {
		q := provider.SubscriptionQuota{Provider: []string{"openai", "anthropic", "github", "google"}[i], Name: name, User: fmt.Sprintf("user%d@example.com", i), AsOf: &when, Plan: []string{"Plus", "Max 5×", "Pro", "Google AI Pro"}[i]}
		history := provider.QuotaHistory{Provider: q.Provider, User: q.User}
		for j, window := range []string{"5 小时", "每周"} {
			duration := []time.Duration{5 * time.Hour, 168 * time.Hour}[j]
			origin := when.Add(-duration * 3 / 5)
			end := origin.Add(duration)
			value := float64([]int{31, 67, 16, 24}[i] + j*15)
			q.Windows = append(q.Windows, provider.QuotaWindow{Name: window, Used: value, StartsAt: &origin, ResetsAt: &end, Period: int64(duration.Seconds())})
			line := provider.QuotaLine{Name: window}
			for k := 1; k >= 0; k-- {
				start := origin.Add(-time.Duration(k) * duration)
				reset := start.Add(duration)
				for a := 0; a <= 30; a++ {
					point := provider.QuotaPoint{At: start.Add(duration * time.Duration(a) / 50), Start: &start, ResetsAt: &reset, Left: 100 - value*float64((a+2)/3)/10}
					line.Points = append(line.Points, point)
				}
			}
			history.Lines = append(history.Lines, line)
		}
		d.quotas = append(d.quotas, q)
		if d.quotaHistory.data == nil {
			histories := quotaArchive{}
			d.quotaHistory.data = &histories
		}
		d.quotaHistory.data.add(history)
		d.page.Accounts = append(d.page.Accounts, stats.Group{ID: stats.AccountID(q.Provider, q.User), Provider: q.Provider, Metrics: d.page.Models[i].Metrics})
	}
	d.page.Callers = []stats.Group{{ID: stats.SessionID("caller", "0"), Metrics: d.page.Models[0].Metrics}}
	choices := []namedValue{{d.page.Callers[0].ID, "CI Runner"}}
	d.keyChoices.data = &choices
	x := &sessionActivity{filter: activityFilter{days: 30}, list: &activityList{}, span: &activityRange{From: now.AddDate(0, 0, -29).Format(time.DateOnly), To: now.Format(time.DateOnly), Agents: map[string]string{"codex": "Codex", "claude": "Claude Code"}}}
	x.overview = sessions.Overview{
		Count: 82, Median: 35219, P90: 182340, Top: map[string][]sessions.Summary{},
		Shape: map[string]sessions.Shape{
			"messages": {Edges: []int{1, 5, 10, 20, 50, 100, 200}, Counts: []int{1, 4, 9, 24, 17, 12, 4}},
		},
		Tools: sessions.ToolUse{Calls: 326, Sessions: 62,
			Top: []sessions.ToolStat{
				{Name: "shell", Category: "Shell", Calls: 186, Sessions: 54},
				{Name: "read", Category: "Read", Calls: 124, Sessions: 36},
				{Name: "edit", Category: "Edit", Calls: 16, Sessions: 9},
			},
			Categories: []sessions.ToolStat{
				{Name: "Shell", Calls: 186, Sessions: 54},
				{Name: "Read", Calls: 124, Sessions: 36},
				{Name: "Edit", Calls: 16, Sessions: 9},
			},
		},
		Skills: sessions.SkillUse{Calls: 34, Count: 2, Top: []sessions.Skill{
			{Name: "screenshot", Calls: 22, Sessions: 10, Last: now.Format(time.DateOnly), Agents: map[string]int{"codex": 16, "claude": 6}, Projects: []sessions.ToolStat{{Name: "C:/src/Relayouter", Calls: 15}, {Name: "C:/src/MyGo", Calls: 7}}},
			{Name: "imagegen", Calls: 12, Sessions: 8, Last: now.AddDate(0, 0, -3).Format(time.DateOnly), Agents: map[string]int{"codex": 12}, Projects: []sessions.ToolStat{{Name: "C:/src/Native Studio", Calls: 12}}},
		}},
	}
	monday := now.AddDate(0, 0, -(int(now.Weekday())+6)%7)
	for i, counts := range [][3]int{{30, 20, 1}, {33, 15, 6}, {61, 34, 3}, {46, 42, 4}, {16, 13, 2}} {
		x.overview.Tools.Weeks = append(x.overview.Tools.Weeks, sessions.ToolWeek{
			Start: monday.AddDate(0, 0, 7*(i-4)).Format(time.DateOnly),
			Calls: map[string]int{"Shell": counts[0], "Read": counts[1], "Edit": counts[2]},
		})
	}
	for i := 0; i < 30; i++ {
		n := int(9300 * (2 + math.Sin(float64(i)*.87)) * (1 + float64(i%5)))
		day := dailyWork{Date: now.AddDate(0, 0, i-29).Format(time.DateOnly)}
		for j, project := range []string{"Relayouter", "Native Studio", "MyGo", "Magpie"} {
			t := sessions.Tokens{Input: n / (j + 1), Output: n / 6, CacheRead: n * 5}
			day.Usage = append(day.Usage, sessions.Usage{Agent: []string{"codex", "claude"}[j%2], Model: d.page.Models[j].ID, Cwd: "C:/src/" + project, Tokens: t, Cost: float64(n) / 1e5, Priced: true})
		}
		for j, agent := range []string{"codex", "claude"} {
			act := activeTime{Agent: agent, Cwd: []string{"C:/src/Relayouter", "C:/src/Native Studio"}[j]}
			for hour := 7 + j*2; hour < 21+j*2; hour++ {
				act.Hours[hour] = int64(n * ((hour+2*j)%5 + 1) / (430 + 90*j))
				act.Seconds += act.Hours[hour]
			}
			day.Active = append(day.Active, act)
		}
		x.span.Days = append(x.span.Days, day)
		x.overview.Days = append(x.overview.Days, i%5+1)
		x.overview.Messages = append(x.overview.Messages, 25+i*5)
	}
	ctx := &contextReport{Days: 7, Agents: []contextAgent{
		{Agent: "codex", Requests: 1284, Sessions: 36, Calls: 1290, Errors: 6, Median: 38240, P90: 101236, Baseline: 14122, Window: 128000, Cache: .896, Growth: 2460, Compacts: 4, MCP: 3462, Score: 89,
			Scores: []contextScore{{"cache", 39, 40}, {"lean", 18, 25}, {"pace", 17, 20}, {"reliable", 15, 15}},
			Tags:   []contextTag{{"cache-friendly", "good", .896}, {"steady", "good", 0}}, Models: []string{"GPT-5.4", "GPT-5.4 mini"}, Shares: map[string]float64{"system": .08, "tools": .16, "files": .26, "results": .34, "chat": .16}, LatestID: 80422, LatestTime: now},
		{Agent: "claude", Requests: 583, Sessions: 12, Calls: 586, Errors: 3, Median: 58481, P90: 138452, Baseline: 11411, Window: 200000, Cache: .91, Growth: 2483, Score: 93, Models: []string{"Claude Sonnet 4.6"}, LatestID: 80421, LatestTime: now.Add(-2 * time.Minute)},
	}}
	for i, title := range []string{"用量页首次打开优化", "修复窗口缩放与字体渲染", "整理供应商路由规则", "历史会话全文搜索", "对齐额度卡片与周期计算", "本机缓存读取性能测试"} {
		a := ctx.Agents[i%2]
		last := now.Add(-time.Duration(i) * 17 * time.Minute)
		first := last.Add(-time.Hour)
		s := contextSession{Key: fmt.Sprintf("session-%d", i), Title: title, Agent: a.Agent, Model: a.Models[0], First: first, Last: last, Requests: 24, LatestID: 80422 - int64(i), Peak: 94420, Compacts: 1, Window: 128000}
		s.Latest = &gateway.Prompt{Window: s.Window, Tokens: 59520, Counted: true, Turns: 15, Parts: []gateway.PromptPart{
			{Kind: "system", Tokens: 5120, Items: []gateway.PromptItem{{Name: "系统指令", Tokens: 5120}}},
			{Kind: "tools", Tokens: 8000, Items: []gateway.PromptItem{{Name: "workspace", Tag: "mcp", Tokens: 5440, N: 8}, {Name: "shell", Tokens: 2560}}},
			{Kind: "skills", Tokens: 2240, Items: []gateway.PromptItem{{Name: "screenshot", Tag: "skills", Tokens: 2240}}},
			{Kind: "memory", Tokens: 1920, Items: []gateway.PromptItem{{Name: "AGENTS.md", Tag: "project", Tokens: 1920}}},
			{Kind: "files", Tokens: 10240, Items: []gateway.PromptItem{{Name: "overview.go", Tag: "read", Tokens: 6400}, {Name: "report.go", Tag: "read", Tokens: 3840}}},
			{Kind: "results", Tokens: 19840, Items: []gateway.PromptItem{{Name: "go test", Tag: "shell", Tokens: 12220, N: 3}, {Name: "git diff", Tag: "shell", Tokens: 7620}}},
			{Kind: "chat", Tokens: 12160, Items: []gateway.PromptItem{{Name: "14", Tag: "turns", N: 14, Tokens: 9540}, {Name: "15", Tag: "turn", Tokens: 2620}}},
		}}
		for j := 0; j < 24; j++ {
			tokens := int(6200 + float64(j*j)*272)
			if j >= 19 {
				tokens = 15520 + 11000*(j-19)
			}
			s.Points = append(s.Points, contextPoint{ID: s.LatestID - int64(23-j)*10, Time: first.Add(time.Hour * time.Duration(j) / 23), Tokens: tokens, Window: s.Window, Cache: tokens * 82 / 100})
		}
		ctx.Sessions = append(ctx.Sessions, s)
		local := localConversation{Session: sessions.Session{ID: s.Key, Title: s.Title, Agent: s.Agent, Start: first, Last: last, Cwd: "C:/src/Relayouter", Models: []sessions.Model{{Model: s.Model}}, Tokens: sessions.Tokens{Input: 482930 - i*52000, Output: 52401}, Cost: 3.12 - .27*float64(i)}, Name: contextAgentName(a.Agent)}
		if i%2 == 0 {
			local.Labels = []string{"桌面端"}
		}
		local.Models[0].Tokens, local.Models[0].Priced, local.Models[0].Cost = local.Tokens, true, local.Cost
		x.list.Sessions = append(x.list.Sessions, local)
		x.span.Keys = append(x.span.Keys, local.key())
		x.overview.Top["tokens"] = append(x.overview.Top["tokens"], sessions.Summary{ID: s.Key, Title: s.Title, Agent: s.Agent, Cwd: local.Cwd, Tokens: local.Tokens, Cost: local.Cost, Priced: true, Last: last, Models: []string{s.Model}, Active: int64(2600 - 220*i)})
	}
	x.list.Labels = []labels.Count{{Name: "桌面端", N: 3}}
	x.span.Repos = map[string]string{"C:/src/Relayouter": "workspace/Relayouter"}
	x.span.Others = []usage.RepoUse{{Computer: "Studio", Repo: "workspace/Relayouter", Agent: "codex", Model: "gpt-5.4", Tokens: sessions.Tokens{Input: 380923, Output: 82216}, Priced: true, Cost: 4.16}}
	x.summarize()
	d.activity.data = x
	d.activityFilter = x.filter
	d.contextReport.data = ctx
	d.contextPeriod = 7
	d.tuning.data = &tuneState{Days: 7, Agents: []tuneAgent{{Agent: "codex", Calls: 1284, Advice: []tuneAdvice{
		{Knob: "compact", Compact: &tune.Compaction{Current: 128000, Best: 110000, Cost: 1318900, Low: 1120218, Facts: tune.Facts{Calls: 1284, Compacts: 4, Growth: 2460}, Curve: []tune.Point{{Value: 90000, Cost: 1523100, Compacts: 6}, {Value: 100000, Cost: 1352180, Compacts: 5}, {Value: 110000, Cost: 1120218, Compacts: 4}, {Value: 120000, Cost: 1241800, Compacts: 3}, {Value: 128000, Cost: 1318900, Compacts: 2}}}},
	}}}}
}

func previewReader(d *desktop) *promptReader {
	s := &d.contextReport.data.Sessions[0]
	r := &promptReader{point: s.latest().point, part: s.Latest.Parts[6], selected: 14}
	for i := 1; i <= 15; i++ {
		r.items = append(r.items, gateway.PromptEntry{Name: fmt.Sprint(i), Tag: "turn", Tokens: 152 + i*8})
	}
	r.items[14].Tokens = 2620
	r.request.data = &promptBody{from: "archive", blocks: textBlocks([]gateway.PromptPiece{
		{Role: "user", Text: "看一下用量页的查询流程。切到全部历史再返回今天，能直接恢复之前的筛选和滚动位置吗？"},
		{Role: "assistant", Text: "我会检查切换时间范围时保存的查询条件，再验证返回时列表的起始位置。"},
		{Role: "call", Name: "shell", Text: "go test -run TestRequestFilterHistory ./..."},
		{Role: "result", Name: "shell", Text: "PASS\nok   relayouter   0.43s\n" + strings.Repeat("· 已检查会话、模型与日期筛选\n", 18)},
	})}
	r.response.data = &promptBody{from: "archive", blocks: textBlocks([]gateway.PromptPiece{
		{Role: "assistant", Text: "从概览查看某个时段的请求后，按 Esc 可以回到原来的趋势图位置。再打开请求列表时，会恢复你之前选择的模型和日期范围。"},
	})}
	return r
}

func TestPreview(t *testing.T) {
	folder := os.Getenv("RELAYOUTER_PREVIEWS")
	if folder == "" {
		t.SkipNow()
	}
	loadDesign()
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	d := fixture()
	d.options.Lines = true
	render := func(name string, w, h int) {
		t.Log(name)
		img := ui.Render(d.view, w, h, 1)
		file, err := os.Create(filepath.Join(folder, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, img); err != nil {
			t.Fatal(err)
		}
		file.Close()
	}
	for _, item := range []struct{ name, section, sub string }{
		{"usage", "01-Usage", ""}, {"requests", "02-Requests", ""}, {"agents", "Agents", ""}, {"providers", "03-Providers", ""}, {"groups", "03-Providers", "路由组"}, {"gateway", "Gateway", ""}, {"keys", "Gateway", "网关密钥"}, {"library", "Library", ""}, {"sessions", "Sessions", ""}, {"works", "Artifacts", ""}, {"trace", "02-Requests", "请求路由"}, {"masks", "02-Requests", "脱敏记录"}, {"preferences", "Advanced", "Magpie 设置"},
	} {
		d.section, d.sub = item.section, item.sub
		render(item.name, defaultWidth, defaultHeight)
		if item.name == "usage" {
			render("wide", 1440, 960)
			render("short", 892, 476)
		}
		render(item.name+"-small", minWidth, minHeight)
	}
	d.section, d.sub = "Sessions", ""
	d.bookSelection = map[string]bool{"0": true, "1": true}
	render("session-selected", defaultWidth, defaultHeight)
	render("session-selected-small", minWidth, minHeight)
	d.bookSelection = nil
	d.sub = "回收站"
	d.trash.data = &[]sessions.Trashed{
		{Key: "codex/demo1", Agent: "codex", Title: "测试窗口自适应布局", Cwd: "C:/work/Relayouter", Deleted: time.Now().Add(-time.Hour), Size: 543221},
		{Key: "claude/demo2", Agent: "claude", Title: "比较每日统计", Cwd: "C:/work/Relayouter", Deleted: time.Now().Add(-48 * time.Hour), Size: 1764331},
	}
	render("session-trash", defaultWidth, defaultHeight)
	render("session-trash-small", minWidth, minHeight)
	d.sub = ""
	d.promptSheet(d.codexMoveSheet([]codexChange{{"0", "测试窗口自适应布局", "custom", "magpie"}, {"1", "比较每日统计", "openai", "magpie"}}, false))
	render("session-move", defaultWidth, defaultHeight)
	d.promptSheet(nil)
	d.phrase = "用量"
	d.bookHits.data = &sessionHits{
		phrase: d.phrase, status: "正文匹配 1 个会话",
		matches: map[string]sessions.Hit{"0": {Role: "user", Match: "用量", After: "页首次打开时"}},
	}
	d.reader.data.Parts = append(d.reader.data.Parts, sessions.Part{Kind: "tool_result", Role: "tool", Name: "读取统计", Text: "今日用量已更新"})
	d.reader.data.Turns, d.reader.data.TurnsBefore = 1253, 319
	render("session-search", defaultWidth, defaultHeight)
	render("session-search-small", minWidth, minHeight)
	d.readerList.stepMatch(-1)
	render("session-tool", defaultWidth, defaultHeight)
	d.resetBookNavigation()
	d.section, d.sub = "03-Providers", ""
	d.editRule(d.providers.data.groups["group-1"], d.providers.data.groups["group-1"].Members, 0)
	render("edit-rule", defaultWidth, defaultHeight)
	d.dialog = nil
	d.editGroup("")
	render("edit-group", defaultWidth, defaultHeight)
	d.dialog = nil
	d.providerTab = "可用模型"
	render("models", defaultWidth, defaultHeight)
	d.providerTab = ""
	d.addProvider()
	render("edit-provider", defaultWidth, defaultHeight)
	d.dialog = nil
	d.openCommands()
	render("palette", defaultWidth, defaultHeight)
	d.commands = false
	d.section = "01-Usage"
	for _, v := range []namedValue{{"概览", "usage"}, {"额度", "quota"}, {"会话", "activity"}, {"上下文", "context"}} {
		d.tab = v.value
		render(v.name, defaultWidth, defaultHeight)
		render(v.name+"-client", 887, 593)
		render(v.name+"-small", minWidth, minHeight)
		render(v.name+"-wide", 1350, 910)
	}
	d.tab = "会话"
	original := d.activity.data.filter
	d.activity.data.filter = activityFilter{days: 30, agent: "claude", model: "claude-sonnet-4-5-20250929", place: "Relayouter · Windows 桌面客户端", label: "开发与性能调优"}
	render("activity-filtered", defaultWidth, defaultHeight)
	render("activity-filtered-small", minWidth, minHeight)
	d.activityFilter, d.activity.data.filter = original, original
	d.tab = "概览"
	d.options.ExpandQuota = true
	render("overview-allowances", defaultWidth, defaultHeight)
	d.options.QuotaTable = true
	render("overview-allowances-small", minWidth, minHeight)
	d.options.ExpandQuota, d.options.QuotaTable = false, false
	d.overviewJump = "最近请求"
	ui.NewTester(d.view, defaultWidth, defaultHeight).Frame()
	render("overview-recent", defaultWidth, defaultHeight)
	d.overviewJump = "Agent"
	ui.NewTester(d.view, defaultWidth, defaultHeight).Frame()
	render("overview-groups", defaultWidth, defaultHeight)
	render("overview-groups-small", minWidth, minHeight)
	d.overviewScroll.Y = 0
	d.tokenDetailsOpen = true
	render("overview-tokens", 887, 593)
	render("overview-tokens-small", minWidth, minHeight)
	d.tokenDetailsOpen = false
	d.options.ShareKind, d.options.ShareMetric = "供应商", "费用"
	render("overview-providers", defaultWidth, defaultHeight)
	d.options.ShareKind, d.options.ShareMetric = "", ""
	d.options.Lines = false
	render("overview-stack", defaultWidth, defaultHeight)
	d.options.WithCache = true
	render("overview-cache", defaultWidth, defaultHeight)
	d.options.WithCache = false
	d.options.Lines = true
	d.tab = "额度"
	q := d.quotas[0]
	d.selectCurve(cardID(q), "5 小时")
	render("quota-single", defaultWidth, defaultHeight)
	d.zoomCurve = cardID(q)
	d.quotaScroll.Y = 245
	render("quota-zoom", defaultWidth, defaultHeight)
	d.quotaScroll.Y = 0
	d.zoomCurve = ""
	d.selectCurve(cardID(q), "5 小时")
	d.pickCycle(cardID(q), d.quotaPlot(q, time.Now()), 1)
	render("quota-past", 887, 593)
	d.cardCycle = nil
	d.options.QuotaTable = true
	render("table", defaultWidth, defaultHeight)
	d.toggleTableCard(cardID(q))
	d.selectCurve(cardID(q), "5 小时")
	render("table-open", defaultWidth, defaultHeight)
	render("table-open-small", minWidth, minHeight)
	d.toggleTableCard(cardID(q))
	d.selectCurve(cardID(q), "5 小时")
	multi := d.quotas[0]
	multi.User = "long.example@a-very-long-account-name.example"
	multi.Windows = append([]provider.QuotaWindow{}, multi.Windows...)
	multi.Windows[0].Used = 75
	other := multi.Windows[0]
	other.Pool = "Codex"
	other.Used = 46
	multi.Windows = append(multi.Windows, other)
	d.quotas = append(d.quotas, multi)
	multi.User, multi.Off = "paused@example.com", true
	d.quotas = append(d.quotas, multi)
	d.options.TableOpen = map[string]bool{"openai": true}
	render("table-multi", 887, 593)
	d.options.QuotaTable = false
	render("quota-pools", defaultWidth, defaultHeight)
	render("quota-pools-small", minWidth, minHeight)
	d.foldAllQuotas()
	render("quota-folded", defaultWidth, defaultHeight)
	d.foldAllQuotas()
	d.options.QuotaTable = true
	now := time.Now()
	raw := []provider.SubscriptionQuota{
		{Provider: "openrouter", Name: "OpenRouter", User: "studio", Alias: "工作室", Named: true, Balance: "$1,062.50", SharedBalance: "one", ReadAt: &now},
		{Provider: "openrouter", Name: "OpenRouter", User: "studio-2", Alias: "工作室 2", Named: true, Balance: "$1,062.50", SharedBalance: "one", ReadAt: &now},
		{Provider: "openrouter", Name: "OpenRouter", User: "test", Alias: "测试环境", Named: true, Balance: "$21.51", ReadAt: &now},
		{Provider: "deepseek", Name: "DeepSeek", User: "personal", Alias: "个人", Named: true, Balance: "¥38.26", ReadAt: &now},
		{Provider: "deepseek", Name: "DeepSeek", From: "办公室", User: "remote", Alias: "共享", Named: true, Balance: "$18.12", ReadAt: &now},
	}
	d.quotas = raw
	d.quotaDisplay = prepareQuotaCards(raw)
	render("table-balances", defaultWidth, defaultHeight)
	render("table-balances-small", minWidth, minHeight)
	d.quotas = append([]provider.SubscriptionQuota{q}, raw...)
	d.quotaDisplay = prepareQuotaCards(d.quotas)
	render("table-mixed", 887, 593)
	d.quotaDisplay = quotaPresentation{}
	d.quotas = nil
	d.budgets.data = &[]spendCap{
		{ID: "spend:studio|budget|month", Provider: "studio", Name: "Studio", SpendCap: provider.SpendCap{USD: 120, Period: "month"}, Spent: 68.4},
		{ID: "spend:lab|key|a", Provider: "lab", Name: "Lab", Key: "测试", SpendCap: provider.SpendCap{USD: 40, Period: "day"}, Spent: 24.12},
	}
	render("budgets", defaultWidth, defaultHeight)
	d = fixture()
	d.options.QuotaTable = false
	d.tab = "会话"
	d.options.SessionChart = "日历"
	render("activity-calendar", defaultWidth, defaultHeight)
	d.options.SessionChart = ""
	d.sessionScroll.Y = 100000
	render("activity-recent", defaultWidth, defaultHeight)
	d.sessionScroll.Y = 0
	d.activityListMode = true
	render("activity-list", defaultWidth, defaultHeight)
	render("activity-list-small", minWidth, minHeight)
	d.recentKey = d.activity.data.list.Sessions[0].key()
	d.recentSource = d.activity.data.list
	d.recentWork.data = &sessions.Work{Requests: 24, ToolCalls: 15}
	d.sessionRows.ScrollTo(1, ui.Start)
	render("activity-detail", defaultWidth, defaultHeight)
	d.closeRecentDetail()
	d.activityListMode = false
	d.toggleTopSession(d.activity.data, d.activity.data.list.Sessions[0].key())
	d.activityJump = "用量最高的会话"
	ui.NewTester(d.view, defaultWidth, defaultHeight).Frame()
	render("activity-top", defaultWidth, defaultHeight)
	d.closeTopSession()
	d.activityJump = "工具使用"
	ui.NewTester(d.view, defaultWidth, defaultHeight).Frame()
	render("activity-tools", defaultWidth, defaultHeight)
	d.activityJump = "技能使用"
	ui.NewTester(d.view, defaultWidth, defaultHeight).Frame()
	render("activity-skills", defaultWidth, defaultHeight)
	d.tab = "上下文"
	selected := &d.contextReport.data.Sessions[0]
	d.focus = selected.target()
	d.contextDetail.data = &contextDetail{series: selected, requestPrompt: selected.latest()}
	render("prompt", defaultWidth, defaultHeight)
	render("prompt-small", minWidth, minHeight)
	render("prompt-wide", 1220, 860)
	d.options.ContextMap = true
	render("prompt-map", 887, 593)
	d.detailScroll.Y = 526
	render("prompt-items", defaultWidth, defaultHeight)
	reader := previewReader(d)
	d.promptSheet(reader.sheet(d))
	render("prompt-reader", defaultWidth, defaultHeight)
	render("prompt-reader-small", minWidth, minHeight)
	reader.reply = true
	render("prompt-reply", defaultWidth, defaultHeight)
	d.promptSheet(nil)
	d.options.ContextMap = false
	d.resetContextFocus()
	d.contextJump = "会话窗口"
	ui.NewTester(d.view, defaultWidth, defaultHeight).Frame()
	render("context-list", defaultWidth, defaultHeight)
	render("context-list-small", minWidth, minHeight)
	d.contextExpanded = selected.Agent + "\x00" + selected.Key
	d.contextJump = d.contextExpanded
	ui.NewTester(d.view, defaultWidth, defaultHeight).Frame()
	render("context-inline", defaultWidth, defaultHeight)
	d.contextExpanded = ""
	d.openRoute(stats.Request{Route: selected.LatestID, At: selected.Last})
	k := routeKey(selected.LatestID)
	d.trace.data = &traceView{rows: map[string]*traceRow{k: {at: selected.Last, id: selected.LatestID, model: selected.Model, provider: "OpenAI", origin: "Codex", millis: 3410, ttft: 850, status: "HTTP 200"}}, prompt: selected.latest()}
	render("context-route", defaultWidth, defaultHeight)
	render("context-route-small", minWidth, minHeight)
	d.back(false)
	d.expandedAdvice = "codex/compact/"
	d.contextScroll.Y = 0
	render("context-advice", defaultWidth, defaultHeight)
	d.expandedAdvice = ""
	d.expandedProfile = "codex"
	d.contextScroll.Y = 186
	render("context-profile", defaultWidth, defaultHeight)
	d.section = "02-Requests"
	originalRows, originalSelection, originalTotal := d.page.Rows, d.page.Selection, d.page.Total
	d.page.Rows = nil
	for _, r := range originalRows {
		if r.Model == "GPT-5.4" || r.Model == "Gemini 3.1 Pro" {
			d.page.Rows = append(d.page.Rows, r)
		}
	}
	d.page.Total = len(d.page.Rows)
	d.page.Selection = stats.KeyUse{Calls: d.page.Total, Tokens: d.page.Total * 22782, Cost: float64(d.page.Total) * .0118}
	d.query.Model = "GPT-5.4" + usage.PickSep + "Gemini 3.1 Pro"
	d.page.Query = d.query
	d.picker = usagePicker{key: "全部模型", open: true}
	render("request-picks", 887, 593)
	d.picker.open = false
	render("request-filtered-small", minWidth, minHeight)
	fixtureRequestChart(d, true)
	render("request-heat", defaultWidth, defaultHeight)
	day := d.plot.data.Bins[109]
	d.query.Pick = day.Span
	filtered, filteredSelection := d.page.Rows, d.page.Selection
	d.page.Rows = nil
	for i := 0; i < min(day.Calls, stats.PageSize); i++ {
		row := filtered[i%len(filtered)]
		row.At = day.At.Add(18*time.Hour - time.Duration(i)*time.Minute)
		row.Input, row.Read, row.Output, row.Cost = 1000, 522, 410, .041
		d.page.Rows = append(d.page.Rows, row)
	}
	d.page.Total, d.page.Selection = day.Calls, day.KeyUse
	d.page.Query = d.query
	render("request-pick", defaultWidth, defaultHeight)
	render("request-pick-small", minWidth, minHeight)
	d.options.PinnedRanges = []string{"week", "yesterday", "month", "lastmonth", "90d"}
	render("request-pick-short", 887, 466)
	d.options.PinnedRanges = nil
	d.query.Pick = stats.Span{}
	d.page.Rows, d.page.Total, d.page.Selection = filtered, len(filtered), filteredSelection
	d.page.Query = d.query
	fixtureRequestChart(d, false)
	render("request-trend", defaultWidth, defaultHeight)
	d.options.TrendMetric = "输出速度"
	d.options.TrendLines = true
	render("request-speed", defaultWidth, defaultHeight)
	render("request-speed-small", minWidth, minHeight)
	d.options.TrendMetric, d.options.TrendLines = "", false
	d.options.RequestChart = ""
	d.query.Model = ""
	d.page.Rows, d.page.Total, d.page.Selection = originalRows, originalTotal, originalSelection
	d.page.Query = d.query
	d.inspected = &d.page.Rows[0]
	render("inspect", defaultWidth, defaultHeight)
	d.section = "01-Usage"
	d.inspected = nil
	d.tab = "概览"
	d.options.PinnedRanges = []string{"yesterday", "week", "month", "lastmonth", "90d"}
	render("pinned", defaultWidth, defaultHeight)
	render("pinned-small", minWidth, minHeight)
	d.options.PinnedRanges = nil
	d.openRange()
	render("periods", defaultWidth, defaultHeight)
	render("periods-small", minWidth, minHeight)
	rate := &catalog.Price{Input: 3, Output: 15, CacheRead: .3, CacheWrite: 3.75, CacheWrite1h: 6}
	d.dialog = d.priceEditor("studio-lab", modelPricing{}, []priceReference{{Model: "gpt-5.4", Price: rate}})
	render("prices", defaultWidth, defaultHeight)
	d.dialog = nil
	d.options.Lines = true
	render("compare", defaultWidth, defaultHeight)
	render("compare-wide", 1370, 925)
	d.trendMetric = "输出速度"
	render("overview-speed", defaultWidth, defaultHeight)
	d.trendMetric = ""
	d.options.Lines = false
	theme(true)
	d.night = true
	render("night", defaultWidth, defaultHeight)
	theme(false)
}

func fixtureRequestChart(d *desktop, heat bool) {
	d.options.RequestChart = "趋势"
	now := d.page.Updated.In(usage.Zone(""))
	d.plotSpec = d.page.PlotSpec(heat, 0, now)
	if heat {
		d.options.RequestChart = "热力图"
	} else {
		d.plotSpec.Split = d.trendDimension()
	}
	plot := &stats.RequestPlot{Spec: d.plotSpec, FirstYear: now.Year() - 1, Unit: "hour"}
	d.plot.data = plot
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	end := start.AddDate(0, 0, 1)
	if heat {
		start = time.Unix(0, d.plotSpec.Bounds.From).In(now.Location())
		plot.Unit = "day"
	}
	for i := 0; start.Before(end); i++ {
		next := start.Add(time.Hour)
		if heat {
			next = start.AddDate(0, 0, 1)
		}
		k := (i*i*7 + i*17 + 41) % 113
		if i%13 < 3 || start.After(now) {
			k = 0
		}
		plot.Bins = append(plot.Bins, stats.Bin{Span: stats.Span{From: start.UnixNano(), Until: next.UnixNano()}, At: start, KeyUse: stats.KeyUse{Calls: k, Tokens: k * 1932, Cost: float64(k) * .041}})
		start = next
	}
	if heat {
		return
	}
	for i, m := range d.page.Models {
		if d.query.Model != "" && !strings.Contains(d.query.Model, m.ID) {
			continue
		}
		g := stats.PlotSeries{Key: stats.RankPick{By: "model", ID: m.ID}, Points: map[int]stats.Bin{}}
		g.Total.TPS = 131 - float64(i*19)
		plot.Series = append(plot.Series, g)
	}
	for i := range plot.Bins {
		b := &plot.Bins[i]
		if b.Calls == 0 {
			continue
		}
		b.TPS, b.Measured, b.TTFT, b.Timed = 90+float64((i*17)%51), b.Calls, 750, b.Calls
		b.UpBytes, b.DownBytes = int64(b.Calls*14700), int64(b.Calls*10300)
		left := b.Calls
		for k := range plot.Series {
			s := &plot.Series[k]
			n := left
			if k+1 < len(plot.Series) {
				n = n * (52 + i%3*9) / 100
			}
			left -= n
			if n == 0 {
				continue
			}
			s.Points[i] = stats.Bin{Span: b.Span, At: b.At, KeyUse: stats.KeyUse{Calls: n, Tokens: n * 1932, Cost: float64(n) * .041},
				TPS: b.TPS - float64(k*30), Measured: n, TTFT: b.TTFT, Timed: n, UpBytes: int64(n * 14700), DownBytes: int64(n * 10300)}
			s.Total.Calls += n
			s.Total.Tokens += n * 1932
			s.Total.Cost += float64(n) * .041
			s.Total.Measured += n
			s.Total.Timed += n
			s.Total.TTFT = 750
			s.Total.UpBytes += int64(n * 14700)
			s.Total.DownBytes += int64(n * 10300)
		}
	}
}
