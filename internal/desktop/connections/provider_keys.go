package connections

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// A key may reach a provider via a nested group, its automatic alias, or
// a pattern that will match a model added later.
func providerGroupRefs(pid string) []access.GroupRef {
	groups := provider.Groups()
	index := map[string]provider.Group{}
	for _, g := range groups {
		index[strings.ToLower(g.ID)] = g
	}
	find := provider.GroupFinder()
	var reaches func(provider.Group, map[string]bool) bool
	reaches = func(g provider.Group, seen map[string]bool) bool {
		id := strings.ToLower(g.ID)
		if seen[id] {
			return false
		}
		seen[id] = true
		if g.Template != "" {
			return true
		}
		for _, member := range slices.Concat(g.Members, g.Matched) {
			if key, ok := strings.CutPrefix(member, provider.GroupPrefix); ok {
				if child, found := index[strings.ToLower(key)]; found && reaches(child, seen) {
					return true
				}
				continue
			}
			head, _, _ := strings.Cut(member, "/")
			if strings.EqualFold(strings.TrimSpace(head), pid) {
				return true
			}
		}
		for _, pattern := range g.Match {
			head, _, ok := strings.Cut(pattern, "/")
			if !ok || access.IsPattern(pattern) || access.ModelAllowed([]string{head}, pid) {
				return true
			}
		}
		_, members, _ := find(provider.GroupPrefix + g.ID)
		for _, m := range members {
			if strings.EqualFold(m.Provider.ID, pid) {
				return true
			}
		}
		return false
	}
	out := make([]access.GroupRef, 0, len(groups))
	for _, g := range groups {
		names := []string{provider.GroupPrefix + g.ID}
		if alias := g.Ref(); alias != names[0] {
			names = append(names, alias)
		}
		out = append(out, access.GroupRef{Refs: names, Found: g.Auto || strings.HasPrefix(g.ID, "auto-"), Reaches: reaches(g, map[string]bool{})})
	}
	return out
}

type providerKeyView struct {
	keys          []access.ProviderKey
	sets          map[string]string
	providers     []string
	groups        []access.GroupRef
	version       [32]byte
	storeModified int64
}

func readProviderKeys(p ProviderInfo) (*providerKeyView, error) {
	if err := provider.FileError(); err != nil {
		return nil, err
	}
	defer provider.Hold()()
	source, err := p.requestTarget()
	if err != nil || p.Name != "" && source.Shown() != p.Name {
		return nil, core.ErrChanged
	}
	v := &providerKeyView{groups: providerGroupRefs(p.ID), sets: map[string]string{}}
	for _, item := range provider.All() {
		v.providers = append(v.providers, item.ID)
	}
	v.storeModified = keyStoreModified()
	v.keys, err = access.ProviderKeys(p.ID, v.groups)
	if err != nil {
		return nil, err
	}
	keys, err := access.List()
	if err != nil {
		return nil, err
	}
	if v.storeModified != keyStoreModified() {
		return nil, core.ErrChanged
	}
	h := sha256.New()
	enc := json.NewEncoder(h)
	for _, k := range keys {
		v.sets[k.ID] = (Caller{Key: k}).sharedGroup()
		if err := enc.Encode([]any{k.ID, k.Masked, k.Models, k.Accounts}); err != nil {
			return nil, err
		}
	}
	copy(v.version[:], h.Sum(nil))
	return v, nil
}

func (d *Manager) ProviderKeyAccess(p ProviderInfo) {
	d.Host.Prepare("网关密钥授权", func(ctx context.Context) (*core.Sheet, error) {
		v, err := readProviderKeys(p)
		if err != nil {
			return nil, err
		}
		return d.providerKeySheet(p, v), ctx.Err()
	})
}

