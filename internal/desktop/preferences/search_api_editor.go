package preferences

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var searchPickOptions = []widgets.NamedValue{
	{Name: "轮流使用", Value: provider.SearchPickTurns},
	{Name: "按顺序尝试", Value: provider.SearchPickOrder},
}

var searchDepthOptions = []widgets.NamedValue{
	{Name: "基础", Value: provider.SearchDepthBasic},
	{Name: "自动", Value: provider.SearchDepthAuto},
	{Name: "高级", Value: provider.SearchDepthAdvanced},
	{Name: "快速", Value: provider.SearchDepthFast},
	{Name: "极速", Value: provider.SearchDepthUltraFast},
}

func (p *searchPanel) add() {
	p.configure(searchService{v: p.available[0], known: true}, true)
}

func takesSearchKey(v provider.SearchVendor) bool {
	return !v.NoKey && v.Auth == ""
}

func searchKeyInput(c *ui.Context, value *string, optional bool) {
	label := "API 密钥"
	if optional {
		label += "（可选）"
	}
	widgets.Input(c, label, "多把密钥可用英文逗号或空格分隔", value).Label(i18n.T("输入 API 密钥")).Password().AccessHidden(true)
}

// Editing a service and appending keys are separate operations. SetSearchAPI
// replaces the entire key list when given a new key, including disabled keys.
func (p *searchPanel) configure(a searchService, adding bool) {
	s := &core.Sheet{Title: "服务设置"}
	v := a.v
	pick, depth := a.pick, a.depth
	// A keyless backup can be repaired in one write. Never populate this
	// field when SetSearchAPI would replace an existing (even disabled) key.
	newKeys := adding || len(a.keys) == 0 && needsSearchKey(v)
	var keys, address string
	var replace, trust bool
	var choices []widgets.NamedValue
	if adding {
		s.Title, s.Submit = "添加搜索服务", "添加"
		for _, option := range p.available {
			choices = append(choices, widgets.NamedValue{Name: option.Name, Value: option.ID})
		}
	}
	s.Dirty = func() bool {
		return keys != "" || address != "" || replace || pick != a.pick || depth != a.depth || v.ID != a.v.ID
	}
	s.Validate = func() string {
		raw := strings.TrimSpace(address)
		switch {
		case v.WantsURL() && raw == "" && (adding || replace || a.host == ""):
			return "请填写服务地址"
		case raw != "" && searchHost(raw) == "":
			return "地址须为 HTTP(S)，不含凭据、查询或片段"
		case newKeys && needsSearchKey(v) && strings.Trim(keys, ",; \t\n\r") == "":
			return "请填写 API 密钥"
		case !newKeys && needsSearchKey(v) && a.active == 0:
			return "请先添加或启用密钥"
		case !adding && a.custom && a.host == "" && !replace:
			return "请更改异常地址"
		case (raw != "" || replace || newKeys && (a.custom || v.Plugin != "")) && !trust:
			return "请确认信任目标服务"
		}
		return ""
	}
	s.Body = func(c *ui.Context) {
		if adding {
			widgets.Label(c, "服务名称", 14, widgets.Body).MarginBottom(7)
			widgets.SelectValue(c, "搜索服务", v.ID, choices, func(id string) {
				for _, option := range p.available {
					if option.ID == id && v.ID != id {
						// A secret typed for one vendor must never follow a switch.
						v = option
						keys, address, pick, depth, trust = "", "", "", "", false
					}
				}
			}).FillWidth()
		} else {
			widgets.DetailHeader(c, "Gateway", v.Name, a.target(), widgets.EnabledText(!a.off))
		}
		c = c.Key(v.ID)
		if newKeys && takesSearchKey(v) {
			searchKeyInput(c, &keys, !needsSearchKey(v))
		}
		if v.Auth != "" {
			widgets.FormSection(c, "账号授权", "使用 "+v.Auth+" 已登录且启用的账号发送搜索请求。")
		}
		if a.custom {
			widgets.SheetSwitch(c, "更改已保存的地址", replace, false, func(on bool) { replace, address, trust = on, "", false })
		}
		if (!a.custom || replace) && (v.Base != "" || v.WantsURL() || a.custom) {
			heading, hint := "服务地址（留空使用默认地址）", v.Base
			if v.WantsURL() {
				heading, hint = "服务地址", "https://search.example.com"
			}
			widgets.Input(c, heading, hint, &address).Label(i18n.T("输入服务地址")).AccessHidden(true).OnChange(func() { trust = false })
		}
		if takesSearchKey(v) {
			widgets.NamedChoice(c, "密钥调用方式", &pick, searchPickOptions)
		}
		if v.ID == "tavily" {
			widgets.NamedChoice(c, "Tavily 搜索深度", &depth, searchDepthOptions)
		}
		if address != "" || replace || newKeys && (a.custom || v.Plugin != "") {
			hint := "搜索词和可用密钥会交给此服务。请确认目标可信，HTTP 地址不会加密传输。"
			if v.Plugin != "" {
				hint += " 插件服务 ID 为 " + v.ID + "。"
			}
			widgets.FormSection(c, "确认接收方", hint)
			widgets.Checked(c, "我信任目标服务", &trust)
		}
		if adding {
			widgets.FormSection(c, "使用与费用", "添加后自动启用。搜索时会向服务发送搜索词，可能消耗额度或产生费用。保存时不发起搜索。")
		}
	}
	p.submit(s, "已"+widgets.Fallback(s.Submit, "保存")+"搜索服务", func() error {
		entry := provider.SearchAPI{Vendor: v.ID, Pick: widgets.Fallback(pick, "turns"), Depth: depth, URL: strings.TrimSpace(address)}
		if newKeys {
			entry.Key = keys
		}
		if !adding && a.custom && !replace {
			// Preserve the exact path without ever copying it into a text field.
			apis, err := p.current()
			if err != nil {
				return err
			}
			for _, saved := range apis {
				if saved.Vendor == v.ID {
					entry.URL = saved.URL
				}
			}
		}
		if v.ID == "tavily" && depth == "" {
			entry.Depth = "basic"
		}
		return provider.SetSearchAPI(entry)
	})
}

