package preferences

import (
	"fmt"
	"reflect"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// A missing directory does not revoke the saved choice. Keep its switch
// reachable until the agent is found again, including for removed plugins.
type sessionPermissions struct {
	reads          *settings.SessionReads
	found, missing []string
}

func sessionPermissionList(reads *settings.SessionReads, found []string) sessionPermissions {
	p := sessionPermissions{reads: reads, found: slices.Clone(found)}
	slices.Sort(p.found)
	p.found = slices.Compact(p.found)
	if reads != nil {
		for id := range reads.Agents {
			if _, ok := slices.BinarySearch(p.found, id); !ok && id != "" {
				p.missing = append(p.missing, id)
			}
		}
		slices.Sort(p.missing)
	}
	return p
}

func (p sessionPermissions) future() bool {
	return p.reads != nil && p.reads.Asked && p.reads.All
}

func (p sessionPermissions) allowed(ids []string) int {
	n := 0
	for _, id := range ids {
		if p.reads.Reads(id) {
			n++
		}
	}
	return n
}

func (p sessionPermissions) summary() string {
	if sessionFilesOff() {
		return "网关模式"
	}
	if n := p.allowed(p.missing); n > 0 {
		return fmt.Sprintf("暂未发现的 Agent 中有 %d 个已授权", n)
	}
	if len(p.found) == 0 {
		return "按 Agent 设置"
	}
	return fmt.Sprintf("已允许 %d / %d", p.allowed(p.found), len(p.found))
}

func (p sessionPermissions) state(id string, missing bool) (note string, pending bool) {
	if p.reads == nil || !p.reads.Asked {
		return "尚未授权", false
	}
	on, named := p.reads.Agents[id]
	if !missing && !p.reads.Reads(id) && !p.reads.Kept[id] {
		// As in Magpie's readsNow, this also includes agents left off the
		// first selection. They need not be newly installed.
		if named {
			return "当前关闭，待确认", true
		}
		return "新发现，当前关闭", true
	}
	switch {
	case !named && p.future():
		return "默认允许", false
	case !named:
		return "默认关闭", false
	case on:
		return "已允许", false
	default:
		return "已关闭", false
	}
}

func sessionFilesOff() bool {
	off := sessions.OwnOff.Load()
	return off != nil && (*off)()
}

// Recheck the permission snapshot separately from unrelated settings.
// Magpie owns the file lock, the "keep off" markers and cache invalidation.
func (p sessionPermissions) check() error {
	s, err := settings.LoadChecked()
	if err != nil {
		return err
	}
	if sessionFilesOff() || !reflect.DeepEqual(s.SessionReads, p.reads) {
		return core.ErrChanged
	}
	return nil
}

func (p sessionPermissions) setAgent(id string, on bool) error {
	if err := p.check(); err != nil {
		return err
	}
	if p.reads != nil && !p.reads.Asked && (p.reads.All || len(p.reads.Agents) != 0) {
		// A partial first-run configuration may carry inactive choices.
		// Making the first decision must not activate unrelated grants.
		all := false
		agents := make(map[string]bool, len(p.reads.Agents)+1)
		for a := range p.reads.Agents {
			agents[a] = false
		}
		agents[id] = on
		return sessions.SetReads(&all, agents)
	}
	return sessions.SetReads(nil, map[string]bool{id: on})
}

func (p sessionPermissions) setFuture(on bool) error {
	// Magpie's "Agents found later" freezes the choices shown in the
	// current list. SetReads(&on, nil) would also flip every implicit row.
	if !slices.Equal(p.found, sessionPermissionList(nil, sessions.Found()).found) {
		return core.ErrChanged
	}
	if err := p.check(); err != nil {
		return err
	}
	agents := make(map[string]bool, len(p.found))
	for _, id := range p.found {
		// SetReads keeps existing overrides, including saved grants whose
		// directories are missing. Only inherited rows need to be pinned.
		if p.reads != nil && p.reads.Asked {
			if _, named := p.reads.Agents[id]; named {
				continue
			}
		}
		agents[id] = p.reads.Reads(id)
	}
	if p.reads != nil && !p.reads.Asked {
		for _, id := range p.missing {
			agents[id] = false
		}
	}
	return sessions.SetReads(&on, agents)
}

func (p sessionPermissions) disableAll() error {
	if err := p.check(); err != nil {
		return err
	}
	agents := make(map[string]bool, len(p.found))
	for _, id := range p.found {
		agents[id] = false
	}
	return sessions.SetEveryRead(false, agents)
}

func (d *Editor) confirmDisableReads(p sessionPermissions) {
	n, absent := p.allowed(p.found), p.allowed(p.missing)
	explanation := fmt.Sprintf("已发现的 Agent 中有 %d 个允许读取，暂未发现的有 %d 个。全部关闭后，目录恢复或发现新 Agent 时也不会自动读取。本机会话文件和网关记录都会保留。", n, absent)
	s := core.Confirmation("关闭全部会话读取权限", explanation, "全部关闭", p.disableAll)
	s.Success = func(string) {
		d.Host.InvalidateUsage()
		d.SavedNotice("已关闭全部 Agent 的本机会话读取权限")
	}
	d.Host.PromptSheet(s)
}

func (d *Editor) permissions(c *ui.Context, v *Configuration) {
	p := v.reads
	busy := d.Saving || d.Settings.Busy || d.Settings.Issue != ""
	off := sessionFilesOff()
	widgets.SettingRow(c).Gap(8).Children(func() {
		widgets.Flex(widgets.Heading(c, "会话读取权限"))
		if !off && (p.future() || p.allowed(p.found)+p.allowed(p.missing) > 0) {
			widgets.Button(c, "全部关闭", false, func() { d.confirmDisableReads(p) }).Disabled(busy)
		}
		if d.Settings.Busy || d.Saving {
			ui.Spinner(c).Size(16, 16).TextColor(widgets.Body).MarginX(6)
		} else {
			widgets.Quick(c, "refresh", "重新检测会话目录", func() {
				core.LoadData(d.Runtime, &d.Settings, true, ReadSettings)
			})
		}
	})
	hint := func(text string) {
		ui.Column(c).FillWidth().PaddingX(widgets.SettingInset).PaddingBottom(8).Children(func() {
			ui.Text(c, i18n.T(text)).FillWidth().Font(c.Theme().Font).FontSize(13).LineHeight(1.5).TextColor(widgets.Body)
		})
	}
	if off {
		hint("网关模式下不读取本机 Agent 的会话文件。已保存的权限会保留。")
		return
	}
	hint("开启后，Relayouter 可读取对应 Agent 的本机会话，展示对话并统计用量。网关记录单独管理。")
	widgets.Rule(c)
	future := p.future()
	note := "默认关闭"
	if future {
		note = "默认允许"
	}
	const later = "以后发现的 Agent"
	d.permissionRow(c, "", later, note+"，当前列表保持不变", future, busy, func() {
		message := "已允许读取以后发现的 Agent 的会话"
		if future {
			message = "已关闭以后发现的 Agent 的会话读取权限"
		}
		d.Host.ChangeAfter(message, func() error { return p.setFuture(!future) }, d.Host.InvalidateUsage)
	}, nil)
	section := func(title string, ids []string, missing bool) {
		if len(ids) == 0 {
			return
		}
		widgets.SettingRow(c).Gap(10).Children(func() {
			widgets.Flex(widgets.Label(c, title, 15, widgets.Ink)).FontWeight(650)
			widgets.Label(c, fmt.Sprintf("已允许 %d / %d", p.allowed(ids), len(ids)), 13, widgets.Body)
		})
		if missing {
			hint("这些目录恢复后，Relayouter 会按下方设置读取会话。")
		}
		widgets.Rule(c)
		for _, id := range ids {
			name := widgets.Fallback(d.Clients.Names[id], widgets.ContextAgentName(id))
			on := p.reads.Reads(id)
			state, pending := p.state(id, missing)
			save := func(next bool) {
				message := "已关闭「" + name + "」的会话读取权限"
				if next {
					message = "已允许读取「" + name + "」的本机会话"
				} else if pending {
					message = "「" + name + "」将保持关闭"
				}
				d.Host.ChangeAfter(message, func() error { return p.setAgent(id, next) }, d.Host.InvalidateUsage)
			}
			var keepOff func()
			if pending {
				keepOff = func() { save(false) }
			}
			d.permissionRow(c, id, name, state, on, busy, func() { save(!on) }, keepOff)
		}
	}
	section("已发现", p.found, false)
	section("暂未发现", p.missing, true)
	if len(p.found)+len(p.missing) == 0 {
		widgets.FormSection(c, "尚未发现本机会话", "使用 Agent 创建会话后，可点击刷新按钮重新检测会话目录。")
	}
}

func (d *Editor) permissionRow(c *ui.Context, id, name, note string, current, busy bool, toggle, keepOff func()) {
	key := widgets.Fallback(id, name)
	c = c.Key(key)
	row := widgets.Row(c, 58).Gap(10).PaddingRight(widgets.SettingInset).Radius(6)
	if row.Hovered() && !busy {
		row.Background(widgets.Shade)
	}
	row.Children(func() {
		label := ui.ButtonBase(c.Key("label")).Label(i18n.T("切换会话读取 ") + key).OnClick(toggle).Cursor(ui.CursorPointer).Disabled(busy)
		widgets.Flex(label).FillHeight().PaddingLeft(widgets.SettingInset).Gap(10).Justify(ui.Start).Children(func() {
			if id != "" {
				widgets.Brand(c, id, d.Clients.Icons[id], 24)
			}
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				widgets.Tip(c, widgets.Label(c, name, 14, widgets.Ink).FontWeight(590), name+"\n"+id)
				widgets.Tip(c, widgets.Label(c, note, 13, widgets.Body), note)
			})
		})
		if keepOff != nil {
			widgets.Tip(c, widgets.Button(c, "保持关闭", false, keepOff).Disabled(busy), "记住此选择，不再标为待确认")
		}
		on := current
		widgets.Switch(c.Key("switch"), &on).Label(i18n.T("允许读取 ") + key).Disabled(busy).OnChange(toggle)
	})
	widgets.Rule(c)
}
