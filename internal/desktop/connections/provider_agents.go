package connections

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type accessAgent struct {
	id, name string
	allowed  bool
	account  string
}

type providerAccess struct {
	id, host      string
	addressDigest endpointDigest
	off           bool
	reveal        bool
	only          []string
	assigned      map[string]string
	limited       bool
	clients       []accessAgent
	choices       []widgets.NamedValue
	labels        map[string]string
	query         string
	filtered      []int
	refresh       bool
}

func (d *Manager) agentAccessRow(c *ui.Context, p ProviderInfo) {
	summary := "全部"
	if p.allowedAgents > 0 {
		summary = fmt.Sprintf("仅限 %d 个", p.allowedAgents)
	}
	if p.assignedAgents > 0 {
		summary += fmt.Sprintf("，已分配 %d 个", p.assignedAgents)
	}
	d.providerRule(c, "Agents", "可用 Agent", summary, "选择可用的 Agent，分配上游密钥或订阅账号", func() { d.editProviderAccess(p) })
}

func (d *Manager) editProviderAccess(p ProviderInfo) {
	title := p.Name + " 的可用 Agent"
	reveal, detected := d.Options.RevealAccounts, d.Agents.Data
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		if err := provider.FileError(); err != nil {
			return nil, err
		}
		live, err := p.requestTarget()
		if err != nil {
			return nil, err
		}
		edit := newProviderAccess(live, detected, reveal)
		initial, limited := slices.Clone(edit.clients), edit.limited
		return &core.Sheet{Title: title, Body: edit.view, Apply: edit.save, Dirty: func() bool {
			return limited != edit.limited || !slices.Equal(initial, edit.clients)
		}}, ctx.Err()
	})
}

func newProviderAccess(p *provider.Provider, detected *AgentCatalog, reveal bool) *providerAccess {
	edit := &providerAccess{
		id: p.ID, host: p.Host(), addressDigest: addresses(p).digest(), off: p.Off,
		reveal: reveal, limited: p.KeptToSome(),
		only: slices.Clone(p.OnlyAgents), assigned: maps.Clone(p.AgentAccounts),
	}
	edit.choices, edit.labels = accessChoices(p, reveal)
	// Keep the local Agent order. Older settings can name a plugin that
	// is no longer installed. Those rows still need to be editable.
	seen := map[string]bool{}
	add := func(id, name string) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		edit.clients = append(edit.clients, accessAgent{
			id: id, name: widgets.Fallback(name, id),
			allowed: edit.limited && p.ServesAgent(id), account: edit.assigned[id],
		})
	}
	if detected != nil {
		for _, item := range detected.Items {
			a := detected.Agents[item.ID]
			if a.listID == a.ID {
				add(a.ID, a.Name)
			}
		}
	}
	for _, a := range agent.Clients() {
		add(a.ListsFor(), a.Name)
	}
	for _, id := range edit.only {
		add(id, "")
	}
	for _, id := range slices.Sorted(maps.Keys(edit.assigned)) {
		add(id, "")
	}
	// Keep previously configured clients together when reopening the
	// editor, even when they are currently offline.
	slices.SortStableFunc(edit.clients, func(a, b accessAgent) int {
		if (a.allowed || a.account != "") == (b.allowed || b.account != "") {
			return 0
		}
		if a.allowed || a.account != "" {
			return -1
		}
		return 1
	})
	edit.filter()
	return edit
}

// Keep names, credentials and opaque IDs separate. Older hand-edited
// assignments can contain a login or alias. Never render a raw reference.
func credentialLabels(p *provider.Provider, refs []provider.AccountRef, reveal bool) map[string]string {
	labels := make(map[string]string, len(refs))
	paused := map[string]bool{}
	if p.Account == nil {
		for _, k := range p.Keys {
			if k.Off {
				paused[provider.KeyID(k.Key)] = true
			}
		}
	} else {
		info := ProviderInfo{ID: p.ID}
		info.readAccounts(p)
		for _, l := range info.accounts {
			paused[l.User] = !l.On || l.Paused
		}
	}
	counts := map[string]int{}
	for _, ref := range refs {
		name := ref.User
		if !ref.Key {
			name = accountLabel(p.ID, ref.User, p.AccountName(ref.User), reveal)
		}
		counts[name]++
		labels[ref.ID] = name
	}
	for _, ref := range refs {
		name := labels[ref.ID]
		if counts[name] > 1 {
			name += "（" + ref.ID[max(0, len(ref.ID)-5):] + "）"
		}
		if ref.Key && paused[ref.ID] || !ref.Key && paused[ref.User] {
			name += "（已停用）"
		}
		labels[ref.ID] = name
	}
	return labels
}

func accessChoices(p *provider.Provider, reveal bool) ([]widgets.NamedValue, map[string]string) {
	choices := []widgets.NamedValue{{Name: "跟随路由策略"}}
	refs := p.AccountIDs()
	labels := credentialLabels(p, refs, reveal)
	labels[""] = choices[0].Name
	for _, ref := range refs {
		choices = append(choices, widgets.NamedValue{Value: ref.ID, Name: labels[ref.ID]})
	}
	for _, raw := range p.AgentAccounts {
		if _, ok := labels[raw]; ok {
			continue
		}
		labels[raw] = "原分配已失效"
		for _, ref := range refs {
			if strings.EqualFold(ref.ID, raw) || strings.EqualFold(ref.User, raw) || strings.EqualFold(ref.Shown(*p), raw) {
				labels[raw] = labels[ref.ID]
				break
			}
		}
	}
	return choices, labels
}

