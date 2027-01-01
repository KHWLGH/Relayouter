package desktop

import (
	"context"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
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
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/tune"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/history"
	"github.com/yetone/magpie/relayouter/internal/desktop/inspector"
	"github.com/yetone/magpie/relayouter/internal/desktop/ledger"
	"github.com/yetone/magpie/relayouter/internal/desktop/preferences"
	"github.com/yetone/magpie/relayouter/internal/desktop/quota"
	"github.com/yetone/magpie/relayouter/internal/desktop/resources"
	"github.com/yetone/magpie/relayouter/internal/desktop/tray"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/sessionstats"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// The first model of each preset is used by its agent, the usage charts and
// the routing group. Keep the examples local so previews work offline.
var previewProviders = []struct {
	id, agent string
	models    []catalog.Model
}{
	{"openai", "Codex", []catalog.Model{
		{ID: "gpt-6.3-astra", Name: "GPT-6.3 Astra", Context: 1_050_000},
		{ID: "gpt-6.2-sol", Name: "GPT-6.2 Sol", Context: 1_050_000},
		{ID: "gpt-6.1-terra", Name: "GPT-6.1 Terra", Context: 1_050_000},
		{ID: "gpt-6-luna", Name: "GPT-6 Luna", Context: 1_050_000},
	}},
	{"anthropic", "Claude Code", []catalog.Model{
		{ID: "claude-sonnet-5-6", Name: "Claude Sonnet 5.6", Context: 1_000_000},
		{ID: "claude-opus-5-6", Name: "Claude Opus 5.6", Context: 1_000_000},
		{ID: "claude-haiku-5-5", Name: "Claude Haiku 5.5", Context: 1_000_000},
	}},
	{"google", "Antigravity CLI", []catalog.Model{
		{ID: "gemini-4-neon", Name: "Gemini Neon", Context: 1_048_576},
		{ID: "gemini-helium", Name: "Gemini Helium", Context: 1_048_576},
	}},
	{"deepseek", "OpenCode", []catalog.Model{
		{ID: "deepseek-flash", Name: "DeepSeek Flash", Context: 1_048_576},
		{ID: "deepseek-v4-pro", Name: "DeepSeek V4 Pro", Context: 1_048_576},
	}},
}

func fixture() *desktop {
	return fixtureAt(time.Now().Truncate(time.Minute))
}

func fixtureAt(now time.Time) *desktop {
	q := stats.Query{Period: usage.Today}
	m := stats.Metrics{P95: 1430, Errors: 32, Calls: 3218, Tokens: 13752092, Input: 8420826, Output: 1932725, Read: 3234392, Write: 164149, Reasoning: 74421, HasCache: true, HitRate: .274, TTFT: 740, Timed: 1814, Measured: 1388, TPS: 71.3, Cost: 39.24}
	p := &stats.Page{Query: q, Updated: now, Total: 3218, Selection: stats.KeyUse{Calls: m.Calls, Tokens: m.Tokens, Cost: m.Cost}, Compared: 11460000, ComparedIO: 9632010, Sum: m, Active: 18, Bucket: "hour", Hours: map[string][24]int{}}
	d := newDesktop()
	d.Ctx, d.Section, d.Tab, d.Query, d.Page = context.Background(), "01-Usage", "概览", q, p
	var choices []agentpkg.Option
	var presets []provider.Provider
	for i, source := range previewProviders {
		preset, err := provider.FromPreset(source.id)
		if err != nil {
			panic(err)
		}
		presets = append(presets, preset)
		model := source.models[0]
		choices = append(choices, agentpkg.Option{
			Label: model.Name, Value: model.Name, Ref: source.id + "/" + model.ID, Group: preset.Name,
		})
		split := [5]int{0, 52, 78, 92, 100}
		part := func(n int) int { return n*split[i+1]/100 - n*split[i]/100 }
		g := stats.Metrics{Input: part(m.Input), Output: part(m.Output), Read: part(m.Read), Write: part(m.Write),
			Calls: part(m.Calls), Errors: part(m.Errors), Reasoning: part(m.Reasoning), HasCache: true, HitRate: m.HitRate,
			Cost: m.Cost * float64(split[i+1]-split[i]) / 100, TTFT: int64(480 + i*157), Timed: part(m.Timed), TPS: 80.5 - float64(i)*8, Measured: part(m.Measured)}
		g.Tokens = g.Input + g.Output + g.Read + g.Write
		p.Models = append(p.Models, stats.Group{ID: model.Name, Metrics: g})
	}
	d.Providers.Data = &connections.ProviderCatalog{Sources: map[string]connections.ProviderInfo{}, Presets: provider.Presets(), Groups: map[string]provider.Group{}}
	d.Agents.Data = &connections.AgentCatalog{Agents: map[string]connections.AgentInfo{}}
	// The trace shows the first member returning 429 and the second answering.
	group := provider.Group{ID: "group-1", Name: "默认路由", Routing: provider.Ordered, Affinity: provider.AffinitySession,
		Members: []string{choices[1].Ref, choices[0].Ref, choices[2].Ref, choices[3].Ref}}
	secondary := previewProviders[0].models[1]
	secondaryRef := presets[0].ID + "/" + secondary.ID
	choices = append(choices,
		agentpkg.Option{Value: group.Ref(), Label: group.Name, Ref: group.Ref()},
		agentpkg.Option{Value: secondaryRef, Label: secondary.Name, Ref: secondaryRef, Group: presets[0].Name},
	)
	d.Providers.Data.Groups[group.ID] = group
	d.Providers.Data.Stored = map[string]provider.Group{group.ID: group}
	d.Providers.Data.GroupItems = []widgets.Item{{ID: group.ID, Name: group.Name, Note: "4 个成员，按顺序"}}
	var recent []int
	for i := 0; i < 60; i++ {
		v := 200
		if i == 0 || i == 26 {
			v = 429
		}
		recent = append(recent, v)
	}
	p.Keys = map[string]stats.KeyUse{stats.SessionID("provider", "first"): {Calls: 2310, Tokens: 2418103, Cost: 19.92}}
	for i, preset := range presets {
		source := previewProviders[i]
		pid, name, agent := preset.ID, preset.Name, source.agent
		p.Providers = append(p.Providers, stats.Group{ID: pid, Metrics: p.Models[i].Metrics, Recent: recent})
		d.Providers.Data.Items = append(d.Providers.Data.Items, widgets.Item{ID: pid, Name: name, Note: "2 把密钥"})
		info := connections.ProviderInfo{ID: pid, Name: name, Host: preset.Host(), Ready: true, BalanceQuery: true, OwnBalance: true, Keys: []provider.KeyInfo{
			{ID: "first", Masked: "•••• 8F2A", Name: "Primary", Active: true, On: true, Weight: 1},
			{ID: "second", Masked: "•••• 7C73", Name: "Backup", On: true, Weight: 1}}}
		info.Mode = "listed"
		info.Allowed = map[string]bool{}
		for _, m := range source.models {
			info.Models = append(info.Models, widgets.Item{ID: m.ID, Name: m.ID, Note: widgets.ShortNum(m.Context) + " 上下文"})
			info.Allowed[m.ID] = true
		}
		info.AllModels = info.Models
		d.Providers.Data.Sources[pid] = info
		a := connections.AgentInfo{
			ID: agent, Name: agent, Connected: true,
			Choices: map[string][]widgets.NamedValue{
				"model":  {{Value: p.Models[i].ID, Name: name + "  /  " + p.Models[i].ID}, {Value: "other", Name: "Other model"}},
				"effort": {{Value: "高", Name: "高"}, {Value: "低", Name: "低"}},
			},
			Fields: []widgets.Item{{ID: "model", Name: "主模型", Note: p.Models[i].ID}, {ID: "effort", Name: "推理强度", Note: "高"}},
			Options: map[string][]agentpkg.Option{
				"effort": {{Value: "", Label: "默认", Takes: "中"}, {Value: "低"}, {Value: "中"}, {Value: "高"}, {Value: "极高"}},
				"model":  {{Value: "", Label: "使用默认设置"}, {Value: "local", Label: p.Models[i].ID, Direct: name}},
			},
		}
		a.Options["model"] = append(a.Options["model"], choices...)
		d.Agents.Data.Quick = append(d.Agents.Data.Quick, a.ID)
		d.Agents.Data.Items = append(d.Agents.Data.Items, widgets.Item{ID: agent, Name: agent, Note: p.Models[i].ID})
		d.Agents.Data.Agents[a.ID] = a
		var picks []agentpkg.Option
		for _, model := range info.Models {
			val := model.ID
			if model.ID == source.models[0].ID {
				val = a.Fields[0].Note
			}
			picks = append(picks, agentpkg.Option{Ref: pid + "/" + model.ID, Value: val})
		}
		picks = append(picks, agentpkg.Option{Ref: group.Ref(), Value: group.Ref()})
		d.Agents.Data.AddTargets(a.ID, a.Fields[0], picks)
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
	samples := []struct {
		source, input, read, output int
		first, duration             int64
		cost                        float64
	}{
		{0, 12850, 9504, 428, 740, 2450, .123722},
		{1, 3064, 2048, 135, 372, 1840, .007888},
		{0, 1232, 20864, 146, 518, 1620, .024042},
		{2, 3184, 0, 822, 912, 5960, .0187},
		{1, 1520, 7680, 354, 460, 2180, .008116},
		{3, 927, 1024, 93, 274, 860, .000396},
		{0, 722, 5760, 261, 623, 2812, .01852},
		{1, 2064, 4096, 502, 812, 3485, .009967},
		{2, 6912, 2048, 87, 345, 970, .0092},
	}
	for i := 0; i < stats.PageSize; i++ {
		sample := samples[i%len(samples)]
		j := sample.source
		row := stats.Request{
			At: now.Add(-time.Duration(i*52) * time.Second), Route: int64(80422 - i),
			Source: usage.SourceGateway, Status: "成功", Code: 200, Session: "bed88cdb819ca14f",
			Model: p.Models[j].ID, Provider: p.Providers[j].ID, Agent: p.Agents[j].ID,
			TTFT: sample.first, Duration: sample.duration, Input: sample.input, Read: sample.read,
			Output: sample.output, Cost: sample.cost, Priced: true,
		}
		if i == 1 {
			row.Status, row.Code, row.Duration = "限流", 429, 215
			row.Input, row.Read, row.Output, row.TTFT, row.Cost = 0, 0, 0, 0, 0
		}
		timing := usage.Record{Output: row.Output, TTFT: row.TTFT, Millis: row.Duration}
		if tokens, ms := timing.Decode(); ms > 0 {
			row.TPS = 1000 * float64(tokens) / float64(ms)
		}
		p.Rows = append(p.Rows, row)
	}
	d.Gate.Data = &connections.GatewayView{
		Url: "http://" + gateway.DefaultAddr, Address: gateway.DefaultAddr,
		Served: gateway.Served{Running: true}, Counted: true, Callers: map[string]connections.Caller{},
	}
	reset := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, now.Location())
	for i, sample := range []struct {
		name, suffix string
		calls        int
		cost         float64
	}{
		{"CI Runner", "391C", 1235, 18.30},
		{"Workbench", "641F", 856, 12.48},
		{"Playground", "B792", 196, 3.06},
	} {
		id, name := fmt.Sprint(i), sample.name
		tokens := int64(sample.calls) * 4706
		k := connections.Caller{
			Key: access.Key{ID: id, Name: name, Masked: "mg-••••-" + sample.suffix,
				Limit: &access.Limit{Period: "month", Cost: 30}, Models: []string{choices[0].Ref, choices[1].Ref}},
			Spend: budget.Spending{
				Month: budget.Spend{Calls: sample.calls, Cost: sample.cost, Tokens: tokens},
				Total: budget.Spend{Calls: sample.calls * 3, Cost: sample.cost * 3, Tokens: tokens * 3},
				Today: budget.Spend{Calls: sample.calls / 4, Cost: sample.cost / 4, Tokens: tokens / 4},
			},
			Used: []budget.Status{{Period: "month", Cost: sample.cost, CostLimit: 30, Reset: reset}},
		}
		d.Gate.Data.Keys = append(d.Gate.Data.Keys, widgets.Item{ID: id, Name: name, Note: "普通  " + k.Masked})
		d.Gate.Data.Callers[id] = k
	}
	lib := &resources.ResourceLibrary{Categories: map[string][]resources.Resource{}, Agents: []widgets.Item{{ID: "Codex", Name: "Codex", Note: ""}, {ID: "Claude Code", Name: "Claude Code", Note: ""}}}
	lib.Agents = append(lib.Agents, widgets.Item{ID: "agy", Name: "Antigravity CLI"}, widgets.Item{ID: "opencode", Name: "OpenCode"})
	lib.Targets = map[string][]widgets.Item{"技能": lib.Agents, "MCP 服务": lib.Agents}
	for i, k := range []string{"技能", "指令集", "MCP 服务", "记忆", "Claude 插件", "Pi 包", "项目", "子 Agent", "命令", "规则", "Hooks", "环境变量"} {
		lib.Menu = append(lib.Menu, widgets.Item{ID: k, Name: k, Note: widgets.Number([]int{4, 2, 3, 0, 1, 1, 1, 2, 0, 0, 0, 0}[i])})
	}
	for i, name := range []string{"代码审查", "工作日志", "文档索引", "测试报告"} {
		lib.Categories["技能"] = append(lib.Categories["技能"], resources.Resource{Name: name, Note: []string{"检查变更并给出审查意见", "整理每日工作进度", "搜索项目技术文档", "生成本机测试报告"}[i], Agents: [][]string{{"Codex", "Claude Code"}, {"Claude Code"}, {"Codex"}, nil}[i]})
	}
	lib.Categories["Claude 插件"] = []resources.Resource{{Name: "团队开发工具", Note: "1.4.2", Agents: []string{"Claude Code"}}}
	lib.Categories["Pi 包"] = []resources.Resource{{Name: "项目笔记", Note: "2.1.0", Agents: []string{"pi"}}}
	lib.Categories["MCP 服务"] = []resources.Resource{
		{Name: "GitHub", Transport: "http", Note: "仓库与议题", Agents: []string{"Codex", "Claude Code"}},
		{Name: "Notebook", Transport: "http", Note: "项目笔记", Agents: []string{"Claude Code"}},
		{Name: "浏览器", Transport: "stdio", Connection: "直连", Agents: []string{"Codex"}},
	}
	d.Shelf.Data = lib
	d.Works.Data = &resources.ArtCollection{
		Items: []widgets.Item{{ID: "1", Name: "用量趋势对照", Note: "已置顶   /   Relayouter"}, {ID: "2", Name: "请求时间分布", Note: "本机   /   今天"}},
		ByID: map[string]*artifact.Artifact{
			"1": {ID: "1", Title: "用量趋势对照", Pinned: true, Folder: "Relayouter", Updated: now, Versions: []artifact.Version{
				{N: 1, Label: "第一版", Agent: "codex", Size: 12990, At: now.Add(-9 * time.Hour)},
				{N: 2, Label: "加入本周与上周对比", Agent: "claude", Size: 15398, At: now.Add(-time.Hour)},
				{N: 3, Label: "补充缓存命中率", Agent: "codex", Size: 18312, At: now},
			}},
			"2": {ID: "2", Title: "请求时间分布", Updated: now, Versions: []artifact.Version{{N: 1, Label: "第一版", Agent: "claude", Size: 18420, At: now}}},
		},
	}
	d.Books.Data = &history.Conversations{Items: []widgets.Item{{ID: "0", Name: "用量页首次打开优化", Note: "Codex   /   17:02"}, {ID: "1", Name: "调整图表刻度", Note: "Claude Code   /   昨天"}}, ByID: map[string]sessions.Session{"0": {ID: "0", Agent: "Codex", Title: "用量页首次打开优化", Cwd: "Relayouter", Resume: "codex resume <id>", Cost: 4.34, Tokens: sessions.Tokens{Input: 86201}}}}
	d.Reader.Data = &history.Transcript{ID: "0", Transcript: sessions.Transcript{Parts: []sessions.Part{{Role: "user", Text: "用量页首次打开时，能不能先看到今天的数字，再在后台同步？"}, {Role: "assistant", Text: "可以。先读取已保存的用量概览，再在后台找出新增记录。\n\n这样即使有很长的历史记录，也能先看今日统计。\n\n~~~go\nsummary := cache.Today()\n~~~"}, {Role: "user", Text: "保留近 7 天和全部历史的切换。"}}}}
	d.ReadingID = "0"
	d.Settings.Data = &preferences.Configuration{Fields: preferences.SettingsFields(settings.Defaults())}
	state := gateway.TraceState{Routes: make([]gateway.Route, len(p.Rows))}
	for i, r := range p.Rows {
		route := &state.Routes[len(p.Rows)-1-i]
		*route = gateway.Route{
			ID: r.Route, Model: r.Model, Time: r.At, Status: r.Code, Done: true, Agent: r.Agent, Provider: r.Provider,
			Millis: r.Duration, TTFT: r.TTFT, Tokens: r.Input + r.Output + r.Read + r.Write, Output: r.Output,
			Tries: []gateway.Try{{ID: "a", Status: r.Code, Model: r.Model, TTFT: r.TTFT, Done: true, Millis: r.Duration}},
		}
		state.Totals.Requests = i + 1
		if r.Code >= 400 {
			state.Totals.Errors++
		}
		if i == 0 {
			route.Model, route.Served = "codex-auto-review", r.Model
			route.Group = &gateway.GroupRef{ID: group.ID, Ref: group.Ref(), Name: group.Name, Routing: group.Routing, Affinity: group.Affinity, Members: group.Members}
			route.Moved = &gateway.ModelMove{To: group.Ref(), Why: "stand-in"}
			route.Order = []gateway.Weighed{{ID: "b", Provider: p.Providers[1].ID}, {ID: "a", Provider: r.Provider}}
			route.Tries = append([]gateway.Try{{ID: "b", Model: p.Models[1].ID, Status: 429, Fail: "rate", Done: true, Millis: 215, Rest: &gateway.Rest{Until: r.At.Add(time.Minute)}}}, route.Tries...)
			route.Queued, route.Retried = 52, 215
			route.Tries[1].TTFT -= route.Queued + route.Retried
			route.Tries[1].Millis -= route.Queued + route.Retried
			state.Totals.Rerouted++
		}
	}
	d.Live = true
	d.Trace.Data = inspector.MergeTrace(nil, state)
	d.Masks.Data = &inspector.MaskView{Items: []widgets.Item{{ID: "1", Name: p.Models[1].ID, Note: now.Format("01/02 15:04") + "，替换 2 处"}}, Records: map[string]maskrec.Record{"1": {Model: p.Models[1].ID, Agent: "Claude Code", Provider: "anthropic", Time: now, Route: 801, Took: 2100, N: 2, Values: []maskrec.Value{{Kind: "EMAIL", By: "rule", Placeholder: "{EMAIL_1}", N: 2}}}}, Summary: maskrec.Summary{Requests: 326, N: 820, Blocked: 3, Warned: 1}}
	fixtureAnalysis(d, now)
	return d
}

func fixtureAnalysis(d *desktop, now time.Time) {
	// Quota cards check expiry against the wall clock, even in dated previews.
	when := time.Now().Truncate(time.Minute)
	for i, q := range []provider.SubscriptionQuota{
		{Provider: "openai", Name: "ChatGPT", Plan: "Plus"},
		{Provider: "anthropic", Name: "Claude", Plan: "Max 5×"},
		{Provider: "copilot", Name: "GitHub Copilot", Plan: "Pro"},
		{Provider: "deepseek", Name: "DeepSeek", Balance: "¥38.26", ReadAt: &when},
	} {
		q.User = fmt.Sprintf("user%d@example.com", i)
		q.AsOf = &when
		history := provider.QuotaHistory{Provider: q.Provider, User: q.User}
		if q.Provider == "copilot" {
			utc := when.UTC()
			start := time.Date(utc.Year(), utc.Month(), 1, 0, 0, 0, 0, time.UTC)
			end := start.AddDate(0, 1, 0)
			q.Windows = []provider.QuotaWindow{{Name: "每月", Used: 16, StartsAt: &start, ResetsAt: &end, Span: end.Sub(start)}}
		}
		if q.Provider == "openai" || q.Provider == "anthropic" {
			for j, window := range []string{"5 小时", "每周"} {
				duration := []time.Duration{5 * time.Hour, 168 * time.Hour}[j]
				origin := when.Add(-duration * 3 / 5)
				end := origin.Add(duration)
				value := float64([]int{31, 67}[i] + j*15)
				q.Windows = append(q.Windows, provider.QuotaWindow{Name: window, Used: value, StartsAt: &origin, ResetsAt: &end, Span: duration, Period: int64(duration.Seconds())})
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
		}
		d.Quotas = append(d.Quotas, q)
		if d.QuotaHistory.Data == nil {
			histories := quota.QuotaArchive{}
			d.QuotaHistory.Data = &histories
		}
		d.QuotaHistory.Data.Add(history)
		d.Page.Accounts = append(d.Page.Accounts, stats.Group{ID: stats.AccountID(q.Provider, q.User), Provider: q.Provider, Metrics: d.Page.Models[i].Metrics})
	}
	d.QuotaDisplay.Accounts = allowance.PrepareQuotaCards(d.Quotas).Accounts
	d.Page.Callers = []stats.Group{{ID: stats.SessionID("caller", "0"), Metrics: d.Page.Models[0].Metrics}}
	choices := []widgets.NamedValue{{Value: d.Page.Callers[0].ID, Name: "CI Runner"}}
	d.KeyChoices.Data = &choices
	x := &sessionstats.SessionActivity{Filter: sessionstats.ActivityFilter{Days: 30}, List: &sessionstats.ActivityList{}, Span: &sessionstats.ActivityRange{From: now.AddDate(0, 0, -29).Format(time.DateOnly), To: now.Format(time.DateOnly), Agents: map[string]string{"codex": "Codex", "claude": "Claude Code"}}}
	x.Overview = sessions.Overview{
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
		x.Overview.Tools.Weeks = append(x.Overview.Tools.Weeks, sessions.ToolWeek{
			Start: monday.AddDate(0, 0, 7*(i-4)).Format(time.DateOnly),
			Calls: map[string]int{"Shell": counts[0], "Read": counts[1], "Edit": counts[2]},
		})
	}
	for i := 0; i < 30; i++ {
		n := int(9300 * (2 + math.Sin(float64(i)*.87)) * (1 + float64(i%5)))
		day := sessionstats.DailyWork{Date: now.AddDate(0, 0, i-29).Format(time.DateOnly)}
		for j, project := range []string{"Relayouter", "Native Studio", "MyGo", "Magpie"} {
			t := sessions.Tokens{Input: n / (j + 1), Output: n / 6, CacheRead: n * 5}
			day.Usage = append(day.Usage, sessions.Usage{Agent: []string{"codex", "claude"}[j%2], Model: d.Page.Models[j].ID, Cwd: "C:/src/" + project, Tokens: t, Cost: float64(n) / 1e5, Priced: true})
		}
		for j, agent := range []string{"codex", "claude"} {
			act := sessionstats.ActiveTime{Agent: agent, Cwd: []string{"C:/src/Relayouter", "C:/src/Native Studio"}[j]}
			for hour := 7 + j*2; hour < 21+j*2; hour++ {
				act.Hours[hour] = int64(n * ((hour+2*j)%5 + 1) / (430 + 90*j))
				act.Seconds += act.Hours[hour]
			}
			day.Active = append(day.Active, act)
		}
		x.Span.Days = append(x.Span.Days, day)
		x.Overview.Days = append(x.Overview.Days, i%5+1)
		x.Overview.Messages = append(x.Overview.Messages, 25+i*5)
	}
	ctx := &inspector.ContextReport{Days: 7, Agents: []inspector.ContextAgent{
		{Agent: "codex", Requests: 1284, Sessions: 36, Calls: 1290, Errors: 6, Median: 38240, P90: 101236, Baseline: 14122, Window: 128000, Cache: .896, Growth: 2460, Compacts: 4, MCP: 3462, Score: 89,
			Scores: []inspector.ContextScore{{Key: "cache", Points: 39, Most: 40}, {Key: "lean", Points: 18, Most: 25}, {Key: "pace", Points: 17, Most: 20}, {Key: "reliable", Points: 15, Most: 15}},
			Tags:   []inspector.ContextTag{{Key: "cache-friendly", Tone: "good", Value: .896}, {Key: "steady", Tone: "good", Value: 0}}, Models: []string{d.Page.Models[0].ID, previewProviders[0].models[1].Name}, Shares: map[string]float64{"system": .08, "tools": .16, "files": .26, "results": .34, "chat": .16}, LatestID: 80422, LatestTime: now},
		{Agent: "claude", Requests: 583, Sessions: 12, Calls: 586, Errors: 3, Median: 58481, P90: 138452, Baseline: 11411, Window: 200000, Cache: .91, Growth: 2483, Score: 93, Models: []string{d.Page.Models[1].ID}, LatestID: 80421, LatestTime: now.Add(-2 * time.Minute)},
	}}
	for i, title := range []string{"用量页首次打开优化", "修复窗口缩放与字体渲染", "整理供应商路由规则", "历史会话全文搜索", "对齐额度卡片与周期计算", "本机缓存读取性能测试"} {
		a := ctx.Agents[i%2]
		last := now.Add(-time.Duration(i) * 17 * time.Minute)
		first := last.Add(-time.Hour)
		s := inspector.ContextSession{Key: fmt.Sprintf("session-%d", i), Title: title, Agent: a.Agent, Model: a.Models[0], First: first, Last: last, Requests: 24, LatestID: 80422 - int64(i), Peak: 94420, Compacts: 1, Window: 128000}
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
			s.Points = append(s.Points, inspector.ContextPoint{ID: s.LatestID - int64(23-j)*10, Time: first.Add(time.Hour * time.Duration(j) / 23), Tokens: tokens, Window: s.Window, Cache: tokens * 82 / 100})
		}
		ctx.Sessions = append(ctx.Sessions, s)
		local := sessionstats.LocalConversation{Session: sessions.Session{ID: s.Key, Title: s.Title, Agent: s.Agent, Start: first, Last: last, Cwd: "C:/src/Relayouter", Models: []sessions.Model{{Model: s.Model}}, Tokens: sessions.Tokens{Input: 482930 - i*52000, Output: 52401}, Cost: 3.12 - .27*float64(i)}, Name: widgets.ContextAgentName(a.Agent)}
		if i%2 == 0 {
			local.Labels = []string{"桌面端"}
		}
		local.Models[0].Tokens, local.Models[0].Priced, local.Models[0].Cost = local.Tokens, true, local.Cost
		x.List.Sessions = append(x.List.Sessions, local)
		x.Span.Keys = append(x.Span.Keys, local.Key())
		x.Overview.Top["tokens"] = append(x.Overview.Top["tokens"], sessions.Summary{ID: s.Key, Title: s.Title, Agent: s.Agent, Cwd: local.Cwd, Tokens: local.Tokens, Cost: local.Cost, Priced: true, Last: last, Models: []string{s.Model}, Active: int64(2600 - 220*i)})
	}
	x.List.Labels = []labels.Count{{Name: "桌面端", N: 3}}
	x.Span.Repos = map[string]string{"C:/src/Relayouter": "workspace/Relayouter"}
	x.Span.Others = []usage.RepoUse{{Computer: "Studio", Repo: "workspace/Relayouter", Agent: "codex", Model: previewProviders[0].models[0].ID, Tokens: sessions.Tokens{Input: 380923, Output: 82216}, Priced: true, Cost: 4.16}}
	x.Summarize()
	d.Activity.Data = x
	d.ActivityFilter = x.Filter
	d.ContextReport.Data = ctx
	d.ContextPeriod = 7
	d.Tuning.Data = &inspector.TuneState{Days: 7, Agents: []inspector.TuneAgent{{Agent: "codex", Calls: 1284, Advice: []inspector.TuneAdvice{
		{Knob: "compact", Compact: &tune.Compaction{Current: 128000, Best: 110000, Cost: 1318900, Low: 1120218, Facts: tune.Facts{Calls: 1284, Compacts: 4, Growth: 2460}, Curve: []tune.Point{{Value: 90000, Cost: 1523100, Compacts: 6}, {Value: 100000, Cost: 1352180, Compacts: 5}, {Value: 110000, Cost: 1120218, Compacts: 4}, {Value: 120000, Cost: 1241800, Compacts: 3}, {Value: 128000, Cost: 1318900, Compacts: 2}}}},
	}}}}
}

func previewReader(d *desktop) *inspector.PromptReader {
	s := &d.ContextReport.Data.Sessions[0]
	r := &inspector.PromptReader{Point: s.LatestPrompt().Point, Part: s.Latest.Parts[6], Selected: 14}
	for i := 1; i <= 15; i++ {
		r.Items = append(r.Items, gateway.PromptEntry{Name: fmt.Sprint(i), Tag: "turn", Tokens: 152 + i*8})
	}
	r.Items[14].Tokens = 2620
	r.Request.Data = &inspector.PromptBody{From: "archive", Blocks: inspector.TextBlocks([]gateway.PromptPiece{
		{Role: "user", Text: "看一下用量页的查询流程。切到全部历史再返回今天，能直接恢复之前的筛选和滚动位置吗？"},
		{Role: "assistant", Text: "我会检查切换时间范围时保存的查询条件，再验证返回时列表的起始位置。"},
		{Role: "call", Name: "shell", Text: "go test -run TestRequestFilterHistory ./..."},
		{Role: "result", Name: "shell", Text: "PASS\nok   relayouter   0.43s\n" + strings.Repeat("已检查会话、模型与日期筛选\n", 18)},
	})}
	r.Response.Data = &inspector.PromptBody{From: "archive", Blocks: inspector.TextBlocks([]gateway.PromptPiece{
		{Role: "assistant", Text: "从概览查看某个时段的请求后，按 Esc 可以回到原来的趋势图位置。再打开请求列表时，会恢复你之前选择的模型和日期范围。"},
	})}
	return r
}

func previewCache(d *desktop) *inspector.ContextLedger {
	s := d.ContextReport.Data.Sessions[0]
	page := &stats.InputPage{ID: s.Target().Hash, More: true}
	for i := range stats.InputPageSize {
		p := stats.CacheReading{At: s.Last.Add(-time.Duration(i) * time.Minute), Model: s.Model, Provider: "OpenAI",
			Route: s.LatestID - int64(i), Input: 800 + i*38, Read: 56000 - i*1220}
		switch i {
		case 1:
			p.Input, p.Read, p.Unknown = 51400, 0, true
		case 2:
			p.Input, p.Read, p.Write = 41829, 0, 5020
		case 3:
			p.Input, p.Read = 4620, 89800
		}
		page.Prompts = append(page.Prompts, p)
	}
	return &inspector.ContextLedger{InputPage: page, Cache: &stats.SessionCache{
		Known: 68, Unknown: 3, Misses: 6, Input: 290500, Write: 18200, Read: 2468420, Peak: page.Prompts[3], Before: page.Prompts[3], After: page.Prompts[2],
	}}
}

func mixedQuotaFixture() *desktop {
	d := fixture()
	d.Tab = "额度"
	d.Options.QuotaUsed = true
	when := time.Now().Truncate(time.Minute).Add(-2 * time.Minute)
	start := when.Add(-7*time.Hour - 18*time.Minute)
	reset := start.Add(7 * 24 * time.Hour)
	q := d.Quotas[0]
	q.AsOf = &when
	q.Windows = []provider.QuotaWindow{{Name: "7 days", StartsAt: &start, ResetsAt: &reset, CanPace: true, Used: 44}}
	line := provider.QuotaLine{Name: q.Windows[0].LineName()}
	for i := 0; i <= 11; i++ {
		line.Points = append(line.Points, provider.QuotaPoint{
			At: start.Add(when.Sub(start) * time.Duration(i) / 11), Start: &start, ResetsAt: &reset, Left: 100 - float64(i)*4,
		})
	}
	d.QuotaHistory.Data.Add(provider.QuotaHistory{Provider: q.Provider, User: q.User, Lines: []provider.QuotaLine{line}})
	d.Quotas = []provider.SubscriptionQuota{
		q,
		{Provider: "studio", Name: "工作室", Balance: "$35.21", AsOf: &when},
		{Provider: "lab", Name: "实验室", Balance: "$91.55", AsOf: &when},
	}
	d.QuotaDisplay = allowance.PrepareQuotaCards(d.Quotas)
	return d
}

func overviewFixture() *desktop {
	d := fixtureAt(time.Date(2026, time.December, 30, 20, 59, 0, 0, time.Local))
	d.Options.Lines = true
	d.ReduceMotion = true
	// Show the quota periods without wall-clock reset or expiry labels.
	for i := range d.Quotas {
		q := &d.Quotas[i]
		q.AsOf = nil
		for j := range q.Windows {
			q.Windows[j].StartsAt, q.Windows[j].ResetsAt = nil, nil
		}
	}

	// Hourly shares through 20:59 add up to 1000 for both days. Yesterday
	// continues past the comparison window to the end of the chart.
	p := d.Page
	distribute := func(points []stats.Point, totals stats.Metrics, shares [24]int) {
		start := 0
		for i, share := range shares {
			end := start + share
			part := func(n int) int { return n*end/1000 - n*start/1000 }
			v := &points[i]
			v.Input, v.Output = part(totals.Input), part(totals.Output)
			v.Read, v.Write = part(totals.Read), part(totals.Write)
			v.Tokens = v.Input + v.Output + v.Read + v.Write
			v.Cost = totals.Cost * float64(share) / 1000
			start = end
		}
	}
	distribute(p.Series, p.Sum, [24]int{
		29, 23, 12, 8, 5, 7, 12, 24, 47, 73, 91, 74, 43, 53, 77, 64, 93, 81, 46, 62, 76,
	})
	previous := stats.Metrics{Input: p.ComparedIO - p.ComparedIO/5, Output: p.ComparedIO / 5, Read: p.Compared - p.ComparedIO}
	distribute(p.Previous, previous, [24]int{
		19, 14, 9, 5, 5, 11, 24, 45, 74, 60, 48, 61, 74, 82, 58, 46, 64, 68, 85, 82, 66, 42, 35, 23,
	})

	// Independent hourly readings for the summary sparklines.
	calls := [...]int{93, 56, 32, 21, 18, 23, 54, 88, 183, 266, 219, 287, 153, 212, 250, 151, 274, 310, 135, 189, 204}
	cachePct := [...]int{17, 20, 31, 11, 6, 8, 22, 14, 27, 36, 49, 32, 13, 23, 34, 21, 26, 32, 32, 18, 16}
	ttft := [...]int64{360, 410, 470, 635, 265, 395, 560, 765, 620, 840, 1025, 725, 675, 590, 645, 940, 875, 1010, 680, 695, 530}
	for i, count := range calls {
		v := &p.Series[i]
		v.Calls, v.TTFT = count, ttft[i]
		v.HasCache, v.HitRate = true, float64(cachePct[i])/100
	}
	return d
}

func saveUIPreview(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	folder := os.Getenv("RELAYOUTER_PREVIEWS")
	if folder == "" {
		return
	}
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(folder, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestPreview(t *testing.T) {
	folder := os.Getenv("RELAYOUTER_PREVIEWS")
	if folder == "" {
		t.SkipNow()
	}
	widgets.LoadDesign()
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	t.Run("Storage", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", `C:\Users\Demo\.config`)
		setup := newDesktop()
		saveUIPreview(t, ui.NewTester(func(c *ui.Context) {
			setup.firstStorageView(c, datadir.State{}, func(string) {})
		}, 600, 510), "first-storage")
		setup.Agents.Data = &connections.AgentCatalog{
			Items: []widgets.Item{{ID: "codex"}, {ID: "claude"}},
			Agents: map[string]connections.AgentInfo{
				"codex":  {ID: "codex", Name: "Codex", Connected: true},
				"claude": {ID: "claude", Name: "Claude Code", Connected: true},
			},
		}
		saveUIPreview(t, ui.NewTester(func(c *ui.Context) {
			setup.uninstallView(c, "初始独立目录")
		}, 660, 420), "uninstall-review")
	})
	// The request list and route detail show the same 17:42 request.
	previewTime := time.Date(2026, time.December, 31, 17, 42, 0, 0, time.Local)
	d := fixtureAt(previewTime)
	d.Options.Lines = true
	d.Books.Data.Items[0].Note = "Claude Code   /   17:02"
	d.Books.Data.Items[1].Note = "Codex   /   昨天"
	book := d.Books.Data.ByID["0"]
	book.Agent, book.Resume = "claude", "claude --resume <id>"
	d.Books.Data.ByID["0"] = book
	d.Books.Data.ByID["1"] = sessions.Session{ID: "1", Agent: "codex", Title: "调整图表刻度"}
	renderAt := func(name string, w, h int, scale float32) {
		t.Log(name)
		view := d.view
		if name == "tray" || name == "tray-pinned" || name == "tray-models" || name == "tray-effort" || name == "tray-directory" {
			view = d.trayView
		}
		img := ui.Render(view, w, h, scale)
		file, err := os.Create(filepath.Join(folder, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, img); err != nil {
			t.Fatal(err)
		}
		file.Close()
	}
	render := func(name string, w, h int) { renderAt(name, w, h, 1) }
	renderNightAt := func(name string, w, h int) {
		widgets.Theme(true)
		defer widgets.Theme(false)
		d.Night = true
		render(name, w, h)
		d.Night = false
	}
	renderNight := func(name string) { renderNightAt(name, defaultWidth, defaultHeight) }
	d.trayToday.Data = d.Page
	render("tray", trayWidth, trayHeight)
	d.trayModels.All()
	render("tray-directory", trayWidth, 270)
	d.trayModels.Select("OpenCode", "model")
	render("tray-models", trayWidth, 465)
	d.trayModels.Select("Codex", "effort")
	render("tray-effort", trayWidth, 357)
	d.trayModels = tray.Switcher{}
	d.TrayPrefs.Picks = []string{provider.QuotaCardID(d.Quotas[1]), provider.QuotaCardID(d.Quotas[0]), provider.QuotaCardID(d.Quotas[3]), provider.QuotaCardID(d.Quotas[2])}
	d.TrayPrefs.Windows = map[string][]string{d.Quotas[0].Provider: {"7d"}}
	d.TrayPrefs.Pace = true
	render("tray-pinned", trayWidth, trayHeight)
	for _, n := range []string{"0", "37", "100"} {
		if err := os.WriteFile(filepath.Join(folder, "tray-number-"+n+".png"), trayNumberIcon(n), 0600); err != nil {
			t.Fatal(err)
		}
	}
	conf := settings.Defaults()
	conf.TrayPace = d.TrayPrefs.Pace
	d.Settings.Data.Fields = preferences.SettingsFields(conf)
	for _, item := range []struct{ name, section, sub string }{
		{"usage", "01-Usage", ""}, {"requests", "02-Requests", ""}, {"agents", "Agents", ""}, {"providers", "03-Providers", ""}, {"groups", "03-Providers", "路由组"}, {"gateway", "Gateway", ""}, {"keys", "Gateway", "网关密钥"}, {"library", "Library", ""}, {"sessions", "Sessions", ""}, {"works", "Artifacts", ""}, {"trace", "02-Requests", "请求路由"}, {"masks", "02-Requests", "脱敏记录"}, {"preferences", "Advanced", "Magpie 设置"},
	} {
		if item.name == "library" {
			d.Section = "Library"
			d.OpenResourceKind("MCP 服务")
			render("library-mcp", minWidth, minHeight)
			d.OpenResourceKind("Claude 插件")
			render("library-claude", defaultWidth, defaultHeight)
			d.OpenResourceKind("Pi 包")
			render("library-pi", minWidth, minHeight)
			renderNight("library-pi-night")
			d.OpenResourceKind("技能")
		}
		d.Section, d.Sub = item.section, item.sub
		if item.name == "agents" {
			d.OpenAgent("Claude Code")
		}
		if item.name == "trace" {
			render("trace", defaultWidth, 820)
			render("trace-wide", 1120, 884)
		} else {
			render(item.name, defaultWidth, defaultHeight)
		}
		if item.name == "agents" || item.name == "providers" {
			renderNight(item.name + "-night")
		}
		if item.name == "providers" || item.name == "agents" || item.name == "gateway" || item.name == "preferences" || item.name == "library" {
			render(item.name+"-wide", 1440, 810)
		}
		if item.name == "preferences" {
			render("settings-general", 1104, 683)
		}
		if item.name == "providers" {
			render("providers-1280", 1280, 720)
		}
		if item.name == "gateway" {
			g := d.Gate.Data
			if info, ok := debug.ReadBuildInfo(); ok {
				for _, dep := range info.Deps {
					if dep.Path == "github.com/yetone/magpie" {
						g.Served.Version = dep.Version
						break
					}
				}
			}
			d.Running = &core.LocalGateway{Server: &gateway.Server{}}
			render("gateway-local", defaultWidth, defaultHeight)
			d.Running = nil
			was := g.Served
			g.Served = gateway.Served{}
			d.GatewayFailure, d.GatewayRetrying = fmt.Sprintf("端口 %d 正由另一个应用使用", settings.DefaultPort), true
			render("gateway-busy", defaultWidth, defaultHeight)
			render("gateway-busy-small", minWidth, minHeight)
			d.GatewayFailure, d.GatewayRetrying = "", false
			g.Served = was
		}
		if item.name == "requests" {
			d.preferTopNav = true
			render("requests-top", defaultWidth, defaultHeight)
			d.preferTopNav = false
			render("requests-client", 887, 593)
			render("requests-660x460", 660, 460)
			d.RequestPeek = true
			render("requests-peek", defaultWidth, defaultHeight)
			render("requests-peek-small", minWidth, minHeight)
			d.RequestPeek = false
		}
		if item.name == "usage" {
			d.preferTopNav = true
			render("usage-top", defaultWidth, defaultHeight)
			d.preferTopNav = false
			render("usage-rail-min", minWidth+railWidth, minHeight)
			render("usage-660x460", 660, 460)
			render("wide", 1440, 960)
			render("short", 892, 476)
			accounts := d.Quotas
			d.Quotas = accounts[:1]
			render("usage-one-account", defaultWidth, defaultHeight)
			d.Quotas = accounts[:2]
			render("usage-two-accounts", defaultWidth, defaultHeight)
			d.Quotas = accounts
		}
		if item.name == "trace" {
			d.RouteFilter = "model"
			render("trace-model", defaultWidth, defaultHeight)
			render("trace-model-small", minWidth, minHeight)
			d.RouteFilter = "error"
			d.TracePaused = true
			render("trace-errors", defaultWidth, 674)
			d.RouteFilter = ""
			d.TracePaused = false
		}
		render(item.name+"-small", minWidth, minHeight)
	}
	d.OpenSettings("托盘")
	render("tray-settings-small", minWidth, minHeight)
	render("tray-settings", defaultWidth, defaultHeight)
	render("tray-settings-wide", 1280, 720)
	conf.QuotaEvery, conf.UsageAlert, conf.BalanceAlert, conf.ResetReminder = 10, 85, 10.5, 12
	d.Settings.Data.Fields = preferences.SettingsFields(conf)
	d.OpenSettings("用量与通知")
	render("alerts", defaultWidth, defaultHeight)
	render("alerts-wide", 1280, 720)
	conf.Theme, conf.Contrast = "dark", settings.ContrastMore
	d.Settings.Data.Fields = preferences.SettingsFields(conf)
	d.OpenSettings("通用")
	widgets.ApplyAppearance(true, true, "", "")
	render("preferences-night", defaultWidth, defaultHeight)
	widgets.Theme(false)
	conf.Theme, conf.Contrast = "system", ""
	d.Settings.Data.Fields = preferences.SettingsFields(conf)
	for _, item := range []struct{ name, group string }{
		{"network", "网络与共享"}, {"privacy", "隐私与安全"}, {"diagnostics", "运行诊断"},
		{"settings-models", "模型与路由"}, {"backup", "备份与恢复"},
	} {
		d.OpenSettings(item.group)
		render(item.name, defaultWidth, defaultHeight)
		render(item.name+"-small", minWidth, minHeight)
	}
	d.FindSetting("通用", "窗口")
	render("settings-search", defaultWidth, defaultHeight)
	conf.Redact, conf.RedactPersonal = true, true
	conf.RedactWords = []string{"Project Delta"}
	d.Settings.Data.Fields = preferences.SettingsFields(conf)
	d.Visit("02-Requests", "脱敏规则")
	render("mask-rules", defaultWidth, defaultHeight)
	render("mask-rules-small", minWidth, minHeight)
	render("mask-rules-wide", 1130, 650)
	renderNight("mask-rules-night")
	d.Visit("02-Requests", "测试脱敏")
	render("mask-test", defaultWidth, defaultHeight)
	render("mask-test-small", minWidth, minHeight)
	d.Section, d.Sub = "Sessions", ""
	d.BookSelection = map[string]bool{"0": true, "1": true}
	render("session-selected", defaultWidth, defaultHeight)
	render("session-selected-small", minWidth, minHeight)
	d.BookSelection = nil
	d.Sub = "回收站"
	d.Trash.Data = &[]sessions.Trashed{
		{Key: "codex/demo1", Agent: "codex", Title: "测试窗口自适应布局", Cwd: "C:/work/Relayouter", Deleted: time.Now().Add(-time.Hour), Size: 543221},
		{Key: "claude/demo2", Agent: "claude", Title: "比较每日统计", Cwd: "C:/work/Relayouter", Deleted: time.Now().Add(-48 * time.Hour), Size: 1764331},
	}
	render("session-trash", defaultWidth, defaultHeight)
	render("session-trash-small", minWidth, minHeight)
	d.Sub = ""
	d.PromptSheet(d.CodexMoveSheet([]history.CodexChange{{ID: "0", Title: "测试窗口自适应布局", From: "custom", To: "magpie"}, {ID: "1", Title: "比较每日统计", From: "openai", To: "magpie"}}, false))
	render("session-move", defaultWidth, defaultHeight)
	d.PromptSheet(nil)
	d.Phrase = "用量"
	d.BookHits.Data = &history.SessionHits{
		Phrase: d.Phrase, Status: "正文匹配 1 个会话",
		Matches: map[string]sessions.Hit{"0": {Role: "user", Match: "用量", After: "页首次打开时"}},
	}
	d.Reader.Data.Parts = append(d.Reader.Data.Parts, sessions.Part{Kind: "tool_result", Role: "tool", Name: "读取统计", Text: "今日用量已更新"})
	d.Reader.Data.Turns, d.Reader.Data.TurnsBefore = 1253, 319
	render("session-search", defaultWidth, defaultHeight)
	render("session-search-small", minWidth, minHeight)
	d.ReaderList.StepMatch(-1)
	render("session-tool", defaultWidth, defaultHeight)
	d.BookHits.Data = &history.SessionHits{Phrase: d.Phrase, Status: "正文匹配 2 个会话", Matches: map[string]sessions.Hit{
		"0": {Role: "user", Match: "用量", After: "页首次打开时"},
		"1": {Role: "assistant", Match: "用量", After: "图表与费用刻度"},
	}}
	d.OpenReaderSearch()
	ui.NewTester(d.view, defaultWidth, defaultHeight).Type("用量")
	render("session-find", defaultWidth, defaultHeight)
	render("session-find-small", minWidth, minHeight)
	d.ResetBookNavigation()
	d.Section, d.Sub = "03-Providers", ""
	group := d.Providers.Data.Groups["group-1"]
	group.Rules = []provider.Rule{{Use: group.Members[1], Images: true}}
	d.EditRule(group, group.Members, 0)
	render("edit-rule", defaultWidth, defaultHeight)
	d.Dialog = nil
	d.EditGroup("")
	render("edit-group", defaultWidth, defaultHeight)
	d.Dialog = nil
	d.ProviderTab = "可用模型"
	// Keep the current model on Codex and show both clients for the other rows.
	openCode := d.Agents.Data.Agents["OpenCode"]
	var shared []agentpkg.Option
	for _, model := range d.Providers.Data.Sources["openai"].Models[1:] {
		ref := "openai/" + model.ID
		shared = append(shared, agentpkg.Option{Ref: ref, Value: ref})
	}
	d.Agents.Data.AddTargets(openCode.ID, openCode.Fields[0], shared)
	modelPreview := ui.NewTester(d.view, 840, defaultHeight)
	clickOn(t, modelPreview, "设为主模型 "+shared[0].Ref)
	saveUIPreview(t, modelPreview, "models")
	render("models-small", minWidth, minHeight)
	cat := d.Providers.Data
	originalProvider := cat.Sources["openai"]
	long := originalProvider
	long.Name = "华东研发团队的多模型推理服务"
	long.Host = "inference.shanghai.production.example.com"
	long.Keys = slices.Clone(originalProvider.Keys)
	long.Keys[0].Name = "华东项目生产环境服务端主密钥"
	long.Keys[1].Name = "BackupForDevelopmentAndIntegrationTests"
	long.Models = slices.Clone(originalProvider.Models)
	longID := "enterpriseinferencepreviewexperimental20261230extendedcontext"
	long.Models[0] = widgets.Item{ID: longID, Name: longID, Note: "400K 上下文"}
	long.AllModels = long.Models
	long.Allowed = map[string]bool{longID: true}
	cat.Items[0].Name, cat.Sources[originalProvider.ID] = long.Name, long
	render("models-long-small", minWidth, minHeight)
	d.ProviderTab = ""
	render("providers-long-small", minWidth, minHeight)
	cat.Items[0].Name, cat.Sources[originalProvider.ID] = originalProvider.Name, originalProvider
	d.AddProvider()
	render("edit-provider", defaultWidth, defaultHeight)
	d.Dialog = nil
	d.AddProviderPreset("openai")
	render("provider-openai", defaultWidth, defaultHeight)
	d.PromptSheet(nil)
	d.openCommands()
	render("palette", defaultWidth, defaultHeight)
	d.find = "会话"
	render("palette-search", defaultWidth, defaultHeight)
	d.find = "openai/" + originalProvider.Models[0].ID
	render("palette-models", minWidth, minHeight)
	d.scope, d.find = "资源", "技能 代码"
	render("palette-resource", defaultWidth, defaultHeight)
	d.scope, d.find = "", "OpenAI 代理"
	render("palette-provider", defaultWidth, defaultHeight)
	d.commands = false
	d.Section = "01-Usage"
	for _, v := range []widgets.NamedValue{{Value: "概览", Name: "usage"}, {Value: "额度", Name: "quota"}, {Value: "会话", Name: "activity"}, {Value: "上下文", Name: "context"}} {
		d.Tab = v.Value
		if v.Name == "usage" {
			renderAt("usage-150", defaultWidth, defaultHeight, 1.5)
		}
		if v.Name == "quota" {
			renderNight("quota-night")
			render(v.Name, 960, 820)
		} else {
			render(v.Name, defaultWidth, defaultHeight)
		}
		render(v.Name+"-client", 887, 593)
		render(v.Name+"-small", minWidth, minHeight)
		render(v.Name+"-wide", 1350, 910)
	}
	d.Tab = "会话"
	original := d.Activity.Data.Filter
	d.Activity.Data.Filter = sessionstats.ActivityFilter{Days: 30, Agent: "claude", Model: previewProviders[1].models[0].ID, Place: "Relayouter 桌面客户端", Label: "开发与性能调优"}
	render("activity-filtered", defaultWidth, defaultHeight)
	render("activity-filtered-small", minWidth, minHeight)
	d.ActivityFilter, d.Activity.Data.Filter = original, original
	d.Tab = "概览"
	clickOn(t, ui.NewTester(d.view, defaultWidth, defaultHeight), "概览账号额度")
	render("overview-allowances", defaultWidth, defaultHeight)
	d.Options.ExpandQuota = false
	d.OverviewScroll.Y = 0
	d.Options.QuotaTable = true
	small := ui.NewTester(d.view, minWidth, minHeight)
	small.Scroll(minWidth/2, minHeight/2, 0, 240)
	clickOn(t, small, "概览账号额度")
	render("overview-allowances-small", minWidth, minHeight)
	d.OverviewScroll.Y = 0
	d.Options.ExpandQuota, d.Options.QuotaTable = false, false
	d.OverviewJump = "最近请求"
	ui.NewTester(d.view, defaultWidth, defaultHeight).Frame()
	render("overview-recent", defaultWidth, defaultHeight)
	d.OverviewJump = "Agent"
	ui.NewTester(d.view, defaultWidth, defaultHeight).Frame()
	render("overview-groups", defaultWidth, defaultHeight)
	render("overview-groups-small", minWidth, minHeight)
	d.OverviewScroll.Y = 0
	d.TokenDetailsOpen = true
	render("overview-tokens", 887, 593)
	render("overview-tokens-small", minWidth, minHeight)
	d.TokenDetailsOpen = false
	d.Options.ShareKind, d.Options.ShareMetric = "供应商", "费用"
	render("overview-providers", defaultWidth, defaultHeight)
	d.Options.ShareKind, d.Options.ShareMetric = "", ""
	d.Options.Lines = false
	render("overview-stack", defaultWidth, defaultHeight)
	d.Options.WithCache = true
	render("overview-cache", defaultWidth, defaultHeight)
	d.Options.WithCache = false
	d.Options.Lines = true
	d.Tab = "额度"
	q := d.Quotas[0]
	d.SelectCurve(allowance.CardID(q), "5 小时")
	render("quota-single", defaultWidth, defaultHeight)
	d.ZoomCurve = allowance.CardID(q)
	d.QuotaScroll.Y = 245
	render("quota-zoom", defaultWidth, defaultHeight)
	d.QuotaScroll.Y = 0
	d.ZoomCurve = ""
	d.SelectCurve(allowance.CardID(q), "5 小时")
	d.PickCycle(allowance.CardID(q), d.QuotaPlot(q, time.Now()), 1)
	render("quota-past", 887, 593)
	d.CardCycle = nil
	d.Options.QuotaTable = true
	render("table", defaultWidth, defaultHeight)
	d.ToggleTableCard(allowance.CardID(q))
	d.SelectCurve(allowance.CardID(q), "5 小时")
	render("table-open", defaultWidth, defaultHeight)
	render("table-open-small", minWidth, minHeight)
	d.ToggleTableCard(allowance.CardID(q))
	d.SelectCurve(allowance.CardID(q), "5 小时")
	multi := d.Quotas[0]
	multi.User = "long.example@a-very-long-account-name.example"
	multi.Windows = append([]provider.QuotaWindow{}, multi.Windows...)
	multi.Windows[0].Used = 75
	other := multi.Windows[0]
	other.Pool = "Codex"
	other.Used = 46
	multi.Windows = append(multi.Windows, other)
	d.Quotas = append(d.Quotas, multi)
	multi.User, multi.Off = "paused@example.com", true
	d.Quotas = append(d.Quotas, multi)
	d.Options.TableOpen = map[string]bool{"openai": true}
	render("table-multi", 887, 593)
	d.Options.QuotaTable = false
	render("quota-pools", defaultWidth, defaultHeight)
	render("quota-pools-tall", 887, 874)
	render("quota-pools-small", minWidth, minHeight)
	d.FoldAllQuotas()
	render("quota-folded", defaultWidth, defaultHeight)
	d.FoldAllQuotas()
	d.Options.QuotaTable = true
	now := time.Now()
	raw := []provider.SubscriptionQuota{
		{Provider: "openrouter", Name: "OpenRouter", User: "studio", Alias: "工作室", Named: true, Balance: "$1,062.50", SharedBalance: "one", ReadAt: &now},
		{Provider: "openrouter", Name: "OpenRouter", User: "studio-2", Alias: "工作室 2", Named: true, Balance: "$1,062.50", SharedBalance: "one", ReadAt: &now},
		{Provider: "openrouter", Name: "OpenRouter", User: "test", Alias: "测试环境", Named: true, Balance: "$21.51", ReadAt: &now},
		{Provider: "deepseek", Name: "DeepSeek", User: "personal", Alias: "个人", Named: true, Balance: "¥38.26", ReadAt: &now},
		{Provider: "deepseek", Name: "DeepSeek", From: "办公室", User: "remote", Alias: "共享", Named: true, Balance: "$18.12", ReadAt: &now},
	}
	d.Quotas = raw
	d.QuotaDisplay = allowance.PrepareQuotaCards(raw)
	render("table-balances", defaultWidth, defaultHeight)
	render("table-balances-small", minWidth, minHeight)
	d.Quotas = append([]provider.SubscriptionQuota{q}, raw...)
	d.QuotaDisplay = allowance.PrepareQuotaCards(d.Quotas)
	render("table-mixed", 887, 593)
	d.QuotaDisplay = allowance.QuotaPresentation{}
	d.Quotas = nil
	d.Budgets.Data = &[]quota.SpendCap{
		{ID: "spend:studio|budget|month", Provider: "studio", Name: "Studio", SpendCap: provider.SpendCap{USD: 120, Period: "month"}, Spent: 68.4},
		{ID: "spend:lab|key|a", Provider: "lab", Name: "Lab", Key: "测试", SpendCap: provider.SpendCap{USD: 40, Period: "day"}, Spent: 24.12},
	}
	render("budgets", defaultWidth, defaultHeight)
	d = mixedQuotaFixture()
	render("quota-mixed", 1004, 618)
	d = fixtureAt(previewTime)
	d.Options.QuotaTable = false
	d.Tab = "会话"
	d.Options.SessionChart = "日历"
	render("activity-calendar", defaultWidth, defaultHeight)
	d.Options.SessionChart = ""
	d.SessionScroll.Y = 100000
	render("activity-recent", defaultWidth, defaultHeight)
	d.SessionScroll.Y = 0
	d.ActivityListMode = true
	render("activity-list", defaultWidth, defaultHeight)
	render("activity-list-small", minWidth, minHeight)
	d.RecentKey = d.Activity.Data.List.Sessions[0].Key()
	d.RecentSource = d.Activity.Data.List
	d.RecentWork.Data = &sessions.Work{Requests: 24, ToolCalls: 15}
	d.SessionRows.ScrollTo(1, ui.Start)
	render("activity-detail", defaultWidth, defaultHeight)
	d.CloseRecentDetail()
	d.ActivityListMode = false
	d.ToggleTopSession(d.Activity.Data, d.Activity.Data.List.Sessions[0].Key())
	d.ActivityJump = "用量最高的会话"
	ui.NewTester(d.view, defaultWidth, defaultHeight).Frame()
	render("activity-top", defaultWidth, defaultHeight)
	d.CloseTopSession()
	d.ActivityJump = "工具使用"
	ui.NewTester(d.view, defaultWidth, defaultHeight).Frame()
	render("activity-tools", defaultWidth, defaultHeight)
	d.ActivityJump = "技能使用"
	ui.NewTester(d.view, defaultWidth, defaultHeight).Frame()
	render("activity-skills", defaultWidth, defaultHeight)
	d.Tab = "上下文"
	selected := &d.ContextReport.Data.Sessions[0]
	d.Focus = selected.Target()
	d.ContextDetail.Data = &inspector.ContextDetail{Series: selected, RequestPrompt: selected.LatestPrompt()}
	render("prompt", defaultWidth, defaultHeight)
	render("prompt-small", minWidth, minHeight)
	render("prompt-wide", 1220, 860)
	d.Options.ContextMap = true
	render("prompt-map", 887, 593)
	d.DetailScroll.Y = 526
	render("prompt-items", defaultWidth, defaultHeight)
	reader := previewReader(d)
	d.PromptSheet(reader.Sheet(&d.Inspector))
	render("prompt-reader", defaultWidth, defaultHeight)
	render("prompt-reader-small", minWidth, minHeight)
	reader.Reply = true
	render("prompt-reply", defaultWidth, defaultHeight)
	d.PromptSheet(nil)
	d.Options.ContextMap = false
	d.ResetContextFocus()
	d.Focus = selected.Target()
	d.Focus.CacheView = true
	d.ContextInputs.Data = previewCache(d)
	render("context-cache", defaultWidth, defaultHeight)
	render("context-cache-small", minWidth, minHeight)
	render("context-cache-wide", 1070, 870)
	d.ResetContextFocus()
	d.ContextJump = "会话窗口"
	ui.NewTester(d.view, defaultWidth, defaultHeight).Frame()
	render("context-list", defaultWidth, defaultHeight)
	render("context-list-small", minWidth, minHeight)
	render("context-list-wide", 1220, 860)
	d.OpenRoute(stats.Request{Route: selected.LatestID, At: selected.Last})
	k := inspector.RouteKey(selected.LatestID)
	d.Trace.Data = &inspector.TraceView{Rows: map[string]*inspector.TraceRow{k: {At: selected.Last, ID: selected.LatestID, Model: selected.Model, Provider: "OpenAI", Origin: "Codex", Millis: 3410, Ttft: 850, Status: "HTTP 200"}}, Prompt: selected.LatestPrompt()}
	render("context-route", defaultWidth, defaultHeight)
	render("context-route-small", minWidth, minHeight)
	d.Back(false)
	d.ExpandedAdvice = "codex/compact/"
	d.ContextScroll.Y = 0
	render("context-advice", defaultWidth, defaultHeight)
	d.ExpandedAdvice = ""
	d.ExpandedProfile = "codex"
	d.ContextScroll.Y = 186
	render("context-profile", defaultWidth, defaultHeight)
	d.Section = "02-Requests"
	originalRows, originalSelection, originalTotal := d.Page.Rows, d.Page.Selection, d.Page.Total
	d.Page.Rows = nil
	d.Page.Selection = stats.KeyUse{}
	for _, r := range originalRows {
		if r.Model == d.Page.Models[0].ID || r.Model == d.Page.Models[2].ID {
			d.Page.Rows = append(d.Page.Rows, r)
			d.Page.Selection.Tokens += r.Input + r.Output + r.Read + r.Write
			d.Page.Selection.Cost += r.Cost
		}
	}
	d.Page.Total = len(d.Page.Rows)
	d.Page.Selection.Calls = d.Page.Total
	d.Query.Model = d.Page.Models[0].ID + usage.PickSep + d.Page.Models[2].ID
	d.Page.Query = d.Query
	d.Picker = widgets.UsagePicker{Key: "全部模型", Open: true}
	render("request-picks", 887, 593)
	d.Picker.Open = false
	render("request-filtered-small", minWidth, minHeight)
	fixtureRequestChart(d, true)
	render("request-heat", defaultWidth, defaultHeight)
	day := d.Plot.Data.Bins[109]
	d.Query.Pick = day.Span
	filtered, filteredSelection := d.Page.Rows, d.Page.Selection
	d.Page.Rows = nil
	for i := 0; i < min(day.Calls, stats.PageSize); i++ {
		row := filtered[i%len(filtered)]
		row.At = day.At.Add(18*time.Hour - time.Duration(i)*time.Minute)
		row.Input, row.Read, row.Output, row.Cost = 1000, 522, 410, .041
		d.Page.Rows = append(d.Page.Rows, row)
	}
	d.Page.Total, d.Page.Selection = day.Calls, day.KeyUse
	d.Page.Query = d.Query
	render("request-pick", defaultWidth, defaultHeight)
	render("request-pick-small", minWidth, minHeight)
	d.Options.PinnedRanges = []string{"week", "yesterday", "month", "lastmonth", "90d"}
	render("request-pick-short", 887, 466)
	d.Options.PinnedRanges = nil
	d.Query.Pick = stats.Span{}
	d.Page.Rows, d.Page.Total, d.Page.Selection = filtered, len(filtered), filteredSelection
	d.Page.Query = d.Query
	fixtureRequestChart(d, false)
	render("request-trend", defaultWidth, defaultHeight)
	d.Options.TrendMetric = "输出速度"
	d.Options.TrendLines = true
	render("request-speed", defaultWidth, defaultHeight)
	render("request-speed-small", minWidth, minHeight)
	d.Options.TrendMetric, d.Options.TrendLines = "", false
	d.Options.RequestChart = ""
	d.Query.Model = ""
	d.Page.Rows, d.Page.Total, d.Page.Selection = originalRows, originalTotal, originalSelection
	d.Page.Query = d.Query
	d.Inspected = &d.Page.Rows[0]
	render("inspect", defaultWidth, defaultHeight)
	d.Section = "01-Usage"
	d.Inspected = nil
	d.Tab = "概览"
	d.Options.PinnedRanges = []string{"yesterday", "week", "month", "lastmonth", "90d"}
	render("pinned", defaultWidth, defaultHeight)
	render("pinned-small", minWidth, minHeight)
	d.Options.PinnedRanges = nil
	d.openRange()
	render("periods", defaultWidth, defaultHeight)
	render("periods-small", minWidth, minHeight)
	rate := &catalog.Price{Input: 3, Output: 15, CacheRead: .3, CacheWrite: 3.75, CacheWrite1h: 6}
	d.Dialog = d.PriceEditor("studio-lab", ledger.ModelPricing{}, []ledger.PriceReference{{Model: "studio-text", Price: rate}})
	render("prices", defaultWidth, defaultHeight)
	d.Dialog = nil
	d.Options.Lines = true
	render("compare", defaultWidth, defaultHeight)
	render("compare-wide", 1370, 925)
	d.TrendMetric = "输出速度"
	render("overview-speed", defaultWidth, defaultHeight)
	d.TrendMetric = ""
	d.Options.Lines = false
	renderNight("night")

	d = fixture()
	d.Options.WithCache = true
	render("usage-sidebar-cache", minWidth+railWidth, defaultHeight)
	d.Section = "02-Requests"
	d.Page = &stats.Page{Query: d.Query}
	render("requests-empty", minWidth, minHeight)
	d.Section = "Sessions"
	d.Books.Data = &history.Conversations{}
	render("sessions-empty", defaultWidth, defaultHeight)
	d.Section = "03-Providers"
	d.Providers.Data = &connections.ProviderCatalog{}
	render("providers-empty", defaultWidth, defaultHeight)
	d.Section = "Agents"
	d.Agents.Data = &connections.AgentCatalog{}
	render("agents-empty", minWidth, minHeight)
	d.Section = "01-Usage"
	d.Quotas, d.Budgets.Data = nil, nil
	render("usage-empty", minWidth, minHeight)
	d.NoProviders = true
	render("first-connection", minWidth, minHeight)
	d.NoProviders = false
	d.Section = "Artifacts"
	d.Works.Data = &resources.ArtCollection{}
	renderNight("works-empty-night")
	d.Section = "Gateway"
	d.Gate.Data.Served = gateway.Served{}
	render("gateway-stopped", minWidth, minHeight)

	d = overviewFixture()
	const overviewWidth, overviewHeight = 1104, 704
	render("overview-light", overviewWidth, overviewHeight)
	renderNightAt("overview-dark", overviewWidth, overviewHeight)
}

func fixtureRequestChart(d *desktop, heat bool) {
	d.Options.RequestChart = "趋势"
	now := d.Page.Updated.In(usage.Zone(""))
	d.PlotSpec = d.Page.PlotSpec(heat, 0, now)
	if heat {
		d.Options.RequestChart = "热力图"
	} else {
		d.PlotSpec.Split = d.TrendDimension()
	}
	plot := &stats.RequestPlot{Spec: d.PlotSpec, FirstYear: now.Year() - 1, Unit: "hour"}
	d.Plot.Data = plot
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	end := start.AddDate(0, 0, 1)
	if heat {
		start = time.Unix(0, d.PlotSpec.Bounds.From).In(now.Location())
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
	for i, m := range d.Page.Models {
		if d.Query.Model != "" && !strings.Contains(d.Query.Model, m.ID) {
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
