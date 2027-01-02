package connections

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type pickerNote struct {
	ref, name, reason, page string
}

// A provider health snapshot is shared by the agents allowed to use that
// provider. No credentials or provider objects are retained by the picker.
type providerHints struct {
	id    string
	notes []pickerNote
}

func readProviderHints(cfg *settings.Settings) []providerHints {
	var result []providerHints
	for _, p := range provider.All() {
		if p.Hidden || p.Forgot || p.DecideOnly() || p.KeptToAgent() {
			continue
		}
		hints := providerHints{id: p.ID}
		add := func(id, name, reason string) {
			ref := p.ID + "/" + id
			name = widgets.Fallback(cfg.ModelNames[ref], name)
			hints.notes = append(hints.notes, pickerNote{ref, name, reason, "供应商"})
		}
		for _, id := range p.Delisted {
			add(id, "", "供应商暂未列出此模型")
		}
		available := p.Available()
		enabled := make(map[string]bool)
		for _, model := range p.ExposedOf(available) {
			enabled[model.ID] = true
		}
		ready, noAPI := p.On(), p.NoAPI()
		for _, model := range available {
			switch {
			case !ready:
				add(model.ID, model.Name, "供应商暂不可用")
			case noAPI(model.ID):
				add(model.ID, model.Name, "缺少模型所需的 API 地址")
			case !enabled[model.ID]:
				add(model.ID, model.Name, "供应商未选用此模型")
			}
		}
		if len(hints.notes) > 0 {
			result = append(result, hints)
		}
	}
	return result
}

// Build explanations on the catalog reader. CatalogFor's hidden slice also
// contains entries barred by OnlyAgents; those must never become search hints.
func readPickerNotes(id string, cfg *settings.Settings, groups []provider.UnservedGroup) []pickerNote {
	var out []pickerNote
	global, barred := provider.AgentsOff(), provider.KeptFrom(id)
	_, hidden := provider.CatalogFor(id)
	for _, entry := range hidden {
		if barred != nil && barred(entry) {
			continue
		}
		reason, page := "当前 Agent 已隐藏", "模型列表"
		if global[entry.ID] {
			reason, page = "全局隐藏", "网关"
		}
		out = append(out, pickerNote{entry.ID, entry.Shown(cfg), reason, page})
	}
	for _, entry := range provider.UnlistedFor(id) {
		if barred != nil && barred(entry) {
			continue
		}
		out = append(out, pickerNote{entry.ID, entry.Shown(cfg), "仅通过路由组显示", "供应商"})
	}
	for _, g := range groups {
		if g.Why == "" || g.Pickable() || g.Why == provider.WhyGroupKept || g.Why == provider.WhyGroupAgentCant {
			continue
		}
		reason := "路由组暂无可用成员"
		if g.Why == provider.WhyGroupOff {
			reason = "路由组已停用"
		}
		out = append(out, pickerNote{g.Ref, g.Name, reason, "路由组"})
	}
	return out
}

func acceptsTypedModel(f agent.Field) bool {
	if f.CLI || f.Wire || f.Setting != nil || f.Options == nil || (f.Set == nil && f.Rewire == nil) {
		return false
	}
	switch f.Label {
	case "model", "small", "large", "executor", "planner", "opus", "sonnet", "haiku", "fable":
		return true
	}
	return false
}

func validTypedModel(value string) bool {
	return value != "" && len(value) <= 512 && !strings.ContainsAny(value, ",;") && !strings.ContainsFunc(value, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) })
}

// A typed ID is an explicit action, separate from submitting the search box.
// Never reinterpret a stale predefined option as a custom name. Spell also
// checks the catalog for providers, model IDs and groups not offered here.
func pickTypedModel(a *agent.Agent, field agent.Field, value string) error {
	if !validTypedModel(value) || provider.OwnModelsLeftOut(a.ListsFor()) || a.Offers(field.Key, value) {
		return core.ErrChanged
	}
	v, err := a.Spell(field.Key, value)
	if err != nil || v != value {
		return errors.New("当前 Agent 无法使用该模型 ID")
	}
	return a.Pick(field.Key, v)
}

