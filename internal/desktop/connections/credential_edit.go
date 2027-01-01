package connections

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

type credentialDraft struct {
	mode, name, value, protocol string
}

func (d *Manager) addUpstreamKey(p ProviderInfo) {
	d.keyEntry(p, nil)
}

func (d *Manager) replaceKey(p ProviderInfo, k provider.KeyInfo) {
	d.keyEntry(p, &k)
}

func (d *Manager) keyEntry(p ProviderInfo, replace *provider.KeyInfo) {
	draft := credentialDraft{mode: "单把添加"}
	var bulk string
	s := &core.Sheet{Title: "添加上游密钥   /   " + p.Name, Submit: "添加", Success: d.Tell, Back: true}
	if replace != nil {
		s.Title, s.Submit = "替换密钥", "替换"
	}
	s.Dirty = func() bool {
		value := strings.TrimSpace(draft.value)
		if replace != nil {
			return value != "" && provider.KeyID(value) != replace.ID
		}
		return value != "" || strings.TrimSpace(bulk) != "" || strings.TrimSpace(draft.name) != "" || draft.protocol != ""
	}
	s.Body = func(c *ui.Context) {
		widgets.KeyValue(c, "发送到", p.DisplayHost())
		if replace != nil {
			widgets.KeyValue(c, replace.Shown(), replace.Masked)
			widgets.Input(c, "新密钥", "输入替换后的 API Key", &draft.value).Password()
			return
		}
		widgets.Row(c, 44).Children(func() {
			widgets.ChoiceBar(c, "添加方式", draft.mode, widgets.Values([]string{"单把添加", "批量粘贴"}), false, func(mode string) {
				draft.mode, s.Issue = mode, ""
			})
		})
		if draft.mode == "批量粘贴" {
			widgets.Label(c, fmt.Sprintf("已识别 %d 把密钥，自动跳过重复项", len(provider.SplitKeys(bulk))), 13, widgets.Body).MarginBottom(8)
			ui.TextArea(c.Key("批量 API Key"), &bulk).Password().Label(i18n.T("批量 API Key")).
				Placeholder(i18n.T("每行一把，也可用逗号、分号或空格分隔")).FillWidth().Height(115).
				Padding(10).Border(1, widgets.Line).Background(widgets.Soft).Radius(5)
		} else {
			widgets.Input(c, "名称", "选填", &draft.name)
			widgets.Input(c, "API Key", "输入新的密钥", &draft.value).Password()
		}
		widgets.NamedChoice(c, "协议", &draft.protocol, keyProtocols)
	}
	s.Apply = func(ctx context.Context) (string, error) {
		input := draft
		if input.mode == "批量粘贴" {
			input.value = bulk
		}
		return input.save(ctx, magpieapi.Local, p, replace)
	}
	s.Dismiss = func() { draft, bulk = credentialDraft{}, "" }
	d.Host.PromptSheet(s)
}

// Use the original management actions so a rotation releases the old
// gateway rest and additions get the models each new key serves.
func (draft credentialDraft) save(ctx context.Context, client magpieapi.Client, p ProviderInfo, replace *provider.KeyInfo) (string, error) {
	value := strings.TrimSpace(draft.value)
	if value == "" {
		return "", errors.New("请输入密钥")
	}
	bulk := replace == nil && draft.mode == "批量粘贴"
	if !bulk && strings.ContainsAny(value, "\r\n") {
		return "", errors.New("一次只能填写一把密钥，添加多把请使用批量粘贴")
	}
	if !slices.ContainsFunc(keyProtocols, func(option widgets.NamedValue) bool { return option.Value == draft.protocol }) {
		return "", errors.New("请选择支持的协议")
	}
	live, err := currentKeyProvider(p)
	if err != nil {
		return "", err
	}
	input := map[string]string{"id": p.ID, "key": value}
	action, message := "add", "已添加密钥"
	switch {
	case replace != nil:
		if !slices.ContainsFunc(live.KeyList(), func(k provider.KeyInfo) bool { return sameKey(k, *replace) }) {
			return "", core.ErrChanged
		}
		if provider.KeyID(value) == replace.ID {
			return "已保存密钥", nil
		}
		action, message = "replace", "已替换密钥"
		input["ref"] = replace.ID
	case bulk:
		keys := provider.SplitKeys(value)
		if len(keys) == 0 {
			return "", errors.New("请至少输入一把密钥")
		}
		known := make(map[string]bool, len(live.Keys)+1)
		for _, key := range live.KeyList() {
			known[key.ID] = true
		}
		if !slices.ContainsFunc(keys, func(key string) bool { return !known[provider.KeyID(key)] }) {
			return "", fmt.Errorf("这 %d 把密钥均已存在", len(keys))
		}
		action = "import"
		input["protocol"] = draft.protocol
	default:
		input["name"], input["protocol"] = strings.TrimSpace(draft.name), draft.protocol
	}
	if !bulk && live.HasKey(value) {
		return "", errors.New("供应商已有这把密钥")
	}
	var result struct{ Added, Had int }
	if err := client.Call(ctx, "keys/"+action, nil, input, &result); err != nil {
		return "", errors.New("密钥保存失败，请刷新后核对密钥列表")
	}
	if bulk {
		message = fmt.Sprintf("已添加 %d 把密钥，跳过已有的 %d 把", result.Added, result.Had)
	}
	return message, nil
}

func canRemoveKeys(p ProviderInfo, keys []provider.KeyInfo) bool {
	gone := make(map[string]bool, len(keys))
	for _, k := range keys {
		gone[k.ID] = true
	}
	return len(gone) > 0 && slices.ContainsFunc(p.Keys, func(k provider.KeyInfo) bool {
		return k.On && !gone[k.ID]
	})
}

func (d *Manager) confirmKeyRemovals(p ProviderInfo, keys []provider.KeyInfo) {
	if !canRemoveKeys(p, keys) {
		d.Tell(lastKeyHint)
		return
	}
	names := make([]string, 0, len(keys))
	for _, k := range keys {
		name := k.Masked
		if k.Name != "" {
			name = k.Name + "   " + k.Masked
		}
		names = append(names, name)
	}
	note := i18n.F("从 %s 移除以下 %d 把密钥。\n\n%s", p.Name, len(keys), strings.Join(names, "\n"))
	d.Host.Confirm("移除密钥", note, "移除", func() error {
		return removeUpstreamKeys(d.Ctx, magpieapi.Local, p, keys)
	})
}

func removeUpstreamKeys(ctx context.Context, client magpieapi.Client, p ProviderInfo, keys []provider.KeyInfo) error {
	if !canRemoveKeys(p, keys) {
		return errors.New(lastKeyHint)
	}
	if err := currentKeyList(p); err != nil {
		return err
	}
	action := "remove"
	input := map[string]any{"id": p.ID}
	if len(keys) == 1 {
		input["ref"] = keys[0].ID
	} else {
		refs := make([]string, 0, len(keys))
		for _, k := range keys {
			refs = append(refs, k.ID)
		}
		action, input["refs"] = "remove-many", refs
	}
	var result struct{ Removed int }
	if err := client.Call(ctx, "keys/"+action, nil, input, &result); err != nil {
		return errors.New("密钥移除失败，请刷新后核对密钥列表")
	}
	if len(keys) > 1 && result.Removed != len(keys) {
		return core.ErrChanged
	}
	return nil
}
