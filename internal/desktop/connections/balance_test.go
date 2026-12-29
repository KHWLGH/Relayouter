package connections

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/fx"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func balanceProvider(t *testing.T, id string) *provider.Provider {
	t.Helper()
	p, err := provider.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func localExchangeRate(t *testing.T) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"rates":{"CNY":7}}`)
	}))
	fx.Settle()
	fx.Reset()
	restore := fx.SetRateURL(server.URL)
	t.Cleanup(func() {
		fx.Settle()
		restore()
		fx.Reset()
		server.Close()
	})
}

func balanceTester(sheet *core.Sheet) *ui.Tester {
	widgets.LoadDesign()
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).FillWidth().Children(func() { sheet.Body(c) })
	}, 454, 790)
}

func TestBalanceQuery(t *testing.T) {
	testenv.IsolateAccounts(t)
	const key, token = "synthetic-key-1111", "synthetic-token-2222"
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/credit":
			if r.Method != "POST" || r.Header.Get("Authorization") != token {
				t.Error("expected the balance token and POST")
			}
			fmt.Fprint(w, `{"data":{"quota":6250000}}`)
		case "/key":
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+key {
				t.Error("expected GET with the selected API key")
			}
			fmt.Fprint(w, `{"data":{"balance":7.5}}`)
		case "/refused":
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprintf(w, `{"message":"%s %s"}`, key, token)
		case "/echo":
			fmt.Fprintf(w, `{"data":{"balance":"%s"}}`, key)
		default:
			t.Errorf("unexpected query %q", r.URL.Path)
		}
	}))
	defer server.Close()
	p := provider.Provider{ID: "local-wallet", Name: "Local", Key: key, Chat: server.URL + "/v1", NoBalanceProbe: true}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	prior := balanceProvider(t, p.ID)
	v, err := balanceDraftOf(prior)
	if err != nil {
		t.Fatal(err)
	}
	v.address, v.field, v.token, v.method, v.minutes = server.URL+"/credit", "$data.quota / 500000", token, "POST", "60"
	got, err := v.test(t.Context(), prior)
	if err != nil || got != "$12.50" || hits.Load() != 1 {
		t.Fatal("failed preview", got, err)
	}
	if balanceProvider(t, p.ID).BalanceURL != "" {
		t.Fatal("testing wrote the draft")
	}
	other := *prior
	other.Name = "Renamed"
	if err := provider.Save(other); err != nil {
		t.Fatal(err)
	}
	if _, err = v.save(t.Context(), prior); err != nil {
		t.Fatal(err)
	}
	if _, err = v.test(t.Context(), prior); !errors.Is(err, core.ErrChanged) || hits.Load() != 1 {
		t.Fatal("stale test sent a request", err)
	}
	saved := balanceProvider(t, p.ID)
	if saved.Name != "Renamed" || saved.BalanceToken != token || saved.BalanceEvery != 60 || saved.BalanceURL != v.address || saved.BalanceMethod != "POST" {
		t.Fatal("balance query changed unrelated settings or lost fields")
	}
	// Exercise the same targeted refresh and cached snapshots as the tray.
	read := allowance.Load(t.Context(), nil, true, &provider.SubscriptionQuota{Provider: p.ID})
	matched := false
	for _, card := range read.Cards {
		if card.Provider == p.ID && card.Balance == "$12.50" && card.Error == "" {
			matched = true
		}
	}
	if !matched || hits.Load() != 2 {
		t.Fatal("missing credit in refreshed quota snapshot", hits.Load())
	}
	d := Manager{Runtime: &core.Runtime{}}
	sheet, err := d.balanceQuerySheet(t.Context(), saved)
	if err != nil {
		t.Fatal(err)
	}
	tt := balanceTester(sheet)
	if texts := strings.Join(tt.Texts(), " "); strings.Contains(texts, key) || strings.Contains(texts, token) {
		t.Fatal("form exposed a stored credential")
	}
	if err := tt.Click("跟随全局"); err != nil {
		t.Fatal(err)
	}
	if _, err := sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	current := balanceProvider(t, p.ID)
	if current.BalanceEvery != 0 || current.BalanceToken != token {
		t.Fatal("interval edit forgot the saved token")
	}
	v, err = balanceDraftOf(current)
	if err != nil || v.token != "" {
		t.Fatal("stored token entered the draft")
	}
	v.address = "https://other.invalid/credit"
	if _, err := v.resolve(current); err == nil {
		t.Fatal("silently sent a stored token to another host")
	}
	v.address, v.method, v.clear, v.field = server.URL+"/key", "GET", true, "$data.balance"
	if got, err := v.test(t.Context(), current); err != nil || got != "$7.50" {
		t.Fatal("clear token preview", got, err)
	}
	if _, err := v.save(t.Context(), current); err != nil {
		t.Fatal(err)
	}
	current = balanceProvider(t, p.ID)
	if current.BalanceToken != "" || current.Key != key {
		t.Fatal("clear did not remove only the stored token")
	}
	for _, path := range []string{"/refused", "/echo"} {
		v.address, v.field = server.URL+path, "data.balance"
		got, err := v.test(t.Context(), current)
		if err == nil || got != "" || strings.Contains(err.Error(), key) || strings.Contains(err.Error(), token) {
			t.Fatal("invalid provider response reached the panel")
		}
	}
	v.address, v.probe = "", false
	if _, err := v.save(t.Context(), current); err != nil {
		t.Fatal(err)
	}
	current = balanceProvider(t, p.ID)
	if current.BalanceURL != "" || current.BalancePath != "" || !current.NoBalanceProbe {
		t.Fatal("did not remove custom balance query")
	}
}

func TestBalanceGuards(t *testing.T) {
	testenv.IsolateAccounts(t)
	p := provider.Provider{ID: "checks", Name: "Checks", Key: "sample-fake-api-key", Chat: "http://127.0.0.1:1/v1"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	prior := balanceProvider(t, p.ID)
	v, err := balanceDraftOf(prior)
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{"file:///credit", "http://a:b@localhost", "https://example.invalid/credit?key=private", "https://example.invalid/" + p.Key} {
		v.address = addr
		if _, err := v.resolve(prior); err == nil {
			t.Fatal("unsafe address accepted")
		}
		copy := *prior
		copy.BalanceURL = addr
		if _, err := balanceDraftOf(&copy); err == nil {
			t.Fatal("private address in input")
		}
	}
	v.address = "http://127.0.0.1:1/credit"
	for _, mins := range []string{"-1", "1441", "1.5", "none"} {
		v.minutes = mins
		if _, err := v.resolve(prior); err == nil {
			t.Fatal("invalid interval", mins)
		}
	}
	v.minutes = "1440"
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := v.test(ctx, prior); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := v.save(ctx, prior); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := provider.AddKey(p.ID, "Backup", "sample-fake-api-2", provider.Chat); err != nil {
		t.Fatal(err)
	}
	if _, err := v.save(t.Context(), prior); !errors.Is(err, core.ErrChanged) {
		t.Fatal("changed credentials not detected", err)
	}
}

func TestBalancePanelEndpoints(t *testing.T) {
	const key = "fixture-primary-key"
	for _, tc := range []struct {
		name, keyPath, accountPath, token, auth, keyBody, accountBody string
	}{
		{"new-api", "/api/usage/token", "/api/user/self", "fixture-access", "fixture-access",
			`{"success":true,"data":{"unlimited_quota":true,"total_available":-5,"user_quota":{"total_available":500000,"subscription_available":750000}}}`,
			`{"success":true,"data":{"quota":4000000}}`},
		{"sub2api", "/v1/usage", "/api/v1/user/profile", "eyJfixture.payload.signature", "Bearer eyJfixture.payload.signature",
			`{"remaining":2.5}`, `{"data":{"balance":8}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			base := detectServer(t, func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if r.Method != http.MethodGet {
					t.Error("account query inherited an unrelated POST")
				}
				switch r.URL.Path {
				case tc.keyPath:
					if r.Header.Get("Authorization") != "Bearer "+key {
						t.Error("key query lost bearer authorization")
					}
					fmt.Fprint(w, tc.keyBody)
				case tc.accountPath:
					if r.Header.Get("Authorization") != tc.auth || tc.name == "new-api" && r.Header.Get(provider.NewAPIUserHeader) != "123" {
						t.Error("incorrect account headers")
					}
					fmt.Fprint(w, tc.accountBody)
				default:
					t.Error("unexpected panel request")
				}
			})
			p := provider.Provider{ID: tc.name, Name: "Panel", Chat: base + "/v1", Key: key,
				BalanceURL: base + tc.keyPath, BalanceMethod: "POST", BalancePath: "$old"}
			if tc.name == "new-api" {
				p.Headers = map[string]string{provider.NewAPIUserHeader: "123"}
			}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			before := balanceProvider(t, p.ID)
			d := Manager{Runtime: &core.Runtime{}}
			s, err := d.balanceQuerySheet(t.Context(), before)
			if err != nil {
				t.Fatal(err)
			}
			tt := balanceTester(s)
			if err := tt.Click("输入余额令牌"); err != nil {
				t.Fatal(err)
			}
			tt.Type(tc.token)
			if _, err = s.Apply(t.Context()); err == nil || !strings.Contains(err.Error(), tc.accountPath) || hits.Load() != 0 {
				t.Fatal("saved incompatible token and endpoint")
			}
			if err := tt.Click("改用账号余额接口"); err != nil {
				t.Fatal(err)
			}
			if _, err = s.Apply(t.Context()); err != nil {
				t.Fatal(err)
			}
			account := balanceProvider(t, p.ID)
			if account.BalanceURL != base+tc.accountPath || account.BalancePath != "" || account.BalanceMethod != "" || account.Key != key {
				t.Fatal("switch did not use the panel's default field and method")
			}
			v, err := balanceDraftOf(account)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := v.test(t.Context(), account); err != nil || got != "$8.00" {
				t.Fatal("account balance", got, err)
			}
			v.clear = true
			if got, err := v.test(t.Context(), account); err != nil || got != "$2.50" || hits.Load() != 2 {
				t.Fatal("key fallback", got, err)
			}
			v.address, v.clear, v.token = p.BalanceURL, false, "Bearer "+key
			if _, err := v.resolve(account); err != nil {
				t.Fatal("primary key mistaken for an account token", err)
			}
		})
	}
}

