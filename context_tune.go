package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/tune"
)

type tuneState struct {
	Days    int
	Gateway bool
	Agents  []tuneAgent
}
type tuneAgent struct {
	Agent  string
	Calls  int
	Advice []tuneAdvice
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
type tuneAdvice struct {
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

func (a tuneAdvice) choice() tuneChoice {
	if v := a.Compact; v != nil {
		return tuneChoice{strconv.Itoa(v.Current), strconv.Itoa(v.Best), v.Cost, v.Low}
	}
	if v := a.TTL; v != nil {
		return tuneChoice{v.Current, v.Best, v.Cost, v.Low}
	}
	return tuneChoice{now: a.Setting.Value, best: a.Setting.Value}
}
func (a tuneAdvice) held() bool { return a.Setting.Locked != "" || a.Own != nil }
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
	return shortNum(n)
}

func (d *desktop) hasTuning() bool {
	r := d.tuning.data
	return r != nil && !r.Gateway && len(r.Agents) > 0
}

func (d *desktop) tuneView(c *ui.Context) {
	if d.tuning.issue != "" {
		linkRow(c, "重新读取调优建议", d.tuning.issue, func() { d.loadContext(true) })
	}
	report := d.tuning.data
	if report == nil {
		if d.tuning.busy {
			empty(c, "正在回放本机会话…")
		}
		return
	}
	if report.Gateway {
		rule(c)
		row(c, 66).Gap(18).Children(func() {
			heading(c, "调优建议")
			label(c, "网关模式下，请在运行 Agent 的电脑上查看和应用建议。", 14, body)
		})
		return
	}
	if !d.hasTuning() {
		rule(c)
	}
	d.contextSections(c, "调优建议").Children(func() {
		heading(c, "为你调优").Tooltip("根据本机会话回放估算加权 Token")
		ui.Spacer(c)
		if r := d.contextReport.data; r != nil && len(r.Agents) > 0 && d.hasTuning() {
			action(c, "定位 Agent 画像", func() { d.contextJump = "Agent 画像" }).Height(34).PaddingX(6).Children(func() { label(c, "Agent 画像", 14, ink) })
			if len(r.Sessions) > 0 {
				d.focusSessionsButton(c)
			}
		}
	})
	if !d.hasTuning() {
		empty(c, "当前时段没有足够的本机会话可供分析")
		return
	}
	for _, a := range report.Agents {
		row(c, 44).Gap(9).Children(func() {
			label(c, contextAgentName(a.Agent), 16, ink).FontWeight(670)
			label(c, number(a.Calls)+" 次调用", 13, body)
			if len(a.Advice) == 0 {
				ui.Spacer(c)
				label(c, "样本不足", 14, body)
			}
		})
		for _, ad := range a.Advice {
			d.adviceRow(c, a.Agent, ad)
		}
		ui.Box(c).Height(14)
	}
}

func (d *desktop) adviceRow(c *ui.Context, id string, a tuneAdvice) {
	key := strings.Join([]string{id, a.Knob, a.Model}, "/")
	open := d.expandedAdvice == key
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
		note += "   ·   预计减少 " + pct((ch.cost-ch.low)/ch.cost) + " 加权 Token"
	}
	rule(c)
	send := func(path, knob, value string) { d.sendTune(id, path, knob, a.Model, value) }
	row(c, 72).Gap(10).Children(func() {
		flex(action(c, "查看回放 "+key, func() {
			if open {
				d.expandedAdvice = ""
			} else {
				d.expandedAdvice = key
			}
		})).Height(62).Gap(12).Children(func() {
			if open {
				ui.Icon(c, downIcon).Size(15, 15).TextColor(body)
			} else {
				icon(c, "next", 15, body)
			}
			flex(ui.Column(c)).Gap(5).Children(func() {
				label(c, caption, 15, ink).FontWeight(630).Tooltip(caption)
				label(c, note, 13, body).Tooltip(note)
			})
		})
		if a.Setting.Ours {
			button(c, "撤销", false, func() { send("undo", a.Knob, "") }).Disabled(d.saving)
		}
		if a.Setting.Take || a.Async != nil && a.Async.Setting.Take {
			button(c, "交给 Magpie 管理", false, func() { send("takeover", a.Knob, "") }).Disabled(d.saving)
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
			button(c, "应用 "+tuneValue(a.Knob, use), true, func() { send("apply", a.Knob, use) }).Disabled(d.saving).Tooltip("写入 " + contextAgentName(id) + " 的配置，下次会话生效")
		}
	})
	if !open {
		return
	}
	ui.Column(c).FillWidth().PaddingX(20).PaddingBottom(13).Background(soft).Children(func() {
		if v := a.Compact; v != nil {
			d.tuneReplay(c, id, a, v)
		}
		if v := a.TTL; v != nil {
			keyValue(c, "5 分钟 / 1 小时", shortNum(int(v.Short))+" / "+shortNum(int(v.Hour))+" 加权 Token")
			keyValue(c, "请求间隔", "5 分钟内 "+pct(v.Facts.Quick)+"    1 小时内 "+pct(v.Facts.Pause+v.Facts.Quick))
		}
		if a.Setting.Source != "" {
			src := map[string]string{"long": "长对话设置", "model": "模型设置", "settings": "Agent 设置", "env": "环境变量"}
			keyValue(c, "生效来源", fallback(src[a.Setting.Source], a.Setting.Source))
		}
		for _, m := range a.Apart {
			keyValue(c, m.Model+" 的独立阈值", number(m.Value))
		}
		if b := a.Async; b != nil {
			rule(c)
			switch {
			case b.Setting.Locked != "":
				keyValue(c, "后台压缩", b.Setting.Locked+" 优先")
			case len(b.Held) > 0:
				var readers []string
				for _, v := range b.Held {
					readers = append(readers, v.Kind+" "+v.Version)
				}
				keyValue(c, "当前版本暂不支持后台压缩", strings.Join(readers, "、"))
			default:
				val := strconv.Itoa(b.Percent)
				row(c, 55).Gap(12).Children(func() {
					flex(label(c, "后台压缩   "+val+"%   ·   约 "+shortNum(b.Value)+" / "+shortNum(b.Window), 14, ink))
					if b.Setting.Ours {
						button(c, "撤销后台压缩", false, func() { send("undo", agent.TuneAsync, "") }).Disabled(d.saving)
					}
					if !b.Setting.Ours || b.Setting.Value != val {
						button(c, "应用后台压缩", false, func() { send("apply", agent.TuneAsync, val) }).Disabled(d.saving)
					}
				})
				if b.App {
					label(c, "Codex 桌面端的实验设置可能覆盖后台压缩。", 13, body)
				}
			}
		}
	})
}

