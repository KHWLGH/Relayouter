package inspector

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/tune"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

type TuneState struct {
	Days    int
	Gateway bool
	Agents  []TuneAgent
}

type TuneAgent struct {
	Agent  string
	Calls  int
	Advice []TuneAdvice
}

type tuneOwn struct {
	Model string
	Value int
}

type tuneAsync struct {
	Percent, Value, Window int
	Setting                agent.TuneSetting
	Held                   []agent.CodexReader
	App                    bool
}

type TuneAdvice struct {
	Knob, Model string
	Setting     agent.TuneSetting
	Compact     *tune.Compaction
	TTL         *tune.TTL
	Own         *tuneOwn
	Apart       []tuneOwn
	Async       *tuneAsync
	Few         bool
}

type tuneChoice struct {
	now, best string
	cost, low float64
}

func (a TuneAdvice) choice() tuneChoice {
	if v := a.Compact; v != nil {
		return tuneChoice{strconv.Itoa(v.Current), strconv.Itoa(v.Best), v.Cost, v.Low}
	}
	if v := a.TTL; v != nil {
		return tuneChoice{v.Current, v.Best, v.Cost, v.Low}
	}
	return tuneChoice{now: a.Setting.Value, best: a.Setting.Value}
}

func (a TuneAdvice) held() bool { return a.Setting.Locked != "" || a.Own != nil }

func tuneLabel(knob string) string {
	switch knob {
	case agent.TuneCompact:
		return "压缩阈值"
	case agent.TuneCache:
		return "主会话缓存"
	case agent.TuneSubCache:
		return "子 Agent 缓存"
	case agent.TuneAsync:
		return "后台压缩"
	}
	return knob
}

func tuneValue(knob, value string) string {
	switch value {
	case "", "0":
		return "默认"
	case "5m":
		return "5 分钟"
	case "1h":
		return "1 小时"
	}
	if knob == agent.TuneAsync {
		return value + "%"
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return value
	}
	return widgets.ShortNum(n)
}

func (d *Inspector) hasTuning() bool {
	r := d.Tuning.Data
	return r != nil && !r.Gateway && len(r.Agents) > 0
}

func (d *Inspector) tuneView(c *ui.Context) {
	if d.Tuning.Issue != "" {
		widgets.LinkRow(c, "重新读取调优建议", d.Tuning.Issue, func() { d.LoadContext(true) })
	}
	report := d.Tuning.Data
	if report == nil {
		if d.Tuning.Busy {
			widgets.Empty(c, "正在回放本机会话…")
		}
		return
	}
	if report.Gateway {
		widgets.Rule(c)
		widgets.Row(c, 66).Gap(18).Children(func() {
			widgets.Heading(c, "调优建议")
			widgets.Label(c, "网关模式下，请在运行 Agent 的电脑上查看和应用建议。", 14, widgets.Body)
		})
		return
	}
	if !d.hasTuning() {
		widgets.Rule(c)
	}
	d.contextSections(c, "调优建议").Children(func() {
		widgets.Heading(c, "为你调优").Tooltip("根据本机会话回放估算加权 Token")
		ui.Spacer(c)
		if r := d.ContextReport.Data; r != nil && len(r.Agents) > 0 && d.hasTuning() {
			widgets.Action(c, "定位 Agent 画像", func() { d.ContextJump = "Agent 画像" }).Height(34).PaddingX(6).Children(func() { widgets.Label(c, "Agent 画像", 14, widgets.Ink) })
			if len(r.Sessions) > 0 {
				d.focusSessionsButton(c)
			}
		}
	})
	if !d.hasTuning() {
		widgets.Empty(c, "当前时段没有足够的本机会话可供分析")
		return
	}
	for _, a := range report.Agents {
		widgets.Row(c, 44).Gap(9).Children(func() {
			widgets.Label(c, widgets.ContextAgentName(a.Agent), 16, widgets.Ink).FontWeight(670)
			widgets.Label(c, widgets.Number(a.Calls)+" 次调用", 13, widgets.Body)
			if len(a.Advice) == 0 {
				ui.Spacer(c)
				widgets.Label(c, "样本不足", 14, widgets.Body)
			}
		})
		for _, ad := range a.Advice {
			d.adviceRow(c, a.Agent, ad)
		}
		ui.Box(c).Height(14)
	}
}

