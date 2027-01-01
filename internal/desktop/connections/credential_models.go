package connections

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Store only model IDs and display metadata in a sheet, never a provider's
// raw keys, login names or the agent's settings.
type credentialModel struct {
	widgets.Item
	available, separate, last bool
	protected                 string
}

type credentialModels struct {
	rows                        []credentialModel
	offered, scope, seen, extra []string
	protectedExtra              map[string]string
	known, all, disabled        bool
}

// Match Magpie's acctOffered, including enabled image and video models.
// Saving only the filtered results in AccountModelsSeen would turn an
// intentional exclusion into a newly available model on the next fetch.
func credentialOffered(p *provider.Provider, cfg *settings.Settings) []widgets.Item {
	available := p.Available()
	avail := func() []catalog.Model { return available }
	seen := map[string]bool{"": true, "*": true}
	var out []widgets.Item
	add := func(m catalog.Model, kind string) {
		if seen[m.ID] {
			return
		}
		seen[m.ID] = true
		name := widgets.Fallback(cfg.ModelNames[p.ID+"/"+m.ID], widgets.Fallback(m.Name, m.ID))
		out = append(out, widgets.Item{ID: m.ID, Name: name, Note: kind})
	}
	for _, m := range p.ExposedOf(available) {
		add(m, "")
	}
	for _, m := range gateway.DrawersOf(*p, avail) {
		if !p.DrawerHidden(m.ID) {
			add(m, "图像")
		}
	}
	for _, m := range gateway.VideomakersOf(*p, avail) {
		if !p.VideomakerHidden(m.ID) {
			add(m, "视频")
		}
	}
	return out
}

func activeCredentials(p *provider.Provider) []string {
	var refs []string
	if p.Account == nil {
		for _, key := range p.KeysOn() {
			refs = append(refs, provider.KeyID(key.Key))
		}
	} else {
		for _, a := range p.AccountsOn() {
			refs = append(refs, strings.ToLower(strings.TrimSpace(a.Account.User)))
		}
	}
	return refs
}

type credentialUse struct {
	client *agent.Agent
	values map[string]string
	pinned bool
}

// Agent discovery may be slow. Finish it before taking the provider write
// lock and before the final read, so a change during detection is visible.
func detectCredentialUsers(ctx context.Context, detect detectAgents) ([]credentialUse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	defer filememo.Hold()()
	defer provider.Hold()()
	clients, err := detect()
	if err != nil {
		return nil, errors.New("部分 Agent 尚未完成检测，请稍后重新打开以确认在用模型")
	}
	users := make([]credentialUse, 0, len(clients))
	for _, a := range clients {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		users = append(users, credentialUse{client: a, values: a.Values()})
	}
	return users, ctx.Err()
}

// Check agent assignments as well as the general pool. A second key
// cannot take over a client bound specifically to the key being edited.
func credentialUsers(p *provider.Provider, ref string, detected []credentialUse) ([]credentialUse, error) {
	identity, err := provider.ResolveAccount(p.ID, ref)
	if err != nil {
		return nil, core.ErrChanged
	}
	var users []credentialUse
	for _, user := range detected {
		id := usage.AgentOf(user.client.ListsFor())
		if !p.ServesAgent(id) {
			continue
		}
		assignment := ""
		for _, key := range provider.AgentAccounts(id) {
			if strings.HasPrefix(key, p.ID+"/") {
				assignment = key
				break
			}
		}
		if assignment != "" && assignment != identity {
			continue
		}
		user.pinned = assignment != ""
		users = append(users, user)
	}
	return users, nil
}

func protectedBy(users []credentialUse, p *provider.Provider, id string, sole bool) string {
	m := globalAgentModel{Item: widgets.Item{ID: p.ID + "/" + id}}
	owner := ""
	if p.Account != nil {
		owner = p.Account.Agent
	}
	for _, user := range users {
		if sole || user.pinned {
			m.protect(user.client, user.values, owner, id)
		}
	}
	return m.usedBy
}

