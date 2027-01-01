package connections

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (a AgentInfo) checkedConnection() (*agent.Agent, error) {
	live, err := a.liveAgent()
	if err != nil {
		return nil, err
	}
	if _, err := a.checkedValues(live); err != nil {
		return nil, err
	}
	return live, nil
}

// A model's meaning can depend on any displayed field, including login,
// provider and scope. Rebuild the choices from the same values we checked.
func (a AgentInfo) checkedValues(live *agent.Agent) (map[string]string, error) {
	if live.ID != a.ID || live.Wired() != a.Connected {
		return nil, core.ErrChanged
	}
	values := live.Values()
	for _, field := range a.Fields {
		if v, ok := values[field.ID]; !ok || v != field.Note {
			return nil, core.ErrChanged
		}
	}
	return values, nil
}

func (d *Manager) agentConfig(c *ui.Context, a AgentInfo) {
	busy := d.Saving || d.Agents.Busy
	widgets.Row(c, 43).Gap(6).Children(func() {
		widgets.Flex(widgets.Label(c, "本机配置", 14, widgets.Ink)).FontWeight(650)
		if a.Connected {
			widgets.Button(c, "重新应用", false, func() {
				d.Host.Confirm("重新应用 "+a.Name+" 的配置", "按本机接入记录重新写入网关和模型配置。", "重新应用", func() error {
					live, err := a.checkedConnection()
					if err != nil {
						return err
					}
					return live.Reapply()
				})
			}).Disabled(busy)
		}
	})
	if a.path != "" {
		ui.Text(c, a.path).FillWidth().FontSize(13).TextColor(widgets.Body).Selectable().MarginBottom(8)
	}
	widgets.Rule(c)
	model, option := a.configuredModel()
	if model.ID == "" {
		widgets.KeyValue(c, "配置路由", a.configuredRoute())
	}
	for _, field := range a.Fields {
		value := widgets.Fallback(widgets.NameOf(a.Choices[field.ID], field.Note), "默认")
		var route string
		if field.ID == model.ID {
			route = agentRoute(field.Note, option)
			if option != nil && (agentGroup(option) || agentModelShowsRef(value, option.Ref)) && route != "" {
				value, route = route, ""
			}
		}
		ui.Row(c.Key(field.ID)).FillWidth().PaddingY(8).Gap(10).Children(func() {
			ui.Text(c, i18n.T(field.Name)).MaxWidthPercent(40).FontSize(13).TextColor(widgets.Body)
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				ui.Text(c, value).FillWidth().TextAlign(ui.End).FontSize(14).TextColor(widgets.Ink).Selectable()
				if route != "" && route != value {
					ui.Text(c, route).FillWidth().TextAlign(ui.End).FontSize(12).TextColor(widgets.Body).Selectable()
				}
			})
		})
	}
}

func (d *Manager) wireAgent(a AgentInfo) {
	a.Name = widgets.MagpieCaption(a.Name)
	if !a.Connected {
		d.Host.Confirm("将 "+a.Name+" 接入网关", "将本机配置接入网关。请在保存后重新打开对应的 Agent。", "接入网关", func() error {
			live, err := a.checkedConnection()
			if err != nil {
				return err
			}
			return live.Connect()
		})
		return
	}
	d.previewDisconnect(a, false)
}

func (d *Manager) previewDisconnect(a AgentInfo, requirePreview bool) {
	title := "断开接入（" + a.Name + "）"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		live, err := a.checkedConnection()
		if requirePreview && errors.Is(err, core.ErrChanged) {
			return &core.Sheet{Title: title, Submit: "重新检测", SubmitLocal: func() {
				d.Host.PromptSheet(nil)
				d.Host.Reload()
			}, Body: func(c *ui.Context) {
				widgets.Paragraph(c, "本机接入已变化，请重新检测并选择要恢复的 Agent。")
			}}, ctx.Err()
		}
		if err != nil {
			return nil, err
		}
		preview, err := readAgentRestore(live)
		if err != nil {
			return nil, err
		}
		return d.disconnectSheet(title, a, preview, requirePreview), ctx.Err()
	})
}

