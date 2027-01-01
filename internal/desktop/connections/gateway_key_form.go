package connections

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

const (
	gatewayNormal   = "普通"
	gatewayReadOnly = "只读"
	gatewayBrowser  = "浏览器扩展"
)

type gatewayKeyDraft struct {
	name, kind, secret string
	group              gatewayGroup
	conflict           string
	allowUpstream      bool
}

func (d *Manager) CreateKey() {
	d.gatewayKeyForm(nil)
}

func (k Caller) formIdentity(c *ui.Context) {
	widgets.Row(c, 36).Gap(10).Children(func() {
		widgets.Tip(c, widgets.Flex(widgets.Label(c, k.Name, 14, widgets.Body)), k.Name)
		widgets.Label(c, k.Masked, 14, widgets.Ink).Shrink(0)
	})
}

func gatewayKeyName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		return "", errors.New("应用名称需为 1 至 120 个字符")
	}
	if strings.ContainsFunc(name, unicode.IsControl) {
		return "", errors.New("应用名称不能包含控制字符")
	}
	return name, nil
}

func (d *Manager) gatewayKeyForm(rotate *Caller) {
	view := d.Gate.Data
	draft := gatewayKeyDraft{kind: gatewayNormal, group: d.gatewayGroup("")}
	s := &core.Sheet{Title: "新建网关密钥", Submit: "创建密钥", Back: true}
	s.Dirty = func() bool {
		return draft.secret != "" || strings.TrimSpace(draft.name) != "" ||
			draft.kind != gatewayNormal || draft.group.choice != ""
	}
	if rotate != nil {
		s.Title, s.Submit = "轮换密钥", "轮换密钥"
	}
	hasChildren := rotate != nil && view != nil && slices.ContainsFunc(view.Keys, func(item widgets.Item) bool {
		child := view.Callers[item.ID]
		return child.Issuer == rotate.ID && !child.expired()
	})
	s.Body = func(c *ui.Context) {
		if rotate == nil {
			// A shortcut can open the form before the gateway list arrives.
			if view != d.Gate.Data {
				view = d.Gate.Data
				draft.group.options = d.gatewayGroup("").options
			}
			widgets.Input(c, "应用名称", "例如 CI Runner", &draft.name).Label(i18n.T("输入应用名称"))
			widgets.Choice(c, "密钥类型", &draft.kind, []string{gatewayNormal, gatewayReadOnly, gatewayBrowser})
		} else {
			rotate.formIdentity(c)
			widgets.Paragraph(c, "更换后旧密钥随即失效，所有使用它的客户端都需要更新。")
			if rotate.issued() {
				widgets.Paragraph(c, "轮换仅更换密钥值，原有效期和签发限制继续生效。")
			} else if hasChildren {
				widgets.Paragraph(c, "轮换后，这把密钥已签发的临时密钥将失效。")
			}
		}
		widgets.Input(c, "已有密钥（选填）", "留空自动生成，或输入客户端正在使用的密钥", &draft.secret).Password().Label(i18n.T("输入已有密钥")).OnChange(func() {
			draft.conflict, draft.allowUpstream, s.Issue = "", false, ""
		})
		if draft.conflict != "" {
			widgets.Checked(c, "确认复用这把供应商密钥", &draft.allowUpstream)
		}
		if rotate == nil {
			switch draft.kind {
			case gatewayNormal:
				draft.group.view(c, "")
			case gatewayReadOnly:
				widgets.Paragraph(c, "只允许读取统计、额度和路由信息，禁止调用模型和 MCP 工具。")
			case gatewayBrowser:
				widgets.Paragraph(c, "仅供 Magpie 浏览器扩展连接。创建后无法改为其他类型。")
			}
		}
	}
	var saved Caller
	s.Apply = func(ctx context.Context) (string, error) {
		var err error
		saved, err = draft.save(ctx, rotate)
		return "", err
	}
	s.Dismiss = func() { draft = gatewayKeyDraft{kind: gatewayNormal} }
	s.Success = func(string) {
		if saved.ID != "" {
			d.keyMenu = core.Collection{Selected: saved.ID}
		} else if rotate != nil {
			d.keyMenu.Selected = rotate.ID
		}
		if d.Sub != "网关密钥" {
			d.Host.Visit("Gateway", "网关密钥")
		}
		if saved.ID == "" {
			d.Tell("密钥已保存，请刷新列表后复制")
			return
		}
		d.showSecret(saved)
	}
	d.Host.PromptSheet(s)
}

func (e *gatewayKeyDraft) save(ctx context.Context, rotate *Caller) (Caller, error) {
	secret := strings.TrimSpace(e.secret)
	if e.secret != "" {
		if len(secret) < 8 || len(secret) > 256 || strings.ContainsFunc(secret, func(r rune) bool { return r < '!' || r > '~' }) {
			return Caller{}, errors.New("已有密钥需为 8 至 256 个可见 ASCII 字符。自动生成请清空输入框")
		}
		if access.Managed(secret) {
			return Caller{}, errors.New("已有密钥不能以 sk-magpie- 开头")
		}
	}
	in := access.Change{Secret: secret, Upstream: e.allowUpstream && e.conflict != "" && e.conflict == secret}
	var before []access.Key
	var err error
	if rotate == nil {
		gatewayKeyMu.Lock()
		defer gatewayKeyMu.Unlock()
		in.Name, err = gatewayKeyName(e.name)
		if err != nil {
			return Caller{}, err
		}
		before, err = access.List()
		if err != nil {
			return Caller{}, errors.New("无法读取网关密钥")
		}
		switch e.kind {
		case gatewayNormal:
			in.Group, err = e.group.resolve(before)
			if err != nil {
				return Caller{}, err
			}
		case gatewayReadOnly:
			in.ReadOnly = true
		case gatewayBrowser:
			in.Browser = true
		default:
			return Caller{}, errors.New("请选择密钥类型")
		}
	}
	if ctx.Err() != nil {
		return Caller{}, ctx.Err()
	}
	if rotate == nil {
		secret, err = access.Update("add-key", in)
	} else {
		secret, err = rotate.update("rotate-key", in)
	}
	if err != nil {
		switch {
		case errors.Is(err, core.ErrChanged):
			return Caller{}, core.ErrChanged
		case errors.Is(err, access.ErrUpstreamKey):
			e.conflict, e.allowUpstream = in.Secret, false
			return Caller{}, errors.New("这是供应商的 API Key。持有者可绕过网关直接使用该账号。请更换密钥或勾选确认复用")
		case err.Error() == "Another gateway key already has this key":
			return Caller{}, errors.New("另一把网关密钥已使用此值")
		case in.Secret != "":
			return Caller{}, errors.New("导入失败，请检查配置写入权限")
		default:
			return Caller{}, errors.New("无法保存网关密钥，请刷新后重试")
		}
	}
	e.secret, e.conflict = "", ""
	// Update has committed. Only pass a redacted row back to the window,
	// never a reusable secret or an error that would invite a duplicate save.
	modified := keyStoreModified()
	after, err := access.List()
	if err != nil {
		return Caller{}, nil
	}
	masked := access.Masked(secret)
	var saved Caller
	for _, row := range after {
		if row.Masked != masked {
			continue
		}
		if rotate != nil {
			if row.ID == rotate.ID {
				return Caller{Key: row, storeModified: modified}, nil
			}
			continue
		}
		if row.Name != in.Name || slices.ContainsFunc(before, func(old access.Key) bool { return old.ID == row.ID }) {
			continue
		}
		if saved.ID != "" {
			return Caller{}, nil
		}
		saved = Caller{Key: row, storeModified: modified}
	}
	return saved, nil
}