func readCredentialModels(ctx context.Context, p *provider.Provider, ref string, detected []credentialUse) (credentialModels, error) {
	defer filememo.Hold()()
	defer provider.Hold()()
	ref = strings.ToLower(strings.TrimSpace(ref))
	var data credentialModels
	cfg, err := settings.RefChecked()
	if err != nil {
		return data, err
	}
	offered := credentialOffered(p, cfg)
	data.offered = modelIDs(offered)
	data.scope = p.AccountModels[ref]
	data.extra = p.AccountAdded[ref]
	data.seen = p.AccountModelsSeen[ref]
	data.all = p.AccountModelsAll[ref]
	data.disabled = p.ServesNone()
	listed := provider.KeyListed(p.ID, ref)
	data.known = listed != nil
	known, added := modelIDSet(listed), modelIDSet(data.extra)
	refs := activeCredentials(p)
	on := slices.Contains(refs, ref)
	others := slices.DeleteFunc(refs, func(other string) bool { return other == ref })
	otherServes := func(source *provider.Provider, id string) bool {
		return slices.ContainsFunc(others, func(r string) bool { return source.AccountServes(r, id) })
	}
	users, err := credentialUsers(p, ref, detected)
	if err != nil {
		return data, err
	}
	// An addition made only on another credential cannot be acquired by
	// ticking it here. AccountServes knows when the vendor also lists it.
	unrestricted := *p
	unrestricted.AccountModels = nil
	for _, item := range offered {
		if err := ctx.Err(); err != nil {
			return data, err
		}
		id := item.ID
		row := credentialModel{Item: item, available: !data.known || known[id]}
		switch {
		case added[id] || added[p.OwnModelID(id)]:
			row.separate, row.Note = true, "已额外添加"
		case !unrestricted.AccountServes(ref, id):
			row.separate, row.Note = true, "需额外添加"
		case data.known:
			if row.available {
				row.Note = "上次已列出"
			} else {
				row.Note = "上次未列出"
			}
		}
		if on && !row.separate && p.AccountServes(ref, id) {
			row.last = !otherServes(p, id)
			row.protected = protectedBy(users, p, id, row.last)
		}
		data.rows = append(data.rows, row)
	}
	// Keep off-catalog selections visible and removable, but never claim
	// they were offered by the current catalog.
	shown := modelIDSet(data.offered)
	for _, id := range data.scope {
		if !shown[id] {
			data.rows = append(data.rows, credentialModel{Item: widgets.Item{ID: id, Name: id, Note: "原选择 · 暂未列出"}})
		}
	}
	if len(data.extra) > 0 && on {
		without := *p
		without.AccountAdded = maps.Clone(p.AccountAdded)
		delete(without.AccountAdded, ref)
		remaining := modelIDSet(modelIDs(credentialOffered(&without, cfg)))
		data.protectedExtra = map[string]string{}
		for _, id := range data.extra {
			if !shown[id] || remaining[id] && without.AccountServes(ref, id) {
				continue
			}
			if user := protectedBy(users, p, id, !remaining[id] || !otherServes(&without, id)); user != "" {
				data.protectedExtra[id] = user
			}
		}
	}
	return data, ctx.Err()
}

func credentialModelSheet(ctx context.Context, t keyTarget, name string, extra bool, detect detectAgents) (*core.Sheet, error) {
	detected, err := detectCredentialUsers(ctx, detect)
	if err != nil {
		return nil, err
	}
	p, err := t.prepareRouting(ctx)
	if err != nil {
		return nil, err
	}
	initial, err := readCredentialModels(ctx, p, t.ref, detected)
	if err != nil {
		return nil, err
	}
	save := func(ctx context.Context, ids []string) (string, error) {
		users, err := detectCredentialUsers(ctx, detect)
		if err != nil {
			return "", err
		}
		keySettingsMu.Lock()
		defer keySettingsMu.Unlock()
		if err := provider.FileError(); err != nil {
			return "", err
		}
		live, err := t.current(ctx)
		if err != nil {
			return "", err
		}
		now, err := readCredentialModels(ctx, live, t.ref, users)
		if err != nil {
			return "", err
		}
		if !reflect.DeepEqual(now, initial) {
			return "", core.ErrChanged
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if extra {
			for id := range now.protectedExtra {
				if !slices.Contains(ids, id) {
					return "", core.ErrChanged
				}
			}
			return "", providerSaveError(provider.SetAccountAdded(live.ID, t.ref, ids))
		}
		if len(ids) > 0 {
			for _, m := range now.rows {
				if m.protected != "" && !slices.Contains(ids, m.ID) {
					return "", core.ErrChanged
				}
			}
		}
		return "", providerSaveError(provider.SetAccountModels(live.ID, t.ref, ids, now.offered...))
	}
	if extra {
		return initial.extraSheet(t, name, save), nil
	}
	return initial.scopeSheet(t, name, save), nil
}

type saveCredentialModels func(context.Context, []string) (string, error)