func (d *Manager) providerKeySheet(p ProviderInfo, v *providerKeyView) *core.Sheet {
	selected := make(map[string]bool)
	for _, k := range v.keys {
		selected[k.ID] = k.Reach != access.ReachNone
	}
	query := ""
	s := &core.Sheet{Title: "网关密钥授权", Submit: "核对更改"}
	s.Dirty = func() bool {
		return slices.ContainsFunc(v.keys, func(k access.ProviderKey) bool {
			return selected[k.ID] != (k.Reach != access.ReachNone)
		})
	}
	s.Body = func(c *ui.Context) {
		widgets.KeyValue(c, "供应商", p.Name)
		if len(v.keys) == 0 {
			widgets.Empty(c, "暂无可调用模型的网关密钥")
			return
		}
		widgets.SearchField(c, "搜索网关密钥", &query, "搜索密钥名或密钥组").Label(i18n.T("搜索网关密钥"))
		count := 0
		for _, k := range v.keys {
			group := v.sets[k.ID]
			if !widgets.Matches(query, k.Name, group) {
				continue
			}
			count++
			note := map[string]string{access.ReachAll: "所有供应商", access.ReachWhole: "全部模型", access.ReachSome: "部分模型", access.ReachNone: "未直接授权"}[k.Reach]
			if k.Off {
				note += "（已停用）"
			}
			if group != "" {
				note += "，所属组 " + group
			}
			if k.Only {
				note += "（唯一来源）"
			}
			row := c.Key(k.ID)
			ui.Row(row).FillWidth().MinHeight(54).Shrink(0).AlignItems(ui.Center).Gap(8).Padding(7, 6).Children(func() {
				on := selected[k.ID]
				ui.Checkbox(row, &on, "").Label(i18n.T("授权") + " " + k.Name).Disabled(k.Only).OnChange(func() {
					s.Issue = ""
					for _, peer := range v.keys {
						if peer.ID == k.ID || group != "" && v.sets[peer.ID] == group {
							selected[peer.ID] = on
						}
					}
				})
				widgets.Flex(ui.Column(row)).Gap(4).Children(func() {
					providerText(row, k.Name, 14, 600, widgets.Ink)
					ui.Text(row, i18n.T(note)).FillWidth().FontSize(12).LineHeight(1.35).TextColor(widgets.Body)
				})
				widgets.Button(row, "查看密钥", false, func() {
					if s.Dirty() {
						s.Issue = "请先应用或还原授权更改，再查看密钥"
						return
					}
					d.Host.PromptSheet(nil)
					d.OpenGatewayKey(k.ID)
				}).Label(i18n.T("查看密钥") + " " + k.Name)
			})
			if len(k.Via) > 0 {
				providerHint(c, "还可能通过路由组或匹配规则访问以下来源 "+strings.Join(k.Via, "、"))
			}
			widgets.Rule(c)
		}
		if count == 0 {
			widgets.Empty(c, "没有匹配的密钥")
		}
	}
	s.SubmitLocal = func() {
		var add, remove, details []string
		for _, k := range v.keys {
			if selected[k.ID] == (k.Reach != access.ReachNone) {
				continue
			}
			if selected[k.ID] {
				add = append(add, k.ID)
				details = append(details, "授权全部模型 "+k.Name)
			} else {
				remove = append(remove, k.ID)
				note := "撤下直接授权 " + k.Name
				if k.Reach == access.ReachAll {
					note += "（改为只允许当前其余供应商及不关联的路由组）"
				}
				if len(k.Via) > 0 {
					note += "（关联路由组可能移除，通配规则仍可能允许访问）"
				}
				details = append(details, note)
			}
		}
		if len(details) == 0 {
			s.Issue = "请先调整密钥授权"
			return
		}
		s.Issue = ""
		d.Host.PromptSheet(&core.Sheet{Back: true, CommitsParent: true, Title: "核对密钥授权", Submit: "应用更改", Body: func(c *ui.Context) {
			widgets.Paragraph(c, p.Name+" 的修改将同步至同组密钥。撤下授权也会移除直接选定的该供应商账号。")
			for _, text := range details {
				widgets.Paragraph(c, text)
			}
		}, Apply: func(ctx context.Context) (string, error) {
			gatewayKeyMu.Lock()
			defer gatewayKeyMu.Unlock()
			fresh, err := readProviderKeys(p)
			if err != nil {
				return "", err
			}
			if !reflect.DeepEqual(v, fresh) {
				return "", core.ErrChanged
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			return fmt.Sprintf("已调整 %d 把网关密钥", len(details)), access.SetProviderKeys(p.ID, add, remove, v.providers, v.groups)
		}, Success: d.Tell})
	}
	return s
}
