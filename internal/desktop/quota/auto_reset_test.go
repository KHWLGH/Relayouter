package quota

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestQuotaResetPolicy(t *testing.T) {
	root := testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	token := func(body string) string {
		return "fixture." + base64.RawURLEncoding.EncodeToString([]byte(body)) + ".test"
	}
	id := token(`{"email":"sample@test.invalid","https://api.openai.com/auth":{"chatgpt_plan_type":"pro","chatgpt_account_id":"fixture"}}`)
	access := token(fmt.Sprintf(`{"exp":%d}`, time.Now().Add(time.Hour).Unix()))
	auth := fmt.Sprintf(`{"auth_mode":"chatgpt","tokens":{"id_token":%q,"access_token":%q,"account_id":"fixture"}}`, id, access)
	if err := os.WriteFile(filepath.Join(root, "auth.json"), []byte(auth), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "models_cache.json"), []byte(`{"models":[{"slug":"gpt-5.5","display_name":"GPT-5.5","visibility":"list","priority":1}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MAGPIE_NO_ACCOUNTS", "0")
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
	q := provider.SubscriptionQuota{Provider: "codex", User: "sample@test.invalid"}
	target := allowance.CapTarget{ID: provider.LoginID("codex", q.User), Ref: q.User}
	p := &capPanel{card: q, target: target}
	saved, err := p.read()
	if err != nil {
		t.Fatal(err)
	}
	p.saved = saved
	updated, err := p.save(t.Context(), provider.QuotaWindow{}, capRule{shareCap, 89.9})
	if err != nil || updated.All != 89.9 {
		t.Fatal("could not save the subscription account cap", err)
	}
	if provider.CodexAutoReset(q.User) {
		t.Fatal("automatic reset must start disabled")
	}
	h := &capTestHost{t: t}
	d := &Dashboard{Runtime: &core.Runtime{}, Host: h}
	d.autoResetOptions(q, target)
	options := h.sheet
	v := capTestView(options)
	if strings.Contains(strings.Join(v.Texts(), ""), q.User) || !v.HasText("提前 30 分钟") {
		t.Fatal("incorrect account mask or lead", v.Texts())
	}
	clickCap(t, v, "周额度耗尽")
	if provider.CodexAutoReset(q.User) || h.sheet.Submit != "确认开启" || !capTestView(h.sheet).HasText("无法撤回") {
		t.Fatal("enabled without consent")
	}
	save := func(week, expiring bool) {
		t.Helper()
		value, err := h.sheet.Apply(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		h.sheet.Success(value)
		if w, e := provider.CodexAutoResetWhen(q.User); w != week || e != expiring {
			t.Fatal("incorrect reset case", w, e)
		}
		v.Frame()
	}
	save(true, false)
	clickCap(t, v, "重置卡即将过期")
	save(true, true)
	clickCap(t, v, "周额度耗尽")
	save(false, true)
	clickCap(t, v, "重置卡即将过期")
	if err := provider.SetCodexResetLead(90); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || !provider.CodexAutoReset(q.User) {
		t.Fatal("stale policy accepted", err)
	}
	q.From = "remote"
	if canSetAutoReset(q, target) {
		t.Fatal("remote account exposed automatic reset")
	}
}