func (d *desktop) tuneReplay(c *ui.Context, id string, a tuneAdvice, v *tune.Compaction) {
	keyValue(c, "当前 / 建议", shortNum(int(v.Cost))+" / "+shortNum(int(v.Low))+" 加权 Token")
	keyValue(c, "会话回放", fmt.Sprintf("%s 次调用   ·   %d 次压缩   ·   中位增长 %s", number(v.Facts.Calls), v.Facts.Compacts, shortNum(v.Facts.Growth)))
	if v.Facts.Took > 0 {
		keyValue(c, "当前 / 建议等待时间", formatDuration(int64(v.Wait))+" / "+formatDuration(int64(v.WaitBest)))
		if v.Cheapest > 0 && v.Cheapest != v.Best {
			keyValue(c, "仅按 Token 最少", shortNum(v.Cheapest)+"   ·   等待 "+formatDuration(int64(v.WaitCheapest)))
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
		b.Tooltip(fmt.Sprintf("阈值 %s   ·   %s 加权 Token\n压缩 %d 次   ·   等待 %s", number(p.Value), shortNum(int(p.Cost)), p.Compacts, formatDuration(int64(p.Wait))))
	}
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		step := r.W / float32(n)
		for i, pt := range v.Curve {
			x := r.X + float32(i)*step
			h := 7 + float32((pt.Cost-low)/max(high-low, 1))*(r.H-7)
			col := dim
			if pt.Value == v.Best || hover && i == ix {
				col = ink
			}
			p.Fill(ui.Rect{X: x, Y: r.Y + r.H - h, W: max(1, step-2), H: h}, col, 1)
		}
	})
	if a.held() {
		return
	}
	row(c, 46).Gap(14).Children(func() {
		label(c, "其他阈值", 14, body)
		choices := make([]namedValue, 0, n+1)
		cur := strconv.Itoa(v.Current)
		included := false
		for _, p := range v.Curve {
			if p.Value == v.Current {
				included = true
			}
			choices = append(choices, namedValue{strconv.Itoa(p.Value), fmt.Sprintf("%s    ·    %s 加权 Token    ·    压缩 %d 次", number(p.Value), shortNum(int(p.Cost)), p.Compacts)})
		}
		if !included {
			choices = append(choices, namedValue{cur, number(v.Current)})
		}
		flex(selectValue(c, "其他压缩阈值", cur, choices, func(val string) { d.sendTune(id, "apply", a.Knob, a.Model, val) })).Disabled(d.saving)
	})
}

func (d *desktop) sendTune(id, path, knob, model, value string) {
	payload := map[string]string{"agent": id, "knob": knob, "model": model, "value": value}
	if path == "takeover" {
		d.promptSheet(&sheet{
			title: "交给 Magpie 管理", submit: "接管压缩设置",
			body: func(c *ui.Context) {
				heading(c, contextAgentName(id))
				paragraph(c, "Magpie 会接管这个安装实例在 config.toml 中手动设置的压缩阈值和后台压缩选项，保存原值后移除对应的手写项。可在调优建议中撤销并恢复原值。")
			},
			apply: func(ctx context.Context) (string, error) {
				return "", management.Call(ctx, "tune/takeover", nil, payload, nil)
			},
			success: func(string) { d.tuning.stale = true; d.tell("压缩设置已交给 Magpie 管理") },
		})
		return
	}
	msg := "已保存，下次会话生效"
	if path == "undo" {
		msg = "已恢复原设置"
	}
	d.changeAfter(msg, func() error {
		return management.Call(d.ctx, "tune/"+path, nil, payload, nil)
	}, func() { d.tuning.stale = true })
}