func (p *searchPanel) detail(id string) {
	var report searchReport
	p.Host.PromptSheet(&core.Sheet{Back: true, Title: "搜索服务", Body: func(c *ui.Context) {
		i := slices.IndexFunc(p.items, func(s searchService) bool { return s.v.ID == id })
		if i < 0 {
			widgets.Paragraph(c, "该服务已移除，请返回并刷新列表。")
			return
		}
		a := p.items[i]
		widgets.DetailHeader(c, "Gateway", a.v.Name, a.target(), widgets.EnabledText(!a.off))
		if a.problem != "" {
			widgets.Paragraph(c, a.problem)
		}
		if a.known {
			note := widgets.NameOf(searchPickOptions, a.pick)
			switch {
			case !takesSearchKey(a.v):
				note = widgets.Fallback(a.v.Auth, "无需密钥")
			case id == "tavily":
				note += "（" + widgets.NameOf(searchDepthOptions, a.depth) + "）"
			}
			widgets.SheetLink(c, "服务设置", note, func() { p.configure(a, false) }).Disabled(p.Saving)
		}
		if takesSearchKey(a.v) && a.known || len(a.keys) > 0 {
			p.keys(c, a)
		}
		if a.problem == "" {
			p.checkActions(c, a, &report)
		}
	}})
}

func (p *searchPanel) keys(c *ui.Context, a searchService) {
	id := a.v.ID
	invalidAddress := a.custom && a.host == ""
	widgets.Row(c, 60).Gap(5).Children(func() {
		widgets.Flex(widgets.Heading(c, "密钥"))
		if len(a.keys) > 1 && a.known {
			widgets.IconButton(c, "sort", "排序", false, func() { p.arrange(&a) }).Disabled(p.Saving)
		}
		if takesSearchKey(a.v) && a.known {
			widgets.IconButton(c, "plus", "添加密钥", false, func() { p.appendKeys(a) }).Disabled(p.Saving || invalidAddress)
		}
	})
	if len(a.keys) == 0 {
		if a.v.KeyOptional {
			widgets.Paragraph(c, "未设置密钥。该服务允许免密钥搜索，可能会限制请求频率。")
		}
		return
	}
	if a.known && !takesSearchKey(a.v) {
		widgets.Paragraph(c, "插件已不需要密钥。保留的可用密钥仍会传给插件，可在此停用或移除。")
	}
	for i, k := range a.keys {
		row := c.Key(k.ref)
		last := needsSearchKey(a.v) && !k.off && a.active <= 1
		widgets.Row(row, 56).Gap(7).Children(func() {
			searchLabel(row, fmt.Sprintf("%d   %s", i+1, k.masked), widgets.Fallback(k.rest, widgets.EnabledText(!k.off)))
			on := !k.off
			widgets.Switch(row, &on).Label(i18n.F("启用密钥 %d", i+1)).Disabled(p.Saving || last || !a.known || k.off && invalidAddress).OnChange(func() {
				p.toggle("密钥"+widgets.EnabledText(k.off), func() error { return provider.SwitchSearchKey(id, k.ref, k.off) })
			})
			widgets.Quick(row, "trash", fmt.Sprintf("移除密钥 %d", i+1), func() {
				s := core.Confirmation("移除密钥", i18n.F("从 %s 移除第 %d 把密钥（%s）后，需要重新输入才能恢复。", a.v.Name, i+1, k.masked), "移除", nil)
				p.submit(s, "已移除密钥", func() error { return provider.RemoveSearchKey(id, k.ref) })
			}).Disabled(p.Saving || last || !a.known)
		})
		widgets.Rule(row)
	}
	if needsSearchKey(a.v) && a.active == 1 {
		widgets.FormSection(c, "保留一把可用密钥", "要轮换密钥，请先添加新密钥。暂停搜索可在服务列表关闭此服务。")
	}
}

func (p *searchPanel) appendKeys(a searchService) {
	var keys string
	trust := !a.custom && a.v.Plugin == ""
	s := &core.Sheet{Title: "添加密钥", Submit: "添加", Dirty: func() bool { return keys != "" }}
	s.Body = func(c *ui.Context) {
		widgets.DetailHeader(c, "网关密钥", a.v.Name, a.target(), "")
		searchKeyInput(c, &keys, false)
		widgets.FormSection(c, "追加并启用", "新密钥会添加到列表末尾，已保存的密钥和启停状态不变。请确认接收密钥的服务可信。")
		if a.custom || a.v.Plugin != "" {
			widgets.Checked(c, "我信任目标服务", &trust)
		}
	}
	s.Validate = func() string {
		input := (provider.SearchAPI{Key: keys}).Keys()
		if len(input) == 0 {
			return "请填写 API 密钥"
		}
		for _, k := range input {
			ref := provider.SearchKeyRef(k)
			if !slices.ContainsFunc(a.keys, func(saved searchCredential) bool { return saved.ref == ref }) {
				if !trust {
					return "请确认信任目标服务"
				}
				return ""
			}
		}
		return "这些密钥已存在"
	}
	p.submit(s, "已添加新密钥", func() error { _, _, err := provider.AddSearchKeys(a.v.ID, keys); return err })
}
