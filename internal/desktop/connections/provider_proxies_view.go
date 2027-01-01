package connections

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var proxyModes = []widgets.NamedValue{
	{Value: settings.ProxyInOrder, Name: "按顺序"},
	{Value: settings.ProxyLowestLatency, Name: "最低延迟"},
}

func (row proxyRow) label() string {
	return widgets.Fallback(row.name, "已隐藏名称")
}

func (d *Manager) ManageProxies() {
	d.Host.Prepare("代理管理", func(ctx context.Context) (*core.Sheet, error) {
		rows, err := readProxyRows(ctx)
		if err != nil {
			return nil, err
		}
		var singles int
		for _, row := range rows {
			if len(row.members) == 0 {
				singles++
			}
		}
		sheet := &core.Sheet{Back: true, Title: "代理管理"}
		sheet.Body = func(c *ui.Context) {
			widgets.DetailHeader(c, "Gateway", "命名代理与代理组", "可用于网络、插件、同步和供应商连接", fmt.Sprintf("%d 个代理，%d 个组", singles, len(rows)-singles))
			widgets.Row(c, 40).Gap(8).Children(func() {
				widgets.IconButton(c, "plus", "添加代理", true, func() {
					d.proxyForm(rows, proxyDraft{}, false)
				})
				widgets.IconButton(c, "plus", "添加代理组", false, func() {
					d.proxyForm(rows, proxyDraft{group: true}, false)
				}).Disabled(singles < 2)
			})
			if singles < 2 {
				providerHint(c, "添加至少两个命名代理后即可创建故障切换组。")
			}
			for _, row := range rows {
				d.proxyListRow(c.Key(row.id), rows, row)
			}
		}
		return sheet, ctx.Err()
	})
}

func (d *Manager) proxyListRow(c *ui.Context, rows []proxyRow, row proxyRow) {
	ui.Box(c).Height(12)
	widgets.Rule(c)
	widgets.Row(c, 42).Gap(6).Children(func() {
		summary := row.protocol
		if len(row.members) > 0 {
			summary = i18n.F("%d 个代理，%s", len(row.members), widgets.NameOf(proxyModes, row.mode))
		}
		widgets.Flex(widgets.Label(c, row.label(), 14, widgets.Ink)).FontWeight(600)
		widgets.Label(c, summary, 13, widgets.Body)
		widgets.Button(c, "编辑", false, func() {
			d.proxyForm(rows, editProxyDraft(row), false)
		}).Label(i18n.T("编辑代理 " + row.label()))
		widgets.Button(c, "删除", false, func() {
			d.proxyForm(rows, editProxyDraft(row), true)
		}).Label(i18n.T("删除代理 " + row.label())).Disabled(row.uses != "")
	})
	if row.uses != "" {
		providerHint(c, "引用位置包括 "+row.uses)
	}
	if len(row.models) != 0 {
		widgets.Row(c.Key("models "+row.id), 42).Children(func() {
			widgets.Button(c, "管理模型引用", false, func() { d.proxyModelReferences(row) }).Label(i18n.T("模型引用 " + row.label()))
		})
	}
}

func (d *Manager) proxyModelReferences(row proxyRow) {
	selected := make([]bool, len(row.models))
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "管理模型引用", Submit: "解除所选引用", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "代理", row.label())
		widgets.Paragraph(c, "解除后，所选模型将恢复跟随账号、密钥或供应商的代理设置。这里也包括已从列表移除的模型。")
		ui.List(c.Key(row.id), nil, len(row.models), func(i int) {
			name := redact.Scrub(row.models[i])
			if strings.Contains(name, "://") || strings.ContainsAny(name, "@?#") {
				name = fmt.Sprintf("已隐藏名称的模型 %d", i+1)
			}
			widgets.Tip(c, ui.Checkbox(c.Key(i), &selected[i], name).Label(i18n.T("解除")+" "+name).FillWidth().Height(40), name)
		}).FillWidth().PaddingRight(widgets.ScrollGutter).Height(float32(min(len(row.models), 6) * 40))
	}, Apply: func(ctx context.Context) (string, error) {
		return "", row.clearModelProxies(ctx, selected)
	}, Success: func(string) { d.ManageProxies() }})
}

