package connections

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type credentialList struct {
	catalog  *ProviderCatalog
	query    string
	selected map[string]bool
	read     *credentialRead
	checks   map[string]keyCheck
	issues   map[string]string
	page     *stats.Page
	recent   map[string]keyCheck
	enabled  int
	shown    int
}

func (v *credentialList) Close() error {
	v.hide()
	*v = credentialList{}
	return nil
}

// The toolbar owns the list for the lifetime of this provider's pane.
// Filtering can reset the scroller without unmounting the focused input.
func (d *Manager) keyToolbar(c *ui.Context, p ProviderInfo) *credentialList {
	toolbar := ui.Column(c.Key("上游密钥工具 " + p.ID)).FillWidth().Shrink(0)
	v := ui.Local(toolbar, "list", func() credentialList { return credentialList{} })
	d.activeKeys = v
	if d.Providers.Data != v.catalog {
		v.hide()
		v.catalog, v.selected, v.checks = d.Providers.Data, nil, nil
	}
	if r := v.read; r != nil {
		if !d.canReadCredentials() || r.nav != d.credentialNavigation() || c.WindowHidden() || !c.WindowActive() ||
			r.value != "" && !c.Now().Before(r.until) {
			v.hide()
		}
	}
	if v.page != d.Page {
		v.page = d.Page
		v.recent = recentKeyOutcomes(d.Page, p.ID)
	}
	v.enabled, v.shown = 0, 0
	v.issues = liveKeyIssues(p.ID)
	for _, k := range p.Keys {
		if k.On {
			v.enabled++
		}
	}
	if len(p.Keys) < 2 {
		v.query = ""
		v.selected = nil
	}
	toolbar.Children(func() {
		widgets.Row(c, 46).Gap(6).Children(func() {
			busy := d.Saving || d.Providers.Busy
			add := func() {
				// Reserve space for the search field before expanding the add button.
				buttons := widgets.LabelWidth(c, "逐把测试") + widgets.LabelWidth(c, "批量") + widgets.LabelWidth(c, "添加密钥") + 104
				if len(p.Keys) > 1 && (v.query != "" || d.credentialWidth() < max(100, widgets.LabelWidth(c, "筛选密钥")+24)+buttons) {
					widgets.Quick(c, "plus", "添加密钥", func() { d.addUpstreamKey(p) }).Disabled(busy)
					return
				}
				widgets.IconButton(c, "plus", "添加密钥", false, func() { d.addUpstreamKey(p) }).Disabled(busy)
			}
			if len(p.Keys) < 2 {
				count := "1 把密钥"
				if len(p.Keys) == 0 {
					count = "尚未添加密钥"
				}
				widgets.Flex(widgets.Label(c, count, 13, widgets.Body))
				add()
				return
			}
			reset := func() {
				v.hide()
				clear(v.selected)
			}
			field := widgets.Flex(widgets.SearchField(c, "筛选密钥", &v.query, "筛选密钥")).Label(i18n.T("筛选密钥")).OnChange(reset)
			widgets.Tip(c, field, "按名称、末位字符、协议或状态查找")
			if v.query != "" {
				widgets.Quick(c, "close", "清除密钥筛选", func() {
					v.query = ""
					reset()
				})
			}
			if v.selected != nil {
				widgets.Button(c, "退出批量", false, func() {
					v.hide()
					v.selected = nil
				})
				return
			}
			title, count := "逐把测试", v.enabled
			if v.query != "" {
				title, count = "测试匹配", len(v.testTargets(p, ""))
			}
			test := widgets.Button(c, title, false, func() { d.testUpstreamKeys(p, "", v) })
			widgets.Tip(c, test, fmt.Sprintf("测试列表中已启用的 %d 把密钥", count)).Disabled(busy || count == 0)
			widgets.Button(c, "批量", false, func() {
				v.hide()
				v.selected = map[string]bool{}
			}).Label(i18n.T("批量管理")).Disabled(busy)
			add()
		})
		if v.selected != nil {
			d.keySelection(c, p, v)
		}
		widgets.Rule(c)
	})
	return v
}

// Only the displayed copy carries the fallback name. Edits use the stored key.
func keyForDisplay(k provider.KeyInfo, i int) provider.KeyInfo {
	if k.Name == "" {
		k.Name = fmt.Sprintf("密钥 %02d", i+1)
	}
	return k
}

func keyMatches(query string, k provider.KeyInfo, note string) bool {
	if query == "" {
		return true
	}
	status := "已停用 off"
	if k.On {
		status = "已启用 on"
	}
	if k.Active {
		status += " 首选"
	}
	for _, word := range strings.Fields(query) {
		if !widgets.Matches(word, k.Name, k.Masked, status, note, string(k.Protocol)) {
			return false
		}
	}
	return true
}

func (v *credentialList) selectionRow(c *ui.Context, k provider.KeyInfo, name string) {
	selected := v.selected[k.ID]
	widgets.Flex(ui.Checkbox(c.Key(k.ID), &selected, name)).Label(i18n.T("选择密钥") + " " + name).OnChange(func() {
		v.hide()
		v.selected[k.ID] = selected
	})
	widgets.Label(c, k.Masked, 12, widgets.Body).Font(widgets.Tokens.Font.Mo).MarginRight(12)
	widgets.Label(c, widgets.EnabledText(k.On), 13, widgets.Body)
}

func (d *Manager) keySelection(c *ui.Context, p ProviderInfo, v *credentialList) {
	var selected []provider.KeyInfo
	for i, k := range p.Keys {
		if v.selected[k.ID] {
			if !keyMatches(v.query, keyForDisplay(k, i), v.keyStatus(p, k).summary) {
				delete(v.selected, k.ID)
				v.hide()
				continue
			}
			selected = append(selected, k)
		}
	}
	choose := func(include func(provider.KeyInfo, keyCheck) bool) {
		v.hide()
		clear(v.selected)
		for i, k := range p.Keys {
			status := v.keyStatus(p, k)
			if keyMatches(v.query, keyForDisplay(k, i), status.summary) && (include == nil || include(k, status)) {
				v.selected[k.ID] = true
			}
		}
	}
	widgets.Row(c, 39).Gap(4).Children(func() {
		widgets.Button(c, "全选匹配", false, func() { choose(nil) })
		widgets.Button(c, "按状态选择", false, nil).PopoverMenuButton(func(m *ui.Menu) {
			if m.Item(i18n.T("选已停用")).Chosen() {
				choose(func(k provider.KeyInfo, _ keyCheck) bool { return !k.On })
			}
			if m.Item(i18n.T("选有错误")).Chosen() {
				choose(func(_ provider.KeyInfo, status keyCheck) bool { return status.failed })
			}
			if m.Item(i18n.T("取消选择")).Chosen() {
				v.hide()
				clear(v.selected)
			}
		})
		ui.Spacer(c)
		busy := d.Saving || d.Providers.Busy || len(selected) == 0
		window := c.Services()
		copyKeys := widgets.Quick(c, "copy", "复制所选密钥，每行一把", func() {
			d.accessKeys(window, v, p, selected, true)
		}).Disabled(busy)
		if v.read != nil {
			d.pollCredential(c, v, copyKeys)
		}
		b := widgets.Button(c, fmt.Sprintf("移除 %d 把", len(selected)), true, func() {
			d.confirmKeyRemovals(p, selected)
		}).Disabled(busy)
		if len(selected) > 0 && !canRemoveKeys(p, selected) {
			widgets.Tip(c, b.Disabled(true), lastKeyHint)
		}
	})
}