func (a AgentInfo) ModelField(field widgets.Item) bool {
	return (field.ID == "model" || len(a.Options[field.ID]) != 0) && field.ID != "effort" && !strings.HasSuffix(field.ID, "_effort")
}

func (a AgentInfo) missingModel(words []string) (pickerNote, bool) {
	for _, notes := range append([][]pickerNote{a.pickerNotes}, a.providerNotes...) {
		for _, note := range notes {
			hay := strings.ToLower(note.ref + " " + note.name)
			if !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(hay, word) }) {
				return note, true
			}
		}
	}
	return pickerNote{}, false
}

func (a AgentInfo) modelKey(o agent.Option) string {
	switch {
	case o.Value == "" || o.Value == provider.CodexSubagentLead:
		return ""
	case o.Ref != "":
		return o.Ref
	}
	// The same unqualified ID can denote different vendor accounts and
	// paths. Direct models have no catalog ref, so scope them to their agent.
	return "@own\x00" + a.ID + "\x00" + o.Direct + "\x00" + strconv.FormatBool(o.Via) + "\x00" + o.Value
}

func (a AgentInfo) loadText(ref string) string {
	id := strings.ToLower(ref)
	pid, _, _ := strings.Cut(id, "/")
	loads := a.modelLoads
	held, _ := loads["@held"].(map[string]map[string]map[string]any)
	if byAgent := held[strings.ToLower(a.ID)][pid]; byAgent != nil {
		loads = byAgent
	}
	if at := strings.LastIndex(id, "@"); at > len(pid)+1 && loads[id] == nil {
		id = id[:at]
	}
	switch load := loads[id].(type) {
	case float64:
		return fmt.Sprintf("%.0f%%", load)
	case [2]float64:
		return fmt.Sprintf("%.0f–%.0f%%", load[0], load[1])
	}
	return ""
}

// Match Magpie's rateTag, including sub-cent credit multipliers.
func creditRate(n float64) string {
	if n < .001 {
		return "<0.001×"
	}
	return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(n, 'f', 3, 64), "0"), ".") + "×"
}