func TestBalanceInterruptedAndRefused(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var hits atomic.Int32
	base := detectServer(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/cancel":
			cancel()
			select {
			case <-r.Context().Done():
			case <-time.After(3 * time.Second):
				t.Error("canceled balance read still running")
			}
		case "/refused":
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"message":"private-reply-429"}`)
		case "/user":
			fmt.Fprint(w, `{"success":false,"message":"New-Api-User missing private-reply"}`)
		case "/limit":
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
		case "/changed":
			p, err := provider.Find("stale-balance")
			if err != nil {
				t.Error(err)
				return
			}
			p.Key = "replacement-key"
			if err := provider.Save(*p); err != nil {
				t.Error(err)
			}
			fmt.Fprint(w, `{"balance":25}`)
		default:
			t.Error("unexpected request")
		}
	})
	p := provider.Provider{ID: "stale-balance", Name: "Fixture", Key: "fixture-primary", Chat: base + "/v1"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	before := balanceProvider(t, p.ID)
	v, err := balanceDraftOf(before)
	if err != nil {
		t.Fatal(err)
	}
	v.field, v.address = "$balance", base+"/%66ixture-primary"
	if _, err := v.resolve(before); err == nil {
		t.Fatal("accepted encoded credential in the address")
	}
	v.address = base + "/cancel"
	if got, err := v.test(ctx, before); got != "" || !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost", err)
	}
	for _, tc := range []struct{ path, want string }{
		{"/refused", "拒绝访问"}, {"/user", "用户 ID"}, {"/limit", "限流"}, {"/limit", "限流"},
	} {
		v.address = base + tc.path
		got, err := v.test(t.Context(), before)
		if got != "" || err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private-reply") {
			t.Fatal("unsafe or misleading refusal", tc.path, err)
		}
	}
	if hits.Load() != 4 {
		t.Fatal("ignored retry delay")
	}
	v.address = base + "/changed"
	if got, err := v.test(t.Context(), before); got != "" || !errors.Is(err, core.ErrChanged) {
		t.Fatal("published a reading for a superseded key", err)
	}
}

func TestBalanceAccount(t *testing.T) {
	testenv.IsolateAccounts(t)
	const token = "account-for-this-key"
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/api/user/self" || r.Header.Get("Authorization") != token || r.Header.Get(provider.NewAPIUserHeader) != "1234" {
			t.Error("wrong account credentials or endpoint")
		}
		fmt.Fprint(w, `{"data":{"quota":4000000}}`)
	}))
	defer server.Close()
	p := provider.Provider{ID: "separate", Name: "Account", Key: "other-fake-api-key", Chat: server.URL + "/v1", BalanceURL: server.URL + "/api/usage/token"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	d := Manager{Runtime: &core.Runtime{}}
	info := ProviderInfo{ID: p.ID, Name: p.Name, Host: p.Host()}
	form := func() *core.Sheet {
		live := balanceProvider(t, p.ID)
		return d.balanceAuthSheet(info, live.KeyList()[0], live)
	}
	s := form()
	tt := balanceTester(s)
	if err := tt.Click("输入余额令牌"); err != nil {
		t.Fatal(err)
	}
	tt.Type(token)
	if err := tt.Click("输入用户编号"); err != nil {
		t.Fatal(err)
	}
	tt.Type("1234")
	if _, err := s.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("overwrote new credentials", err)
	}
	read := allowance.Load(t.Context(), nil, true, &provider.SubscriptionQuota{Provider: p.ID})
	found := false
	for _, q := range read.Cards {
		if q.Provider == p.ID && q.Balance == "$8.00" {
			found = true
		}
	}
	if !found || requests.Load() != 1 {
		t.Fatal("new-api account balance was not read", requests.Load())
	}
	s = form()
	tt = balanceTester(s)
	if tt.HasText(token) {
		t.Fatal("stored credential displayed")
	}
	if err := tt.Click("清除已保存的余额令牌"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	live := balanceProvider(t, p.ID)
	if live.Key != p.Key || len(live.KeyBalanceAuth) != 0 {
		t.Fatal("account credential removal changed the original key")
	}
}

type localBalanceHost struct {
	Host
	cached, queried bool
}

func (*localBalanceHost) InvalidateRelated() {}
func (*localBalanceHost) FetchSection(bool)  {}
func (h *localBalanceHost) FetchQuota(ask bool, one *provider.SubscriptionQuota) {
	if ask || one != nil {
		h.queried = true
	} else {
		h.cached = true
	}
}

func TestKeyBalance(t *testing.T) {
	if dir := os.Getenv("RELAYOUTER_ESTIMATE_PROFILE"); dir != "" {
		if settings.Dir() != dir {
			t.Fatal("expected the parent's disposable profile")
		}
		checkEstimatedCard(t, allowance.Load(t.Context(), nil, false, nil))
		return
	}
	testenv.IsolateAccounts(t)
	localExchangeRate(t)
	p := provider.Provider{ID: "metered", Name: "Metered", Key: "synthetic-primary-key", Chat: "http://127.0.0.1:1/v1", Models: []string{"sample"}, NoBalanceProbe: true}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	s := settings.Defaults()
	s.ModelPrices = map[string]settings.ModelPrice{"metered/sample": {Input: new(1.0), Output: new(2.0), CacheRead: new(0.0), CacheWrite: new(0.0)}}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	load := func() *keyBalance {
		t.Helper()
		live := balanceProvider(t, p.ID)
		info := ProviderInfo{ID: live.ID, Name: live.Name, Host: live.Host()}
		b, err := readKeyBalance(info, live.KeyList()[0])
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := load()
	host := &localBalanceHost{}
	d := Manager{Runtime: &core.Runtime{}, Host: host}
	sheet := d.keyBalanceSheet(b)
	tt := balanceTester(sheet)
	if err := tt.Click("输入基础余额"); err != nil {
		t.Fatal(err)
	}
	tt.Type("25.50")
	if err := tt.Click("自动重置 每月"); err != nil {
		t.Fatal(err)
	}
	message, err := sheet.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	sheet.Success(message)
	if !host.cached || host.queried {
		t.Fatal("manual entry should recompute the local estimate only")
	}
	if _, err := sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted stale edit", err)
	}
	b = load()
	if !b.exists || b.before.USD != 25.5 || b.before.Refill == nil || b.before.Refill.Every != provider.RefillMonth || b.estimate.Next == nil {
		t.Fatal("manual amount or schedule not saved")
	}
	initial := b.before.At
	v := b.draft()
	v.every, v.day, v.tab = provider.RefillMonth, "32", "重置周期"
	if _, err := v.save(t.Context(), b); err == nil {
		t.Fatal("invalid refill accepted")
	}
	v.every = ""
	if _, err := v.save(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	b = load()
	if b.before.Refill != nil || !b.before.At.Equal(initial) {
		t.Fatal("changing refill rewrote the amount's timestamp")
	}
	v = b.draft()
	v.tab, v.grant = "限时赠款", "5"
	v.until = time.Now().AddDate(0, 0, -1)
	if _, err := v.save(t.Context(), b); err == nil {
		t.Fatal("past grant accepted")
	}
	v.until = time.Now().AddDate(0, 0, 10)
	if _, err := v.save(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	b = load()
	if len(b.before.Expiring) != 1 || b.estimate.Left == nil || *b.estimate.Left != 30.5 {
		t.Fatal("grant not included in balance")
	}
	rec := usage.Record{Time: time.Now(), Agent: "codex", Provider: p.ID, Model: "sample", ProviderKeyID: b.key.ID, Input: 1_000_000, Status: 200}
	if cost, known := usage.NewCoster()(rec); !known || cost != 1 {
		t.Fatalf("expected a $1 charge, got %v (priced %t), had %d prices", cost, known, len(settings.Load().ModelPrices))
	}
	usage.Append(rec)
	rec.ProviderKeyID = "other"
	usage.Append(rec)
	b = load()
	if b.estimate.Left == nil || *b.estimate.Left != 29.5 || b.estimate.Spent != 1 || len(b.estimate.Expiring) != 1 || b.estimate.Expiring[0].Left == nil || *b.estimate.Expiring[0].Left != 4 {
		t.Fatalf("unexpected key spend, charged %.4f", b.estimate.Spent)
	}
	checkEstimatedCard(t, allowance.Load(t.Context(), nil, true, &provider.SubscriptionQuota{Provider: p.ID}))
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestKeyBalance$")
	cmd.Env = append(os.Environ(), "RELAYOUTER_ESTIMATE_PROFILE="+settings.Dir())
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cold dashboard after restart: %v %s", err, output)
	}
	if _, err := b.update(t.Context(), func(id, key string) error { return provider.RemoveKeyExpiring(id, key, b.before.Expiring[0]) }); err != nil {
		t.Fatal(err)
	}
	b = load()
	if len(b.before.Expiring) != 0 {
		t.Fatal("removed grant is still included")
	}
	if _, err := v.save(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	b = load()
	v = b.draft()
	v.amount, v.currency = "150", "cny"
	if _, err := v.save(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	b = load()
	if b.before.CNY == nil || *b.before.CNY != 150 || len(b.before.Expiring) > 0 {
		t.Fatal("yuan calibration failed")
	}
	// A new live balance API takes precedence on every key. Only the
	// manually calibrated key still has a saved amount to inspect.
	live := balanceProvider(t, p.ID)
	live.BalanceURL = "http://127.0.0.1:1/balance"
	live.Keys = []provider.KeyAccount{{Key: "synthetic-second-key"}}
	if err := provider.Save(*live); err != nil {
		t.Fatal(err)
	}
	catalog, err := ReadProviders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	info := catalog.Sources[p.ID]
	if info.OwnBalance || !info.showKeyBalance(b.key.ID) || info.showKeyBalance(provider.KeyID(live.Keys[0].Key)) {
		t.Fatal("saved amount leaked to a different key")
	}
	b = load()
	if b.available || !b.exists {
		t.Fatal("expected the saved estimate to be read-only")
	}
	if _, err := b.update(t.Context(), func(id, key string) error { return provider.SetKeyOwnBalance(id, key, nil) }); err != nil {
		t.Fatal(err)
	}
	if _, ok := balanceProvider(t, p.ID).KeyOwnBalance(b.key.ID); ok {
		t.Fatal("manual amount not removed")
	}
	for _, q := range allowance.Load(t.Context(), nil, false, nil).Cards {
		if q.Provider == p.ID && q.Estimate != nil {
			t.Fatal("stale card after removal")
		}
	}
}

func checkEstimatedCard(t *testing.T, snap *allowance.Snapshot) {
	t.Helper()
	n := 0
	for _, q := range snap.Display.Cards {
		if q.Provider != "metered" {
			continue
		}
		n++
		if q.Balance != "≈$29.50" || q.Estimate == nil || len(q.BalanceSplit) != 1 ||
			q.BalanceSplit[0].Text != "≈$4.00" || q.BalanceSplit[0].Expires == nil {
			t.Fatal("missing grant or incorrect estimated amount")
		}
	}
	if n != 1 {
		t.Fatalf("expected one estimated card on dashboard, got %d", n)
	}
}