func (d *Inspector) adviceRow(c *ui.Context, id string, a TuneAdvice) {
	key := strings.Join([]string{id, a.Knob, a.Model}, "/")
	open := d.ExpandedAdvice == key
	ch := a.choice()
	applied := a.Setting.Ours && a.Setting.Value == ch.best && a.Own == nil
	caption := tuneLabel(a.Knob)
	if a.Model != "" {
		caption += " · " + a.Model
	}
	note := "当前 " + tuneValue(a.Knob, ch.now)
	switch {
	case a.Setting.Locked != "":
		note += "   ·   " + a.Setting.Locked + " 优先"
	case a.Own != nil:
		note += "   ·   " + a.Own.Model + " 使用独立阈值"
	case a.Few:
		note += "   ·   样本不足"
	case applied:
		note += "   ·   已应用"
	case ch.now == ch.best:
		note += "   ·   已是推荐值"
	case ch.cost > ch.low && ch.cost > 0:
		note += "   ·   预计减少 " + widgets.Pct((ch.cost-ch.low)/ch.cost) + " 加权 Token"
	}
	widgets.Rule(c)
	send := func(path, knob, value string) { d.sendTune(id, path, knob, a.Model, value) }
	widgets.Row(c, 72).Gap(10).Children(func() {
		widgets.Flex(widgets.Action(c, "查看回放 "+key, func() {
			if open {
				d.ExpandedAdvice = ""
			} else {
				d.ExpandedAdvice = key
			}
		})).Height(62).Gap(12).Children(func() {
			if open {
				ui.Icon(c, widgets.DownIcon).Size(15, 15).TextColor(widgets.Body)
			} else {
				widgets.Icon(c, "next", 15, widgets.Body)
			}
			widgets.Flex(ui.Column(c)).Gap(5).Children(func() {
				widgets.Label(c, caption, 15, widgets.Ink).FontWeight(630).Tooltip(caption)
				widgets.Label(c, note, 13, widgets.Body).Tooltip(note)
			})
		})
		if a.Setting.Ours {
			widgets.Button(c, "撤销", false, func() { send("undo", a.Knob, "") }).Disabled(d.Saving)
		}
		if a.Setting.Take || a.Async != nil && a.Async.Setting.Take {
			widgets.Button(c, "交给 Magpie 管理", false, func() { send("takeover", a.Knob, "") }).Disabled(d.Saving)
		}
		if a.held() {
			return
		}
		use := ""
		if ch.best != ch.now && !applied {
			use = ch.best
		}
		if a.Few && a.Knob != agent.TuneCompact && ch.now == "1h" && !a.Setting.Ours {
			use = "5m"
		}
		if use != "" {
			widgets.Button(c, "应用 "+tuneValue(a.Knob, use), true, func() { send("apply", a.Knob, use) }).Disabled(d.Saving).Tooltip("写入 " + widgets.ContextAgentName(id) + " 的配置，下次会话生效")
		}
	})
	if !open {
		return
	}
	ui.Column(c).FillWidth().PaddingX(20).PaddingBottom(13).Background(widgets.Soft).Children(func() {
		if v := a.Compact; v != nil {
			d.tuneReplay(c, id, a, v)
		}
		if v := a.TTL; v != nil {
			widgets.KeyValue(c, "5 分钟 / 1 小时", widgets.ShortNum(int(v.Short))+" / "+widgets.ShortNum(int(v.Hour))+" 加权 Token")
			widgets.KeyValue(c, "请求间隔", "5 分钟内 "+widgets.Pct(v.Facts.Quick)+"    1 小时内 "+widgets.Pct(v.Facts.Pause+v.Facts.Quick))
		}
		if a.Setting.Source != "" {
			src := map[string]string{"long": "长对话设置", "model": "模型设置", "settings": "Agent 设置", "env": "环境变量"}
			widgets.KeyValue(c, "生效来源", widgets.Fallback(src[a.Setting.Source], a.Setting.Source))
		}
		for _, m := range a.Apart {
			widgets.KeyValue(c, m.Model+" 的独立阈值", widgets.Number(m.Value))
		}
		if b := a.Async; b != nil {
			widgets.Rule(c)
			switch {
			case b.Setting.Locked != "":
				widgets.KeyValue(c, "后台压缩", b.Setting.Locked+" 优先")
			case len(b.Held) > 0:
				var readers []string
				for _, v := range b.Held {
					readers = append(readers, v.Kind+" "+v.Version)
				}
				widgets.KeyValue(c, "当前版本暂不支持后台压缩", strings.Join(readers, "、"))
			default:
				val := strconv.Itoa(b.Percent)
				widgets.Row(c, 55).Gap(12).Children(func() {
					widgets.Flex(widgets.Label(c, "后台压缩   "+val+"%   ·   约 "+widgets.ShortNum(b.Value)+" / "+widgets.ShortNum(b.Window), 14, widgets.Ink))
					if b.Setting.Ours {
						widgets.Button(c, "撤销后台压缩", false, func() { send("undo", agent.TuneAsync, "") }).Disabled(d.Saving)
					}
					if !b.Setting.Ours || b.Setting.Value != val {
						widgets.Button(c, "应用后台压缩", false, func() { send("apply", agent.TuneAsync, val) }).Disabled(d.Saving)
					}
				})
				if b.App {
					widgets.Label(c, "Codex 桌面端的实验设置可能覆盖后台压缩。", 13, widgets.Body)
				}
			}
		}
	})
}

