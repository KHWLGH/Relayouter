package connections

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (v *providerEditor) addProvider(ctx context.Context) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	draft, err := v.submittedDraft()
	if err != nil {
		return "", "", err
	}
	p, err := v.providerWithDraft(true, draft)
	if err != nil {
		return "", "", err
	}
	keySettingsMu.Lock()
	if err := ctx.Err(); err != nil {
		keySettingsMu.Unlock()
		return "", "", err
	}
	id, err := addWithModelIdentity(p)
	keySettingsMu.Unlock()
	if err != nil {
		return "", "", providerSaveError(err)
	}
	// Add may have chosen a free ID. From this point a retry would create
	// a second provider, so report any incomplete work on the saved one.
	note := addedProviderNotice(ctx, id, &p, draft.fetched != nil)
	if !draft.dirty() {
		return id, note, nil
	}
	if err := draft.afterAdd(ctx, id, &p); err != nil {
		if len(draft.view.preferences) != 0 || draft.view.media.hasKindEdits() {
			note += i18n.T("，模型设置未完全同步，请打开已添加的供应商核对")
		} else {
			note += "，模型列表未完全同步，请重新拉取"
		}
	}
	return id, note, nil
}

// Preview uses the same validated endpoints, headers, proxy and key list as
// Save, without writing an icon, registering a provider or contacting a host.
func (v *providerEditor) proposedProvider(save bool) (provider.Provider, error) {
	var draft *providerModelDraft
	if save {
		var err error
		if draft, err = v.submittedDraft(); err != nil {
			return provider.Provider{}, err
		}
	}
	return v.providerWithDraft(save, draft)
}

func (v *providerEditor) submittedDraft() (*providerModelDraft, error) {
	if v.modelPanel == nil {
		return newProviderModelDraft(ProviderInfo{}), nil
	}
	draft := v.modelPanel.draft.clone()
	if input := strings.TrimSpace(v.modelPanel.input); input != "" {
		if err := draft.addInput(input); err != nil {
			return nil, err
		}
	}
	return draft, nil
}

func (v *providerEditor) providerWithDraft(save bool, draft *providerModelDraft) (provider.Provider, error) {
	p := *v.before
	p.ID = strings.TrimSpace(v.id)
	keys := provider.SplitKeys(v.key)
	if len(keys) > 0 {
		if p.IsVertex() && len(keys) > 1 {
			return p, errors.New("Vertex 仅支持一把 API Key")
		}
		p.Key = keys[0]
		for _, key := range keys[1:] {
			p.Keys = append(p.Keys, provider.KeyAccount{Key: key})
		}
	}
	if err := v.applyForm(&p, save); err != nil {
		return p, err
	}
	if save && draft != nil && draft.dirty() {
		if err := draft.applyNew(&p); err != nil {
			return p, err
		}
	}
	return p, nil
}

func addedProviderNotice(ctx context.Context, id string, submitted *provider.Provider, reviewed bool) string {
	added := "已添加供应商"
	if id != requestedProviderID(*submitted) {
		added += i18n.F("，已自动分配 ID %s", id)
	}
	if len(submitted.Models) == 0 && len(submitted.Keys) == 0 {
		return added
	}
	p, err := provider.Find(id)
	if err != nil || !sameAddedTarget(id, p, submitted) {
		return added + "，配置已变化，请检查自选和密钥模型"
	}
	note := added
	// Join only the explicit picks, before a vendor list can add models.
	if _, err := provider.JoinPicks(*p, nil); err != nil {
		note += "，未能同步客户端自选"
	}
	// A confirmed preview already contains every key's model partition.
	// FetchNewKeys publishes directly, bypassing that review altogether.
	if reviewed || len(p.Keys) == 0 || p.Off || !p.Ready() || !p.ListAsks() {
		return note
	}
	if ctx.Err() != nil {
		return note + "，已取消模型拉取"
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	ctx, read := provider.CountKeysRead(ctx)
	models, err := p.FetchNewKeys(ctx, map[string]map[string]bool{id: {}})
	if err != nil || len(models) == 0 {
		note += "，未取得模型列表，可重新拉取"
	} else {
		note += fmt.Sprintf("，读取 %d 个模型", len(models))
	}
	if read.Unread > 0 {
		note += fmt.Sprintf("，%d/%d 把密钥未读", read.Unread, read.Keys)
	}
	return note
}

// Magpie normalizes API paths, derives related endpoints and removes
// duplicate alternates at Save. Only contact origins the form supplied.
func sameAddedTarget(id string, live, submitted *provider.Provider) bool {
	if submitted == nil || live.ID != id || live.Hidden || live.Forgot || live.Account != nil ||
		live.Preset != submitted.Preset || live.Key != submitted.Key || !slices.Equal(live.Keys, submitted.Keys) ||
		!sameSavedSelection(live, submitted) || !maps.Equal(live.Contexts, submitted.Contexts) {
		return false
	}
	if live.Proxy != submitted.Proxy || live.ModelsURL != submitted.ModelsURL || live.ListOff != submitted.ListOff ||
		!maps.Equal(live.Headers, submitted.Headers) || len(live.AccountProxies) != 0 || len(live.Resolve) != 0 {
		return false
	}
	// A custom relay can host different tenants at the same origin.
	// Base strips pasted endpoint suffixes just as Save does. Azure and
	// presets derive their own paths from the resource or preset instead.
	if submitted.Preset == "" && !submitted.IsAzure() {
		for _, api := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic, provider.Gemini} {
			if base := submitted.Base(api); base != "" && base != live.Base(api) {
				return false
			}
		}
	}
	urls := func(p *provider.Provider) []string {
		return []string{p.Chat, p.Responses, p.Anthropic, p.Gemini, p.Decide, p.Decisions, p.MediaURL}
	}
	origins := map[string]bool{}
	for _, raw := range urls(submitted) {
		if origin := balanceOrigin(raw); origin != "" {
			origins[origin] = true
		}
	}
	for _, raw := range urls(live) {
		if raw != "" && !origins[balanceOrigin(raw)] {
			return false
		}
	}
	for _, raw := range submitted.Addresses {
		if origin := balanceOrigin(raw); origin != "" {
			origins[origin] = true
		}
	}
	for _, raw := range live.Addresses {
		if !origins[balanceOrigin(raw)] {
			return false
		}
	}
	return true
}