func (a AgentInfo) modelOption(f widgets.Item, o agent.Option, i int, inline bool) widgets.ModelOption {
	name := widgets.Fallback(o.Label, o.Value)
	full := name
	if opts := a.Choices[f.ID]; i < len(opts) && opts[i].Value == o.Value {
		full = opts[i].Name
	}
	if o.Value == "" || o.Value == provider.CodexSubagentLead {
		name = i18n.T(widgets.Fallback(full, "默认"))
	}
	group, _, _ := strings.Cut(o.Ref, "/")
	row := widgets.ModelOption{Value: o.Value, Alias: o.Alias, Key: a.modelKey(o), Name: name, Icon: widgets.Fallback(o.GroupIcon, o.Icon),
		Vendor:   widgets.Fallback(o.Group, o.Direct),
		Label:    i18n.F("选择%s", i18n.T(f.Name)) + " " + o.Value,
		Keywords: strings.Join([]string{full, o.Ref, o.Alias, o.Group, o.Direct, o.Icon, o.Tag, modelMakerName(o.Icon)}, "\n")}
	if inline {
		row.Label = i18n.T("使用模型") + " " + full
	}
	row.Reset = o.Value == "" || o.Value == provider.CodexSubagentLead
	if o.Ref != "" && !agentGroup(&o) {
		row.Same = o.Same
		if o.Same {
			row.Account = strings.TrimSuffix(o.Note, " · via magpie")
		}
		if o.FastFor != "" {
			row.Tier = a.modelTier(o)
		}
	}
	switch {
	case agentGroup(&o):
		row.Group, row.GroupName = widgets.ModelRoutes, i18n.T("路由组")
		row.Source = row.GroupName
	case o.Ref != "":
		row.Group, row.GroupName = group, widgets.MagpieCaption(widgets.Fallback(o.Group, group))
		row.Source = row.GroupName + " · " + i18n.T("网关")
	case o.Direct != "" && !o.Via:
		row.Group, row.GroupName = widgets.ModelDirect, i18n.T("直连")
		row.Source = widgets.MagpieCaption(o.Direct) + " · " + row.GroupName
		if o.Group != "" {
			row.Group, row.GroupName = widgets.ModelDirect+"/"+o.Group, widgets.MagpieCaption(o.Group)
		}
	case o.Via:
		row.Group, row.GroupName = widgets.Fallback(o.Group, "@via"), widgets.Fallback(o.Group, i18n.T("网关"))
		row.Source = widgets.Fallback(o.Direct, o.Group) + " · " + i18n.T("网关")
	case row.Key != "":
		row.Group, row.GroupName = widgets.ModelDirect, i18n.T("直连")
		row.Source = widgets.Fallback(o.Group, widgets.MagpieCaption(a.Name)) + " · " + row.GroupName
	}
	switch {
	case row.Group == "": // reset and follow-the-lead actions
	case row.Group == widgets.ModelRoutes:
		row.Order = 1
	case strings.HasPrefix(row.Group, widgets.ModelDirect):
		row.Order = 3
	default:
		row.Order = 2
	}
	var badge []string
	rate := ""
	if o.Free || o.Zero || catalog.NamedFree(o.Value, o.Label) || o.Rate == 0 && o.RateWas > 0 {
		rate = i18n.T("免费")
		row.Keywords += "\nfree"
	} else if o.Rate > 0 {
		rate = creditRate(o.Rate)
	}
	if o.RateWas > o.Rate {
		rate = creditRate(o.RateWas) + " → " + rate
	}
	if rate != "" {
		badge = append(badge, rate)
	}
	win := max(o.Context, o.Whole)
	if win > 0 {
		badge = append(badge, widgets.ShortNum(win))
	}
	if o.Ultra {
		badge = append(badge, i18n.T("极速"))
	} else if o.Fast {
		badge = append(badge, i18n.T("快速"))
	}
	row.Badge = strings.Join(badge, " · ")
	info := []string{}
	if o.Ref != "" && o.Ref != o.Value {
		info = append(info, o.Ref)
	}
	if win > 0 {
		window := i18n.T("上下文窗口") + " " + widgets.Number(win)
		if o.Context > 0 && o.Context < win {
			window += " · " + i18n.T("输入") + " " + widgets.Number(o.Context)
		}
		info = append(info, window)
	}
	if o.Note != "" && o.Note != row.Source {
		info = append(info, widgets.MagpieCaption(o.Note))
	}
	if o.Tag != "" {
		row.Tag = o.Tag
		info = append(info, o.Tag)
	}
	if o.FastFor != "" {
		info = append(info, a.speedCaption(o), i18n.T("快速模式可能产生额外费用"))
	}
	if n := a.loadText(o.Ref); n != "" {
		row.Load = n
		info = append(info, i18n.T("模型负载")+" "+n)
	}
	row.Info = strings.Join(info, "\n")
	return row
}

// One provider can list several distinct IDs with the same caption. Show
// the path segments that differ, while leaving full IDs in the tooltip.
func distinguishModels(rows []widgets.ModelOption) {
	type key struct{ group, name string }
	byName := make(map[key][]int)
	for i, row := range rows {
		if row.Value != "" && row.Name != "" {
			k := key{row.Group, strings.ToLower(row.Name)}
			byName[k] = append(byName[k], i)
		}
	}
	for _, ids := range byName {
		if len(ids) < 2 {
			continue
		}
		first := strings.Split(rows[ids[0]].Value, "/")
		left, right := len(first), len(first)
		for _, i := range ids[1:] {
			parts := strings.Split(rows[i].Value, "/")
			n := 0
			for n < min(left, len(parts)) && parts[n] == first[n] {
				n++
			}
			left = n
			n = 0
			for n < min(right, len(parts)) && parts[len(parts)-1-n] == first[len(first)-1-n] {
				n++
			}
			right = n
		}
		for _, i := range ids {
			parts := strings.Split(rows[i].Value, "/")
			if left+right < len(parts) {
				rows[i].Detail = strings.Join(parts[left:len(parts)-right], "/")
			} else {
				rows[i].Detail = rows[i].Value
			}
		}
	}
}