func (d *Manager) disconnectSheet(title string, a AgentInfo, preview *agentRestore, requirePreview bool) *core.Sheet {
	retry := func() { d.previewDisconnect(a, requirePreview) }
	if requirePreview && (preview.unavailable || len(preview.files) == 0 && preview.settings == 0) {
		return &core.Sheet{Title: title, Submit: "重新预览", SubmitLocal: retry, Body: func(c *ui.Context) {
			widgets.Paragraph(c, "没有可核对的恢复内容。请重试，或在「Agents」中核对本机配置。")
			widgets.RawParagraph(c, a.ID)
		}}
	}
	if preview.unavailable {
		return d.unavailableRestore(title, a, preview)
	}
	sheet := &core.Sheet{Title: title, Submit: "断开接入"}
	sheet.Body = func(c *ui.Context) {
		if requirePreview {
			if sheet.Issue != "" {
				// A failed attempt may have changed some files.
				sheet.Apply = nil
				sheet.Submit, sheet.SubmitLocal = "重新预览", retry
			}
			widgets.RawParagraph(c, a.ID)
		} else if sheet.Issue != "" {
			widgets.Button(c, "重新预览", false, retry)
		}
		preview.view(c)
	}
	sheet.Apply = func(ctx context.Context) (string, error) {
		current, err := a.checkedConnection()
		if err != nil {
			return "", err
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		err = preview.disconnect(current)
		if errors.Is(err, core.ErrChanged) {
			return "", errors.New("断开内容已变化，请重新预览后再确认")
		}
		return "", err
	}
	if requirePreview {
		sheet.Success = func(string) { d.Tell("已断开 " + a.Name + "，请重新打开该客户端") }
	}
	return sheet
}

// Some installations (including WSL) cannot run a file preview. Retrying
// is the primary action. Leaving without a preview needs its own confirmation.
func (d *Manager) unavailableRestore(title string, a AgentInfo, preview *agentRestore) *core.Sheet {
	leave := func() error {
		live, err := a.checkedConnection()
		if err != nil {
			return err
		}
		if !preview.sameAgent(live) || !slices.Equal(relatedAgents(live), preview.related) {
			return core.ErrChanged
		}
		return live.Leave()
	}
	return &core.Sheet{Title: title, Submit: "重新预览", SubmitLocal: func() { d.wireAgent(a) }, Body: func(c *ui.Context) {
		preview.view(c)
		widgets.Button(c, "无预览断开…", false, func() {
			d.Host.Confirm("无预览断开 "+a.Name, "无法核对文件差异。确认按本机接入记录恢复配置并断开接入？", "确认无预览断开", leave)
		}).MarginTop(12)
	}}
}

type agentRestore struct {
	id, name, path, revision string
	files, related           []widgets.Item
	settings                 int
	unavailable              bool
	readDiff                 func(*agent.Agent) ([]agent.FileChange, error)
}

func relatedAgents(a *agent.Agent) []widgets.Item {
	var related []widgets.Item
	for _, linked := range agent.Along(a, agent.RanBy(agent.All())) {
		related = append(related, widgets.Item{ID: linked.ID, Name: linked.Name})
	}
	return related
}

func readAgentRestore(a *agent.Agent) (*agentRestore, error) {
	return newAgentRestore(a, func(live *agent.Agent) ([]agent.FileChange, error) {
		// RunHelper dispatches Magpie's DryRunArg before the window lock.
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		return agent.DisconnectPreview(live, exe)
	})
}

func newAgentRestore(a *agent.Agent, readDiff func(*agent.Agent) ([]agent.FileChange, error)) (*agentRestore, error) {
	p := &agentRestore{id: a.ID, name: a.Name, path: a.Path, related: relatedAgents(a)}
	var files []agent.FileChange
	if a.Native != nil {
		plan, err := a.Native.Disconnect()
		if err != nil {
			return nil, err
		}
		files, p.revision, p.settings = plan.Preview(), plan.Revision(a.ID), len(plan.Settings)
	} else {
		p.readDiff = readDiff
		var err error
		files, p.revision, err = p.filePreview(a)
		p.unavailable = err != nil
	}
	for _, f := range files {
		p.files = append(p.files, widgets.Item{Name: f.Path, Note: restoreSummary(f)})
	}
	return p, nil
}

func (p *agentRestore) filePreview(live *agent.Agent) ([]agent.FileChange, string, error) {
	files, err := p.readDiff(live)
	if err != nil {
		return nil, "", err
	}
	hash := sha256.New()
	if err := json.NewEncoder(hash).Encode(files); err != nil {
		return nil, "", err
	}
	// DisconnectPreview masks some lines and lists removals by path only.
	// Its paths are display names for files directly beside live.Path.
	for _, file := range files {
		path := filepath.Join(filepath.Dir(live.Path), filepath.Base(file.Path))
		if file.Created {
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				return nil, "", core.ErrChanged
			}
			continue
		}
		before, err := os.ReadFile(path)
		if err != nil {
			return nil, "", err
		}
		sum := sha256.Sum256(before)
		hash.Write(sum[:])
	}
	return files, hex.EncodeToString(hash.Sum(nil)), nil
}

func (p *agentRestore) sameAgent(live *agent.Agent) bool {
	return live.ID == p.id && live.Path == p.path && (live.Native == nil) == (p.readDiff != nil)
}

// Recheck linked installations after the potentially slow dry run.
func (p *agentRestore) matches(live *agent.Agent, revision string) bool {
	return revision == p.revision && slices.Equal(relatedAgents(live), p.related)
}

func (p *agentRestore) disconnect(live *agent.Agent) error {
	if p.unavailable || !p.sameAgent(live) {
		return core.ErrChanged
	}
	if live.Native == nil {
		_, revision, err := p.filePreview(live)
		if err != nil || !p.matches(live, revision) {
			return core.ErrChanged
		}
		return live.Leave()
	}
	// Leave builds its own plan. Validate exactly that plan at execution
	// time, keeping Magpie's normal Rewired and Left callbacks.
	checked, native := *live, *live.Native
	native.Execute = func(plan *agent.DisconnectPlan) error {
		if !p.matches(live, plan.Revision(live.ID)) {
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
			parts = append(parts, i18n.F("%s %d 行", op.title, n))
		}
	}
	text := strings.Join(parts, "，")
	if len(keys) > 0 {
		text += "\n" + strings.Join(keys, "、")
	}
	return text
}

func (p *agentRestore) view(c *ui.Context) {
	widgets.Paragraph(c, "确认后将断开 "+widgets.MagpieCaption(p.name)+" 的网关接入，按 Magpie 的记录恢复接入前的配置。")
	if len(p.related) != 0 {
		var names []string
		for _, linked := range p.related {
			names = append(names, widgets.MagpieCaption(linked.Name)+"（"+linked.ID+"）")
		}
		widgets.Paragraph(c, "同时断开 "+strings.Join(names, "、"))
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
		widgets.RawTip(c, widgets.RawLabel(c, file.Name, 14, widgets.Ink).FontWeight(600), file.Name)
		widgets.RawParagraph(c, file.Note)
	}
}
