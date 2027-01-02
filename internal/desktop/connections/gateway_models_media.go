package connections

import (
	"cmp"
	"context"
	"slices"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

const gatewayChat = "chat"

func (m globalAgentModel) modelKind() string { return cmp.Or(m.kind, gatewayChat) }

func (m globalAgentModel) sectionKey() string {
	if m.kind == "" {
		return m.provider
	}
	return "media:" + m.kind
}

func (l *globalAgentModels) canFold(m globalAgentModel) bool {
	return l.query == "" && (m.kind == "" || m.kind != l.kind)
}

// The provider editor includes disabled and hidden models. The gateway
// advertises only usable endpoints, independently of agents' chat lists.
func (l *globalAgentModels) addMedia(ctx context.Context) error {
	l.total, l.shown = len(l.models), len(l.models)-l.hidden
	if provider.DisabledUnknown() {
		return nil
	}
	byKind := map[string][]globalAgentModel{}
	for _, d := range provider.ServedDecisionGroups() {
		m := globalAgentModel{
			Item:  widgets.Item{ID: provider.GroupPrefix + d.Group.ID, Name: cmp.Or(d.Group.Name, d.Group.ID), Note: "路由组"},
			group: d.Group.ID, kind: gateway.KindDecision,
		}
		m.addMembers(d.Members)
		byKind[m.kind] = append(byKind[m.kind], m)
	}
	for _, p := range provider.All() {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !p.On() || p.DecideOnly() {
			continue
		}
		media := readProviderMedia(&p, p.Available())
		embeds := gateway.EmbeddingListed(p)
		for _, k := range mediaKinds {
			if (k.kind == catalog.ServesTranscription || k.kind == catalog.ServesSpeech) && p.ServesNone() {
				continue
			}
			for _, item := range media.groups[k.kind] {
				if item.ID == "" || media.hidden[mediaKey{k.field, item.ID}] || k.kind == catalog.ServesEmbedding && !embeds(item.ID) {
					continue
				}
				if _, off := provider.ModelDisabled(&p, item.ID); off {
					continue
				}
				byKind[k.kind] = append(byKind[k.kind], globalAgentModel{
					Item:     widgets.Item{ID: p.ID + "/" + item.ID, Name: cmp.Or(item.Name, item.ID), Note: p.Shown()},
					provider: p.ID, icon: p.Icon, model: item.ID, kind: k.kind,
				})
			}
		}
	}
	if len(byKind) == 0 {
		return nil
	}
	l.kinds = []widgets.NamedValue{{Name: "全部类型"}}
	if len(l.models) > 0 {
		l.kinds = append(l.kinds, widgets.NamedValue{Name: "聊天模型", Value: gatewayChat})
	}
	distinct := make(map[string]bool, len(l.models))
	for _, m := range l.models {
		distinct[m.ID] = m.listed()
	}
	for _, k := range mediaKinds {
		rows := byKind[k.kind]
		if len(rows) == 0 {
			continue
		}
		l.kinds = append(l.kinds, widgets.NamedValue{Name: k.title, Value: k.kind})
		l.folded[rows[0].sectionKey()] = len(rows) > 6
		for _, m := range rows {
			m.title = k.title
			// Decisions and chat can have the very same request ID.
			if !distinct[m.ID] {
				l.shown++
			}
			distinct[m.ID] = true
			l.models = append(l.models, m)
		}
	}
	l.total = len(distinct)
	return nil
}

func (l *globalAgentModels) retainFilter(old *globalAgentModels) {
	l.query, l.mode, l.rows, l.exact = old.query, old.mode, old.rows, old.exact
	for key, closed := range old.folded {
		l.folded[key] = closed
	}
	if slices.ContainsFunc(l.kinds, func(k widgets.NamedValue) bool { return k.Value == old.kind }) {
		l.kind = old.kind
	}
	l.rebuild()
}