func (d *Manager) proxyForm(rows []proxyRow, v proxyDraft, remove bool) {
	noun, verb := "代理", "添加"
	if v.group {
		noun = "代理组"
	}
	if v.before.id != "" {
		verb = "编辑"
	}
	// Proxy selectors read settings when opened. Reload just this list on
	// success rather than running unrelated provider and agent discovery.
	sheet := &core.Sheet{Back: true, Title: verb + noun, Submit: "保存" + noun, Transient: true}
	if remove {
		sheet.Title, sheet.Submit = "删除"+noun, "确认删除"
	} else {
		initial := v
		initial.members = slices.Clone(v.members)
		sheet.Dirty = func() bool { return !reflect.DeepEqual(initial, v) }
		sheet.Validate = func() string {
			name := strings.TrimSpace(v.name)
			if name == "" && (v.before.id == "" || v.before.name != "") {
				return "请填写" + noun + "名称"
			}
			for _, row := range rows {
				if row.id != v.before.id && name != "" && strings.EqualFold(row.name, name) {
					return "代理或代理组名称已被使用"
				}
			}
			if v.group {
				if len(v.members) < 2 {
					return "请选择至少两个命名代理"
				}
			} else if v.before.id == "" || v.address.replace {
				addr := strings.TrimSpace(v.address.text)
				if addr == "" || strings.ContainsAny(addr, "@?#") {
					return "请填写代理地址，登录信息请单独填写"
				}
				if !settings.IsSSHAddress(addr) && !validKeyProxy(addr) {
					return "请检查代理协议、主机和端口"
				}
			}
			return ""
		}
	}
	sheet.Body = func(c *ui.Context) {
		if remove {
			widgets.Paragraph(c, "确定删除"+noun+"「"+v.before.label()+"」？")
			if v.group {
				providerHint(c, "组内的命名代理会保留。")
			}
			return
		}
		if v.before.uses != "" {
			providerHint(c, "修改将应用到所有引用此"+noun+"的位置，包括 "+v.before.uses)
		}
		hint := "填写唯一名称"
		if v.before.id != "" && v.before.name == "" {
			hint = "原名称已隐藏，留空保留"
		}
		providerField(c, noun+"名称", hint, &v.name)
		if v.group {
			v.groupFields(c, rows)
		} else {
			v.proxyFields(c)
		}
	}
	sheet.Apply = func(ctx context.Context) (string, error) {
		return "", v.save(ctx, rows, remove)
	}
	sheet.Dismiss = func() { v = proxyDraft{} }
	sheet.Success = func(string) { d.ManageProxies() }
	d.Host.PromptSheet(sheet)
}

func (v *proxyDraft) proxyFields(c *ui.Context) {
	saved := v.before.id != ""
	if saved {
		widgets.Row(c, 42).Gap(6).Children(func() {
			widgets.Flex(widgets.Label(c, "代理地址", 14, widgets.Ink))
			widgets.Label(c, v.before.protocol, 13, widgets.Body)
			if v.address.replace {
				widgets.Button(c, "撤销", false, func() {
					v.address, v.key = providerValue{}, providerValue{}
				}).Label(i18n.T("撤销更换代理地址"))
			} else {
				widgets.Button(c, "更换", false, func() { v.address.replace = true }).Label(i18n.T("更换代理地址"))
			}
		})
	}
	ssh := v.before.protocol == "SSH"
	if !saved || v.address.replace {
		providerField(c, "代理地址", "http://主机:端口 或 socks5://主机:端口", &v.address.text).Password()
		providerHint(c, "支持 HTTP、HTTPS、SOCKS5、SOCKS5H 和 SSH。用户名和密码请单独填写。")
		ssh = settings.IsSSHAddress(v.address.text)
		if v.before.hasKey && !ssh {
			providerHint(c, "改用其他协议将移除 SSH 私钥和主机密钥。")
		} else if saved && (v.before.hasPass || v.before.hasKey) {
			providerHint(c, "保留的登录信息将用于新地址。")
		}
	}
	v.user.field(c, "代理用户名", "SSH 必填", v.before.hasUser)
	v.pass.field(c, "代理密码", "使用加密私钥时填写口令", v.before.hasPass)
	if ssh {
		if v.before.hasKey {
			widgets.Row(c, 40).Gap(6).Children(func() {
				widgets.Flex(widgets.Label(c, "SSH 私钥", 14, widgets.Ink))
				v.key.actions(c.Key("SSH 私钥"), "SSH 私钥")
			})
		}
		if !v.before.hasKey || v.key.replace {
			providerField(c, "SSH 私钥", "可选，填写完整的多行私钥", &v.key.text).Multiline(true).Password().Height(72)
		}
		providerHint(c, "首次连接时记录服务器主机密钥。")
	}
}

func (v *proxyDraft) groupFields(c *ui.Context, rows []proxyRow) {
	providerChoice(c, "选择策略", v.mode, proxyModes, func(mode string) { v.mode = mode })
	providerHint(c, "至少选择两个代理。连接失败时自动切换到其他成员。")
	var choices []widgets.NamedValue
	for _, row := range rows {
		if len(row.members) == 0 && !slices.Contains(v.members, row.id) {
			choices = append(choices, widgets.NamedValue{Value: row.id, Name: row.label()})
		}
	}
	widgets.Row(c, 44).Gap(8).Children(func() {
		widgets.Label(c, fmt.Sprintf("组成员（%d）", len(v.members)), 14, widgets.Ink)
		widgets.Flex(widgets.PickValue(c, "添加组成员", "plus", "选择命名代理", "", choices, func(id string) {
			v.members = append(v.members, id)
		})).Disabled(len(choices) == 0)
	})
	for i, id := range v.members {
		member := c.Key(id)
		name := "代理已不可用"
		if j := slices.IndexFunc(rows, func(row proxyRow) bool { return row.id == id && len(row.members) == 0 }); j >= 0 {
			name = rows[j].label()
		}
		widgets.Row(member, 40).Gap(6).Children(func() {
			widgets.Label(member, fmt.Sprint(i+1), 13, widgets.Body).Width(24)
			widgets.Flex(widgets.Label(member, name, 14, widgets.Ink))
			widgets.Button(member, "上移", false, func() {
				v.members[i-1], v.members[i] = v.members[i], v.members[i-1]
			}).Label(i18n.T("上移") + " " + name).Disabled(i == 0)
			widgets.Button(member, "下移", false, func() {
				v.members[i], v.members[i+1] = v.members[i+1], v.members[i]
			}).Label(i18n.T("下移") + " " + name).Disabled(i == len(v.members)-1)
			widgets.Button(member, "移除", false, func() {
				v.members = slices.Delete(v.members, i, i+1)
			}).Label(i18n.T("移除") + " " + name)
		})
	}
}