func (d *Inspector) tuneReplay(c *ui.Context, id string, a TuneAdvice, v *tune.Compaction) {
	widgets.KeyValue(c, "当前 / 建议", widgets.ShortNum(int(v.Cost))+" / "+widgets.ShortNum(int(v.Low))+" 加权 Token")
	widgets.KeyValue(c, "会话回放", fmt.Sprintf("%s 次调用   ·   %d 次压缩   ·   中位增长 %s", widgets.Number(v.Facts.Calls), v.Facts.Compacts, widgets.ShortNum(v.Facts.Growth)))
	if v.Facts.Took > 0 {
		widgets.KeyValue(c, "当前 / 建议等待时间", widgets.FormatDuration(int64(v.Wait))+" / "+widgets.FormatDuration(int64(v.WaitBest)))
		if v.Cheapest > 0 && v.Cheapest != v.Best {
			widgets.KeyValue(c, "仅按 Token 最少", widgets.ShortNum(v.Cheapest)+"   ·   等待 "+widgets.FormatDuration(int64(v.WaitCheapest)))
		}
	}
	if len(v.Curve) < 2 {
		return
	}
	high, low := v.Curve[0].Cost, v.Curve[0].Cost
	for _, pt := range v.Curve {
		high = max(high, pt.Cost)
		low = min(low, pt.Cost)
	}
	b := ui.Box(c.Key("窗口回放")).FillWidth().Height(90).MarginY(8)
	mx, _, hover := b.PointerPosition()
	n := len(v.Curve)
	ix := max(0, min(n-1, int(mx/max(1, b.Bounds().W)*float32(n))))
	if hover {
		p := v.Curve[ix]
		b.Tooltip(fmt.Sprintf("阈值 %s   ·   %s 加权 Token\n压缩 %d 次   ·   等待 %s", widgets.Number(p.Value), widgets.ShortNum(int(p.Cost)), p.Compacts, widgets.FormatDuration(int64(p.Wait))))
	}
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		step := r.W / float32(n)
		for i, pt := range v.Curve {
			x := r.X + float32(i)*step
			h := 7 + float32((pt.Cost-low)/max(high-low, 1))*(r.H-7)
			col := widgets.Dim
			if pt.Value == v.Best || hover && i == ix {
				col = widgets.Ink
			}
			p.Fill(ui.Rect{X: x, Y: r.Y + r.H - h, W: max(1, step-2), H: h}, col, 1)
		}
	})
	if a.held() {
		return
	}
	widgets.Row(c, 46).Gap(14).Children(func() {
		widgets.Label(c, "其他阈值", 14, widgets.Body)
		choices := make([]widgets.NamedValue, 0, n+1)
		cur := strconv.Itoa(v.Current)
		included := false
		for _, p := range v.Curve {
			if p.Value == v.Current {
				included = true
			}
			choices = append(choices, widgets.NamedValue{Value: strconv.Itoa(p.Value), Name: fmt.Sprintf("%s    ·    %s 加权 Token    ·    压缩 %d 次", widgets.Number(p.Value), widgets.ShortNum(int(p.Cost)), p.Compacts)})
		}
		if !included {
			choices = append(choices, widgets.NamedValue{Value: cur, Name: widgets.Number(v.Current)})
		}
		widgets.Flex(widgets.SelectValue(c, "其他压缩阈值", cur, choices, func(val string) { d.sendTune(id, "apply", a.Knob, a.Model, val) })).Disabled(d.Saving)
	})
}

func (d *Inspector) sendTune(id, path, knob, model, value string) {
	payload := map[string]string{"agent": id, "knob": knob, "model": model, "value": value}
	if path == "takeover" {
		d.Host.PromptSheet(&core.Sheet{
			Title: "交给 Magpie 管理", Submit: "接管压缩设置",
			Body: func(c *ui.Context) {
				widgets.Heading(c, widgets.ContextAgentName(id))
				widgets.Paragraph(c, "Magpie 会接管这个安装实例在 config.toml 中手动设置的压缩阈值和后台压缩选项，保存原值后移除对应的手写项。可在调优建议中撤销并恢复原值。")
			},
			Apply: func(ctx context.Context) (string, error) {
				return "", magpieapi.Local.Call(ctx, "tune/takeover", nil, payload, nil)
			},
			Success: func(string) { d.Tuning.Stale = true; d.Tell("压缩设置已交给 Magpie 管理") },
		})
		return
	}
	msg := "已保存，下次会话生效"
	if path == "undo" {
		msg = "已恢复原设置"
	}
	d.Host.ChangeAfter(msg, func() error {
		return magpieapi.Local.Call(d.Ctx, "tune/"+path, nil, payload, nil)
	}, func() { d.Tuning.Stale = true })
}