func (e *providerAccess) save(ctx context.Context) (string, error) {
	var only []string
	assigned := make(map[string]string)
	for _, row := range e.clients {
		if e.limited && row.allowed {
			only = append(only, row.id)
		}
		if row.account != "" {
			if row.account != e.assigned[row.id] && !slices.ContainsFunc(e.choices, func(v widgets.NamedValue) bool { return v.Value == row.account }) {
				return "", core.ErrChanged
			}
			assigned[row.id] = row.account
		}
	}
	if e.limited && len(only) == 0 {
		return "", errors.New("请至少选择一个 Agent，或改为允许全部 Agent")
	}
	slices.Sort(only)
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
	if err := provider.FileError(); err != nil {
		return "", err
	}
	p, err := provider.Find(e.id)
	if err != nil {
		return "", err
	}
	if p.ID != e.id || p.Host() != e.host || p.Hidden || p.Forgot || p.Off != e.off ||
		addresses(p).digest() != e.addressDigest ||
		!slices.Equal(p.OnlyAgents, e.only) || !maps.Equal(p.AgentAccounts, e.assigned) {
		return "", core.ErrChanged
	}
	if choices, labels := accessChoices(p, e.reveal); !slices.Equal(choices, e.choices) || !maps.Equal(labels, e.labels) {
		return "", core.ErrChanged
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if slices.Equal(only, e.only) && maps.Equal(assigned, e.assigned) {
		return "", nil
	}
	// Apply both changes to the freshly read provider in one Magpie save.
	// Otherwise requests between the two writes could use the wrong key.
	p.OnlyAgents, p.AgentAccounts = only, assigned
	return "", provider.Save(*p)
}

func (e *providerAccess) filter() {
	e.refresh = false
	e.filtered = e.filtered[:0]
	for i, row := range e.clients {
		if widgets.Matches(e.query, row.id, row.name, e.labels[row.account]) {
			e.filtered = append(e.filtered, i)
		}
	}
}

func (e *providerAccess) view(c *ui.Context) {
	if e.refresh {
		e.filter()
	}
	widgets.Row(c, 38).Gap(8).Children(func() {
		widgets.Label(c, "使用范围", 14, widgets.Ink).FontWeight(600)
		ui.Spacer(c)
		modes := []widgets.NamedValue{{Name: "全部 Agent"}, {Value: "only", Name: "仅限所选"}}
		mode := ""
		if e.limited {
			mode = "only"
		}
		widgets.ChoiceBar(c, "使用范围", mode, modes, false, func(value string) { e.limited = value == "only" })
	})
	widgets.Row(c, 48).Gap(7).Children(func() {
		search := widgets.Flex(widgets.SearchField(c, "查找可用 Agent", &e.query, "搜索 Agent、密钥名称或账号")).Label(i18n.T("查找可用 Agent"))
		search.OnChange(e.filter)
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			search.Focus()
		}
		if e.query != "" {
			widgets.Quick(c, "close", "清除 Agent 搜索", func() { e.query = ""; e.filter() })
		}
	})
	widgets.Row(c, 33).Gap(8).Children(func() {
		title := "Agent"
		if e.limited {
			n := 0
			for _, row := range e.clients {
				if row.allowed {
					n++
				}
			}
			title = fmt.Sprintf("已允许 %d 个 Agent", n)
		}
		widgets.Label(c, title, 13, widgets.Body)
		ui.Spacer(c)
		widgets.Label(c, "上游密钥或订阅账号", 13, widgets.Body)
	})
	widgets.Rule(c)
	if len(e.filtered) == 0 {
		widgets.Empty(c, "没有匹配的 Agent")
		return
	}
	_, height := c.Size()
	ui.List(c.Key(e.query), nil, len(e.filtered), func(i int) {
		row := &e.clients[e.filtered[i]]
		widgets.Row(c.Key(row.id), 49).PaddingX(4).Gap(8).Children(func() {
			if e.limited {
				ui.Checkbox(c.Key(row.id), &row.allowed, "").Label(i18n.T("允许") + " " + row.id)
				widgets.Tip(c, widgets.Flex(widgets.TextAction(c, "切换允许 "+row.id, func() { row.allowed = !row.allowed })).
					Height(42).Justify(ui.Start), row.id).Children(func() {
					widgets.Flex(widgets.Label(c, row.name, 14, widgets.Ink)).FontWeight(600)
				})
			} else {
				widgets.Tip(c, widgets.Flex(widgets.Label(c, row.name, 14, widgets.Ink)).FontWeight(600), row.id)
			}
			busy := e.limited && !row.allowed || len(e.choices) == 1 && row.account == ""
			widgets.PickValue(c, "分配凭据 "+row.id, "网关密钥", e.labels[row.account], row.account, e.choices, func(id string) {
				row.account = id
				e.refresh = e.query != ""
			}).Width(188).Disabled(busy)
		})
		widgets.Rule(c)
	}).PaddingRight(widgets.ScrollGutter).FillWidth().Height(min(float32(len(e.filtered))*50, max(100, height-303)))
}
