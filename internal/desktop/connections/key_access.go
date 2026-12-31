package connections

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

// TakesKeyAccessKey covers the whole provider. Only Ark's Coding and
// Agent plans actually read usage with an access key (volcPlanOf).
func keyTakesAccess(p *provider.Provider, plan string) bool {
	if !provider.TakesKeyAccessKey(*p) {
		return false
	}
	q := p.WithKey(provider.KeyAccount{Plan: plan})
	if !provider.TakesVolcAccessKey(q) {
		return false
	}
	for _, raw := range []string{q.Chat, q.Anthropic, q.Responses} {
		u, err := url.Parse(raw)
		if err != nil || !strings.HasSuffix(strings.ToLower(u.Host), ".volces.com") {
			continue
		}
		path := strings.TrimSuffix(u.Path, "/") + "/"
		if strings.HasPrefix(path, "/api/coding/") || strings.HasPrefix(path, "/api/plan/") {
			return true
		}
	}
	return false
}

type keyAccessDraft struct {
	mode, id, secret string
}

func (t keyTarget) accessSetting(supported bool, client magpieapi.Client) keySetting {
	saved := t.key.AccessKey != nil
	name := t.keyName()
	v := keyAccessDraft{mode: "edit"}
	note := "跟随供应商"
	choices := []widgets.NamedValue{{Name: "保留"}, {Value: "edit", Name: "更换"}, {Value: "clear", Name: "移除"}}
	if saved {
		v.mode, note = "", "已单独设置"
	}
	if !supported {
		note = "已保留旧设置"
		choices = []widgets.NamedValue{choices[0], choices[2]}
	}
	s := &core.Sheet{Title: "访问密钥", Submit: "保存设置"}
	initial := v
	s.Dirty = func() bool {
		if v.mode != "edit" {
			return v.mode == "clear"
		}
		id := strings.TrimSpace(v.id)
		return strings.TrimSpace(v.secret) != "" || id != "" && (!saved || id != t.key.AccessKey.ID)
	}
	s.Body = func(c *ui.Context) {
		t.heading(c, name)
		widgets.Rule(c)
		if saved {
			providerChoice(c, "独立访问密钥", v.mode, choices, func(mode string) {
				v.mode, s.Issue = mode, ""
			})
		}
		switch v.mode {
		case "edit":
			idHint, secretHint := "AccessKey ID", "Secret Access Key"
			if saved {
				idHint, secretHint = "留空沿用原 ID", "更换 ID 时须同时填写新密钥"
			}
			providerField(c, "访问密钥 ID", idHint, &v.id).Password()
			providerField(c, "Secret Access Key", secretHint, &v.secret).Password()
		case "clear":
			providerHint(c, "保存后移除此密钥的独立 ID 和 Secret，套餐用量查询将跟随供应商。")
		default:
			if !supported {
				providerHint(c, "当前套餐不使用原有访问密钥，可保留或移除。")
			}
		}
		if supported {
			providerHint(c, "仅用于查询火山方舟套餐用量。推理请求继续使用原 API Key。")
		}
	}
	s.Apply = func(ctx context.Context) (string, error) { return t.saveAccess(ctx, client, v) }
	s.Dismiss = func() { v = initial }
	return keySetting{summary: note, sheet: s}
}

func (t keyTarget) saveAccess(ctx context.Context, client magpieapi.Client, v keyAccessDraft) (string, error) {
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
	live, err := t.current(ctx)
	if err != nil {
		return "", err
	}
	old := live.KeyAccessKeys[t.ref]
	var next provider.KeyAccessKey
	input := map[string]any{"id": t.info.ID, "ref": t.ref}
	switch v.mode {
	case "":
		return "已保留原有设置", nil
	case "clear":
		if t.key.AccessKey == nil {
			return "", core.ErrChanged
		}
		input["clear"] = true
	case "edit":
		if !keyTakesAccess(live, t.key.Plan) {
			return "", core.ErrChanged
		}
		id, secret := strings.TrimSpace(v.id), strings.TrimSpace(v.secret)
		next.ID = widgets.Fallback(id, old.ID)
		if next.ID == "" || strings.ContainsFunc(id, unicode.IsSpace) {
			return "", errors.New("请填写有效的访问密钥 ID")
		}
		if secret == "" && next.ID != old.ID || strings.ContainsFunc(secret, unicode.IsSpace) {
			return "", errors.New("请同时填写对应的 Secret Access Key")
		}
		next.Secret = widgets.Fallback(secret, old.Secret)
		if next == old {
			return "已保留原有设置", nil
		}
		// Only new input goes to the handler. A blank ID keeps the saved
		// one, and a changed ID always arrives with its own secret.
		input["accessKeyID"], input["secret"] = id, secret
	default:
		return "", core.ErrChanged
	}
	// Update the expected state on this private copy for read-back only.
	if next.ID == "" {
		t.key.AccessKey = nil
		delete(live.KeyAccessKeys, t.ref)
	} else {
		t.key.AccessKey = &provider.KeyAccessKeyInfo{ID: next.ID, Secret: true}
		if live.KeyAccessKeys == nil {
			live.KeyAccessKeys = make(map[string]provider.KeyAccessKey)
		}
		live.KeyAccessKeys[t.ref] = next
	}
	t.before = t.revision(live)
	return t.result(client.Call(ctx, "keys/accesskey", nil, input, nil))
}