// AgentPicker owns no save callbacks. Rebinding the options when the
// catalog changes is important for both open windows and stale-write checks.
type AgentPicker struct {
	widgets.ModelPicker
	snapshot                  *AgentCatalog
	agentID, fieldID, current string
	locale                    string
	revision                  int64
	hasPage                   bool
	listHidden                bool
	missingQuery              string
	missingNote               pickerNote
	offered                   map[string]bool
}

func (p *AgentPicker) BindAgent(catalog *AgentCatalog, a AgentInfo, f widgets.Item, inline bool, page *stats.Page) {
	if p.snapshot == catalog && p.Rows != nil && p.agentID == a.ID && p.fieldID == f.ID && p.current == f.Note &&
		p.locale == i18n.Lang() && p.hasPage == (page != nil) && (page == nil || page.Revision == p.revision) {
		return
	}
	p.agentID, p.fieldID, p.current = a.ID, f.ID, f.Note
	p.snapshot, p.locale, p.hasPage = catalog, i18n.Lang(), page != nil
	p.missingQuery, p.missingNote = "", pickerNote{}
	speeds := map[string]*stats.Metrics{}
	if page != nil {
		p.revision = page.Revision
		for i := range page.ModelsAt {
			g := &page.ModelsAt[i]
			if g.Provider != "" && g.ID != "" && g.Answer == "" && (g.TTFT > 0 || g.TPS > 0 && g.Measured > 0) {
				speeds[g.Provider+"/"+g.ID] = &g.Metrics
			}
		}
	}
	options := a.Options[f.ID]
	p.offered = make(map[string]bool, len(options))
	// If hiding all gateway entries left only defaults and direct models,
	// expose the list even before the user types an exact missing ID.
	p.listHidden = f.ID == "model" && len(options) > 0 && slices.ContainsFunc(a.pickerNotes, func(n pickerNote) bool { return n.page == "模型列表" })
	rows := make([]widgets.ModelOption, len(options))
	for i, o := range options {
		p.offered[o.Value] = true
		if o.Ref != "" {
			p.listHidden = false
		}
		row := a.modelOption(f, o, i, inline)
		if speed, ok := speeds[o.Ref]; ok {
			// Same tiebreaker as Magpie. Use only the local metrics already
			// available on this page, never a probe or an estimated floor.
			row.ReplyTime = float64(speed.TTFT) / 1000
			if speed.TTFT > 0 {
				row.Speed = fmt.Sprintf("%.1f s", row.ReplyTime)
				row.Info = strings.TrimSpace(row.Info + "\n" + i18n.T("平均首字") + " " + row.Speed)
			}
			if speed.Measured > 0 && speed.TPS > 0 {
				row.ReplyTime += 200 / speed.TPS
				row.Speed = fmt.Sprintf("%.1f tok/s", speed.TPS)
				row.Info = strings.TrimSpace(row.Info + "\n" + row.Speed)
			}
		}
		rows[i] = row
	}
	for _, row := range a.missingGroups(f, inline) {
		p.offered[row.Value] = true
		rows = append(rows, row)
	}
	distinguishModels(rows)
	p.Bind(rows, f.Note)
}

// TypedAction remains a separate, explicit action even with fuzzy matches.
// A hidden or removed model ID cannot be smuggled back in as a custom value.
func (p *AgentPicker) TypedAction(a AgentInfo, f widgets.Item, typed func(AgentInfo, agent.Option)) func(string) func() {
	if !a.customFields[f.ID] {
		return nil
	}
	return func(q string) func() {
		if !validTypedModel(q) || p.offered[q] {
			return nil
		}
		if p.missingQuery != q {
			p.missingQuery = q
			p.missingNote, _ = a.missingModel(strings.Fields(strings.ToLower(q)))
		}
		if p.missingNote.ref == q {
			return nil
		}
		return func() {
			p.Open = false
			a.typedModel = q
			typed(a, agent.Option{Value: q})
		}
	}
}

