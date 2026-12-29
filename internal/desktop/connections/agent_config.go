package connections

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (a AgentInfo) checkedConnection() (*agent.Agent, error) {
	live, err := a.liveAgent()
	if err != nil {
		return nil, err
	}
	if live.Wired() != a.Connected {
		return nil, core.ErrChanged
	}
	values := live.Values()
	for _, field := range a.Fields {
		if v, ok := values[field.ID]; !ok || v != field.Note {
			return nil, core.ErrChanged
		}
	}
	return live, nil
}

func (d *Manager) agentConfig(c *ui.Context, a AgentInfo) {
	busy := d.Saving || d.Agents.Busy
	widgets.Row(c, 43).Gap(6).Children(func() {
		widgets.Flex(widgets.Label(c, "本机配置", 14, widgets.Ink)).FontWeight(650)
		if a.Connected {
			widgets.Button(c, "重新应用", false, func() {
				d.Host.Confirm("重新应用 · "+a.Name, "按 Magpie 的接入记录重新写入网关和模型配置。", "重新应用", func() error {
					live, err := a.checkedConnection()
					if err != nil {
						return err
					}
					return live.Reapply()
				})
			}).Disabled(busy)
			widgets.Button(c, "预览断开与恢复", false, func() { d.wireAgent(a) }).Disabled(busy)
		}
	})
	if a.path != "" {
		ui.Text(c, a.path).FillWidth().FontSize(13).TextColor(widgets.Body).Selectable().MarginBottom(8)
	}
	widgets.Rule(c)
	widgets.KeyValue(c, "接入状态", a.status())
	widgets.KeyValue(c, "配置路由", a.configuredRoute())
	for _, field := range a.Fields {
		value := widgets.NameOf(a.Choices[field.ID], field.Note)
		widgets.KeyValue(c, field.Name, widgets.Fallback(value, "默认"))
	}
}

func (d *Manager) wireAgent(a AgentInfo) {
	if !a.Connected {
		d.Host.Confirm("接入网关   /   "+a.Name, "将 "+a.Name+" 的本机配置接入 Magpie 网关。请在保存后重新打开对应的 Agent。", "接入网关", func() error {
			live, err := a.checkedConnection()
			if err != nil {
				return err
			}
			return live.Connect()
		})
		return
	}
	title := "断开接入   /   " + a.Name
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		live, err := a.checkedConnection()
		if err != nil {
			return nil, err
		}
		preview, err := readAgentRestore(live)
		if err != nil {
			return nil, err
		}
		return &core.Sheet{Title: title, Submit: "断开接入", Body: preview.view, Apply: func(ctx context.Context) (string, error) {
			current, err := a.checkedConnection()
			if err != nil {
				return "", err
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			return "", preview.disconnect(current)
		}}, ctx.Err()
	})
}

type agentRestore struct {
	name, path, revision string
	files                []widgets.Item
	related              []string
	settings             int
	unavailable          bool
}

func relatedAgents(a *agent.Agent) []string {
	var names []string
	for _, linked := range agent.Along(a, agent.RanBy(agent.All())) {
		names = append(names, linked.Name)
	}
	return names
}

func readAgentRestore(a *agent.Agent) (*agentRestore, error) {
	p := &agentRestore{name: a.Name, path: a.Path, related: relatedAgents(a)}
	var files []agent.FileChange
	if a.Native != nil {
		plan, err := a.Native.Disconnect()
		if err != nil {
			return nil, err
		}
		files, p.revision, p.settings = plan.Preview(), plan.Revision(a.ID), len(plan.Settings)
	} else {
		// RunHelper dispatches Magpie's DryRunArg before the window lock.
		exe, err := os.Executable()
		if err == nil {
			files, err = agent.DisconnectPreview(a, exe)
		}
		p.unavailable = err != nil
	}
	for _, f := range files {
		p.files = append(p.files, widgets.Item{Name: f.Path, Note: restoreSummary(f)})
	}
	return p, nil
}

func (p *agentRestore) disconnect(live *agent.Agent) error {
	if (live.Native != nil) != (p.revision != "") || !slices.Equal(relatedAgents(live), p.related) {
		return core.ErrChanged
	}
	if live.Native == nil {
		return live.Leave()
	}
	// Leave builds its own plan. Validate exactly that plan at execution
	// time, keeping Magpie's normal Rewired and Left callbacks.
	checked, native := *live, *live.Native
	native.Execute = func(plan *agent.DisconnectPlan) error {
		if plan.Revision(live.ID) != p.revision {
			return core.ErrChanged
		}
		if err := plan.CheckFiles(); err != nil {
			return err
		}
		return live.Native.Execute(plan)
	}
	checked.Native = &native
	return checked.Leave()
}

// A diff may include whole JSON lines or command arguments. Expose only
// setting names and operation counts, never a raw before/after credential.
var agentConfigKey = regexp.MustCompile(`^\s*(?:export\s+)?["']?([a-zA-Z_][a-zA-Z_0-9.-]{0,62})["']?\s*[:=]`)

func restoreSummary(file agent.FileChange) string {
	if file.Removed {
		return "删除文件"
	}
	var keys []string
	changes := map[string]int{}
	for _, line := range file.Lines {
		changes[line.Op]++
		if m := agentConfigKey.FindStringSubmatch(line.Text); m != nil && !slices.Contains(keys, m[1]) && len(keys) < 8 {
			keys = append(keys, m[1])
		}
	}
	var parts []string
	if file.Created {
		parts = append(parts, "恢复文件")
	}
	for _, op := range []struct{ key, title string }{{"~", "改回"}, {"+", "恢复"}, {"-", "移除"}} {
		if n := changes[op.key]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d 行", op.title, n))
		}
	}
	text := strings.Join(parts, " · ")
	if len(keys) > 0 {
		text += "\n" + strings.Join(keys, "、")
	}
	return text
}

func (p *agentRestore) view(c *ui.Context) {
	widgets.Paragraph(c, "确认后将断开 "+p.name+" 的网关接入，按 Magpie 的记录恢复接入前的配置。")
	if len(p.related) != 0 {
		widgets.Paragraph(c, "同时断开 "+strings.Join(p.related, "、"))
	}
	if p.unavailable {
		widgets.Paragraph(c, "此配置无法生成文件差异预览。")
		if p.path != "" {
			widgets.Paragraph(c, filepath.Clean(p.path))
		}
		return
	}
	if p.settings != 0 {
		widgets.KeyValue(c, "运行时设置", fmt.Sprintf("恢复 %d 项", p.settings))
	}
	if len(p.files) == 0 {
		widgets.Paragraph(c, "预览中没有文件变更。")
	}
	for _, file := range p.files {
		widgets.Tip(c, widgets.Label(c, file.Name, 14, widgets.Ink).FontWeight(600), file.Name)
		widgets.Paragraph(c, file.Note)
	}
}
