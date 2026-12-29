package connections

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (k Caller) defaultKey() bool {
	return k.LAN || k.ID != "" && k.ID == settings.Ref().LANKeyID
}

func (k Caller) issued() bool { return k.Issuer != "" || !k.Expires.IsZero() }

// Magpie permits the same personal keys to join a group and to receive
// management, Library, Memory or machine-wide usage access.
func (k Caller) canManage() bool {
	return !k.Browser && !k.ReadOnly && !k.issued() && !k.defaultKey()
}

func (d *Manager) gatewayKeyIdentity(c *ui.Context, k Caller) {
	widgets.LinkRow(c, "应用名称", k.Name, func() {
		d.Host.EditText("重命名网关密钥", "应用名称", k.Name, false, func(v string) error {
			_, err := k.update("rename-key", access.Change{Name: v})
			return err
		})
	})
	if !k.Expires.IsZero() {
		widgets.KeyValue(c, "有效期", k.Expires.Local().Format("2006-01-02 15:04"))
	}
	if k.Issuer != "" {
		widgets.KeyValue(c, "签发来源", "同时受签发密钥的权限限制")
	}
	switch {
	case k.Browser:
		widgets.KeyValue(c, "密钥类型", "仅浏览器扩展连接")
	case k.defaultKey():
		widgets.KeyValue(c, "密钥类型", "默认共享密钥")
	case k.Group != "":
		widgets.KeyValue(c, "密钥类型", "移出密钥组后可改为只读")
	default:
		kind := gatewayNormal
		if k.ReadOnly {
			kind = gatewayReadOnly
		}
		widgets.LinkRow(c, "密钥类型", kind, func() {
			title, note, verb := "改为只读密钥", "仅允许读取统计、额度和路由。管理 API、资料库、记忆和本机全部请求权限将被撤销。", "改为只读"
			if k.ReadOnly {
				title, note, verb = "改为普通密钥", "客户端将可按原有范围调用模型和 MCP 工具。", "改为普通"
				if k.Issues {
					note += "原有的临时密钥签发权限也将恢复。"
				}
			}
			d.Host.Confirm(title, k.Name+"（"+k.Masked+"）\n"+note, verb, func() error {
				_, err := k.update("access-key", access.Change{ReadOnly: !k.ReadOnly})
				return err
			})
		})
	}
	if k.canManage() {
		widgets.LinkRow(c, "密钥组", widgets.Fallback(k.Group, "不分组"), func() { d.editGatewayGroup(k) })
		if k.Group != "" {
			widgets.Paragraph(c, "限额、访问范围和请求设置会同步到组内所有密钥，用量单独计算。")
		}
	} else if k.Group != "" {
		// Older stores may still list a key that no longer shares settings.
		widgets.LinkRow(c, "移出密钥组", k.Group, func() {
			d.Host.Confirm("移出密钥组", "移出后保留这把密钥的设置。", "移出", func() error {
				_, err := k.update("group-key", access.Change{})
				return err
			})
		})
	}
}

func (d *Manager) keyPermissions(c *ui.Context, k Caller) {
	widgets.SectionLabel(c, "访问权限")
	models, accounts := "模型范围", "账号范围"
	if k.ReadOnly {
		widgets.Paragraph(c, "只允许读取统计、额度和路由。设置限额或范围后，可单独授权查看范围内的额度。")
		models, accounts = "额度模型范围", "额度账号范围"
	}
	widgets.LinkRow(c, models, modelScopeSummary(k), func() { d.editKeyScope(k, false) })
	widgets.LinkRow(c, accounts, accountScopeSummary(k.Accounts), func() { d.editKeyScope(k, true) })
	d.Host.Toggle(c, "查看订阅额度", k.Quotas, func() error {
		_, err := k.update("quotas-key", access.Change{Quotas: !k.Quotas})
		return err
	})
	if k.ReadOnly {
		return
	}
	names := "使用原模型 ID"
	if len(k.Aliases) != 0 {
		names = fmt.Sprintf("已设置 %d 个", len(k.Aliases))
	}
	widgets.LinkRow(c, "模型别名", names, func() { d.editKeyAliases(k) })
	if !k.defaultKey() {
		d.Host.Toggle(c, "同时列出图像、视频等模型", k.Kinds, func() error {
			_, err := k.update("kinds-key", access.Change{Kinds: !k.Kinds})
			return err
		})
	}
	widgets.LinkRow(c, "MCP 工具", widgets.Fallback(strings.Join(k.MCP, "、"), "全部"), func() {
		value := strings.Join(k.MCP, "\n")
		d.Host.PromptSheet(&core.Sheet{Title: "MCP 工具", Body: func(c *ui.Context) {
			k.sharedNote(c)
			widgets.Paragraph(c, "每行一个服务或工具。留空允许全部，单独填写 - 禁用全部 MCP 工具。")
			widgets.Area(c, "授权列表", &value, 266)
		}, Apply: func(context.Context) (string, error) {
			return k.update("mcp-key", access.Change{MCP: widgets.SplitList(value)})
		}})
	})
	d.gatewayRequestSettings(c, k)
	if k.issued() {
		return
	}
	widgets.SectionLabel(c, "单独授权")
	d.Host.Toggle(c, "允许签发临时密钥", k.Issues, func() error {
		_, err := k.update("issuer-key", access.Change{Issues: !k.Issues})
		return err
	})
	if !k.canManage() {
		return
	}
	d.gatewayGrant(c, k, "管理 API", k.Admin, "允许管理供应商、密钥和路由组。", "admin-key")
	d.gatewayGrant(c, k, "资料库 API", k.Library, "允许写入资料库中的指令和技能。", "library-key")
	d.Host.Toggle(c, "允许远程读写 Magpie 记忆", k.Memory, func() error {
		_, err := k.update("memory-key", access.Change{Memory: !k.Memory})
		return err
	})
	d.Host.Toggle(c, "查看本机全部请求与用量", k.Usage, func() error {
		_, err := k.update("usage-key", access.Change{Usage: !k.Usage})
		return err
	})
}

func (d *Manager) gatewayGrant(c *ui.Context, k Caller, title, level, note, action string) {
	options := []widgets.NamedValue{{Name: "关闭"}, {Value: access.AdminLocal, Name: "仅本机"}, {Value: access.AdminAny, Name: "含远程"}}
	widgets.LinkRow(c, title, widgets.NameOf(options, level), func() {
		d.Host.PromptSheet(&core.Sheet{Title: title, Body: func(c *ui.Context) {
			widgets.KeyValue(c, k.Name, k.Masked)
			widgets.Paragraph(c, note)
			widgets.NamedChoice(c, "授权范围", &level, options)
		}, Apply: func(context.Context) (string, error) {
			in := access.Change{Admin: level}
			if action == "library-key" {
				in = access.Change{Library: level}
			}
			return k.update(action, in)
		}})
	})
}