func (p *AgentPicker) ModelListShortcut(open func(page, ref string)) func() {
	if !p.listHidden || open == nil {
		return nil
	}
	return func() {
		p.Open = false
		open("模型列表", "")
	}
}

// EmptyModelView never offers an unavailable ID via the ordinary picker.
// Routing and visibility stay under their respective pages.
func (p *AgentPicker) EmptyModelView(c *ui.Context, a AgentInfo, f widgets.Item, query string, blocked bool,
	open func(page, ref string), typed func(AgentInfo, agent.Option)) {
	q := strings.TrimSpace(query)
	if q != "" {
		if p.missingQuery != q {
			p.missingQuery = q
			p.missingNote, _ = a.missingModel(strings.Fields(strings.ToLower(q)))
		}
		if note := p.missingNote; note.page != "" {
			widgets.RawTip(c, widgets.RawLabel(c, note.ref, 13, widgets.Ink).FillWidth().TruncateMiddle(), note.ref)
			widgets.Label(c, note.reason, 13, widgets.Body)
			widgets.Button(c, note.page, false, func() { p.Open = false; open(note.page, note.ref) })
			return
		}
	}
	widgets.Label(c, "没有匹配的模型", 14, widgets.Body).MarginY(5)
	if a.customFields[f.ID] && validTypedModel(q) {
		widgets.RawTip(c, widgets.Button(c, "使用输入的模型 ID", false, func() {
			if !blocked {
				p.Open = false
				a.typedModel = q
				typed(a, agent.Option{Value: q})
			}
		}).Disabled(blocked), q)
	} else if len(p.Rows) == 0 {
		widgets.Button(c, "模型列表", false, func() { p.Open = false; open("模型列表", "") })
	}
}

func (d *Manager) modelView(p *AgentPicker, a AgentInfo, f widgets.Item, inline bool) widgets.ModelView {
	catalog := d.Agents.Data
	p.BindAgent(catalog, a, f, inline, d.Page)
	v := widgets.ModelView{Name: f.Name, Current: f.Note, Inline: inline, Blocked: d.Saving || d.Agents.Busy}
	open := func(page, ref string) { d.OpenModelNote(a.ID, page, ref) }
	v.ManageList = p.ModelListShortcut(open)
	v.SaveTier = func(i int, tier string) {
		if d.Saving || d.Agents.Busy || d.Agents.Data != catalog || i < 0 || i >= len(a.Options[f.ID]) {
			return
		}
		option := a.Options[f.ID][i]
		d.Host.Change("已更新模型加速", func() error { return a.SaveModelTier(f, option, tier) })
	}
	choose := func(next AgentInfo, opt agent.Option) {
		if !v.Blocked && d.Agents.Data == catalog {
			d.applyChoice(next, f, opt.Value)
		}
	}
	v.Typed = p.TypedAction(a, f, choose)
	v.Choose = func(i int) {
		if next, opt, ok := p.Choice(a, f, i); ok {
			choose(next, opt)
		}
	}
	v.Empty = func(c *ui.Context, q string) {
		p.EmptyModelView(c, a, f, q, v.Blocked, open, func(next AgentInfo, opt agent.Option) {
			if d.Agents.Data == catalog {
				d.applyChoice(next, f, opt.Value)
			}
		})
	}
	return v
}

func (d *Manager) OpenModelNote(agentID, page, ref string) {
	switch page {
	case "网关":
		d.OpenGatewayModels(ref)
	case "供应商":
		pid, model, _ := strings.Cut(ref, "/")
		d.OpenProviderModel(pid, model)
	case "路由组":
		d.OpenRouteGroup(strings.TrimPrefix(ref, provider.GroupPrefix))
	default:
		d.OpenAgentModels(agentID, ref)
	}
}
