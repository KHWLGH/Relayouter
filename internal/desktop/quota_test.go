package desktop

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/quota"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func TestResetConfirmationAndReconciliation(t *testing.T) {
	widgets.LoadDesign()
	received := []string{}
	status := http.StatusGatewayTimeout
	reply := provider.ResetOutcome{}
	d := fixture()
	d.AccountAPI.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Provider, User, Credit string }
		if r.Method != "POST" || r.URL.Path != "/api/usage/codex-reset" || json.NewDecoder(r.Body).Decode(&req) != nil || req.Provider != "codex" || req.User != "sample" {
			t.Fatal("unexpected reset request")
		}
		received = append(received, req.Credit)
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(reply)
	})
	expired, valid := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	q := provider.SubscriptionQuota{Provider: "codex", User: "sample", Resets: &provider.ResetCredits{
		Count: 2, Each: []provider.ResetCard{{ID: "a", Until: &valid}, {ID: "b"}},
	}}
	d.ConfirmReset(q)
	tt := ui.NewTester(d.view, minWidth, minHeight)
	if !tt.HasText("2 张") || !tt.HasText("确认消耗 1 张") {
		t.Fatal("reset confirmation must show the available count and action")
	}
	clickOn(t, tt, "取消")
	if d.Dialog != nil || len(received) != 0 {
		t.Fatal("cancelled reset made a request")
	}
	d.ConfirmReset(q)
	tt.Frame()
	clickOn(t, tt, "选择重置卡")
	clickOn(t, tt, "第 2 张  ·  长期有效")
	form := d.Dialog
	msg, err := form.Apply(t.Context())
	if err != nil || !strings.Contains(msg, "核实") || !slices.Equal(received, []string{"b"}) {
		t.Fatalf("uncertain reset must lead to verification: %v %s %v", received, msg, err)
	}
	d.Dialog = nil
	d.QuotaLoading = true
	form.Success(msg)
	if d.RefreshStatus(&q) != "等待刷新" || !d.AwaitingReset(q) {
		t.Fatal("a concurrent cache read dropped the verification")
	}
	d.QuotaLoading = false
	d.DrainQuotaRefresh()
	for _, s := range []provider.SubscriptionQuota{
		{Provider: "codex", User: q.User, ReadAt: &expired},
		{Provider: "codex", User: q.User, ReadAt: &valid, AsOf: &expired},
		{Provider: "codex", User: q.User, ReadAt: &valid, ReadError: "error"},
		{Provider: "codex", User: "other", ReadAt: &valid},
	} {
		d.ReconcileResets([]provider.SubscriptionQuota{s})
		d.ConfirmReset(q)
		if d.Dialog != nil || !d.AwaitingReset(q) || len(received) != 1 {
			t.Fatal("unrelated or cached reading enabled another redemption")
		}
	}
	q.ReadAt = &valid
	d.ReconcileResets([]provider.SubscriptionQuota{q})
	if d.AwaitingReset(q) {
		t.Fatal("a fresh account reading was ignored")
	}
	status = http.StatusOK
	for code, want := range map[string]string{"reset": "已重置 2", "no_credit": "失效", "already_used": "失效", "nothing_to_reset": "保留"} {
		d.ConfirmReset(q)
		reply = provider.ResetOutcome{Code: code, Windows: 2}
		msg, err = d.Dialog.Apply(t.Context())
		if err != nil || !strings.Contains(msg, want) || received[len(received)-1] != "a" {
			t.Fatalf("%s: unexpected response %q, %v", code, msg, err)
		}
		d.PromptSheet(nil)
	}
	q.Resets.Each = []provider.ResetCard{{ID: "old", Until: &expired}}
	d.ConfirmReset(q)
	if d.Dialog != nil {
		t.Fatal("offered an expired credit")
	}
	q.Resets.Count = 0
	d.ConfirmReset(q)
	if d.Dialog != nil {
		t.Fatal("offered an unavailable credit")
	}
}

func TestProviderQuotaNavigation(t *testing.T) {
	d := fixture()
	q := d.Quotas[0]
	d.ProviderTab = "可用模型"
	d.ProviderMenu.Search = "previous"
	d.OpenProvider(q.Provider)
	if d.Section != "03-Providers" || d.ProviderMenu.Selected != q.Provider || d.ProviderMenu.Search != "" || d.ProviderTab != "" {
		t.Fatal("provider shortcut left the old search or model view active")
	}
	d.QuotaQuery = "previous"
	d.QuotaScroll.Y = 275
	d.OpenProviderQuota(q.Provider)
	visible := d.VisibleCards()
	if d.Tab != "额度" || d.QuotaScroll.Y != 0 || len(visible) != 1 || visible[0].Provider != q.Provider {
		t.Fatal("quota shortcut did not show the targeted provider")
	}
	d.Back(false)
	if d.Section != "03-Providers" || d.ProviderMenu.Selected != q.Provider {
		t.Fatal("back lost the selected provider")
	}
	account := stats.AccountID(q.Provider, q.User)
	d.Options.RevealAccounts = false
	if name := d.AccountName(account); name == "" || strings.Contains(name, q.User) {
		t.Fatal("account lookup must respect the current privacy setting")
	}
	d.Options.RevealAccounts = true
	if !strings.Contains(d.AccountName(account), q.User) {
		t.Fatal("account name stayed masked after switching display mode")
	}
}

func TestQuotaAlertNavigation(t *testing.T) {
	d := fixture()
	q := d.Quotas[1]
	d.OpenQuotaAccount(q.Provider, q.User)
	if d.Tab != "额度" || d.QuotaJump != allowance.CardID(q) {
		t.Fatal("notification did not focus the account")
	}
	d.OpenQuotaAccount("new-provider", "new-user")
	if d.QuotaQuery != "new-provider" || d.QuotaJump != "" {
		t.Fatal("notification kept an unrelated account selected")
	}
	for _, kind := range []string{"", "expires", "renews", "lapses"} {
		title, body := quotaNotice(provider.QuotaAlert{Kind: kind, Name: "Local", User: "sensitive@example.test", Used: 90})
		if title == "" || !strings.Contains(body, "Local") || strings.Contains(body, "sensitive") {
			t.Fatal("unexpected public notification text", title, body)
		}
	}
}

func TestQueueAccountRefreshFromTable(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Tab = "额度"
	d.Options.QuotaTable = true
	d.QuotaLoading = true
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	for i := range 2 {
		card := &d.Quotas[i]
		clickOn(t, tt, "刷新额度 "+allowance.CardID(*card))
	}
	for i := range 2 {
		if d.RefreshStatus(&d.Quotas[i]) != "等待刷新" {
			t.Fatal("clicking a second account dropped a pending refresh")
		}
	}
	if !tt.HasText("等待刷新") || d.RefreshStatus(&d.Quotas[2]) != "" {
		t.Fatal("the table should mark only the queued accounts")
	}
}

func TestQuotaCycleNavigation(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	card := d.Quotas[0]
	id := allowance.CardID(card)
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	clickOn(t, tt, "用量 额度")
	clickOn(t, tt, "趋势窗口 "+id+" 5 小时")
	solo := d.QuotaPlot(card, time.Now())
	if solo.Span.To.Sub(solo.Span.From) != 5*time.Hour || d.CardLine[id] != "5 小时" {
		t.Fatal("expected 5h span")
	}
	clickOn(t, tt, "趋势窗口 "+id+" 5 小时")
	both := d.QuotaPlot(card, time.Now())
	if both.Span.To.Sub(both.Span.From) != 7*24*time.Hour || d.CardLine[id] != "" {
		t.Fatal("expected combined weekly span")
	}
	clickOn(t, tt, "prev 额度周期 "+id)
	past := d.QuotaPlot(card, time.Now())
	if past.Picked != 1 || len(past.Lines) != 1 || past.Lines[0].Name != "每周" || !tt.HasText("历史周期 · 期末读数") {
		t.Fatalf("wrong historical card: %d lines, picked %d", len(past.Lines), past.Picked)
	}
	d.QuotaScroll.Y = 57
	tt.Frame()
	clickOn(t, tt, "查看账号请求 "+id)
	if d.Query.Account != stats.AccountID(card.Provider, card.User) || d.Query.Provider != card.Provider || d.Query.Since != past.Span.From.UnixNano() || d.Query.Before != past.Span.To.UnixNano() || d.Query.Period != usage.All {
		t.Fatalf("wrong account range: %+v", d.Query)
	}
	clickOn(t, tt, "后退")
	if d.Tab != "额度" || d.QuotaScroll.Y != 57 || d.QuotaPlot(card, time.Now()).Picked != 1 {
		t.Fatal("lost card or scroll on return")
	}
	clickOn(t, tt, "回到本期 "+id)
	if d.QuotaPlot(card, time.Now()).Historical() {
		t.Fatal("past reading persisted")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("user1@")
	if len(d.VisibleCards()) != 0 {
		t.Fatal("search exposed a hidden account")
	}
	clickOn(t, tt, "显示账号")
	if cards := d.VisibleCards(); len(cards) != 1 || cards[0].Provider != d.Quotas[1].Provider {
		t.Fatalf("account search %q", d.QuotaQuery)
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Key(0, ui.KeyEscape)
	if d.QuotaQuery != "" {
		t.Fatal("search was not cleared")
	}
}

func TestQuotaInlineTrend(t *testing.T) {
	widgets.LoadDesign()
	for _, size := range [][2]int{{defaultWidth, defaultHeight}, {minWidth, minHeight}} {
		d := fixture()
		q := d.Quotas[0]
		key := allowance.CardID(q)
		tt := ui.NewTester(d.view, size[0], size[1])
		clickOn(t, tt, "用量 额度")
		clickOn(t, tt, "表格")
		clickOn(t, tt, "额度窗口 "+key+" 5 小时")
		tt.Frame()
		if !d.TableExpanded[key] || d.CardLine[key] != "5 小时" || d.QuotaPlot(q, time.Now()).Span.To.Sub(d.QuotaPlot(q, time.Now()).Span.From) != 5*time.Hour {
			t.Fatal("the table did not open the selected short window")
		}
		if _, ok := tt.Find("展开额度 " + key); ok {
			t.Fatal("a duplicate card header appeared under the row")
		}
		clickOn(t, tt, "额度窗口 "+key+" 5 小时")
		if d.CardLine[key] != "" || !d.TableExpanded[key] {
			t.Fatal("the active window did not switch back to all")
		}
		clickOn(t, tt, "额度详情 "+key)
		if d.TableExpanded[key] {
			t.Fatal("the row did not collapse")
		}
	}
}

func TestQuotaTableAndLayout(t *testing.T) {
	now := time.Now()
	reset := now.Add(time.Hour)
	q := provider.SubscriptionQuota{Provider: "p", Name: "Plus", User: "user1", Windows: []provider.QuotaWindow{
		{Name: "5 hours", Period: 18000, ResetsAt: &reset, Used: 20},
		{Name: "5 hours", Pool: "Beta", Period: 18000, ResetsAt: &reset, Used: 40},
	}}
	cards := []provider.SubscriptionQuota{q}
	for i, user := range []string{"user2", "off", "expired", "unknown"} {
		card := q
		card.User = user
		card.Windows = slices.Clone(q.Windows[:1])
		card.Windows[0].Used = 65
		switch i {
		case 1:
			card.Off = true
		case 2:
			card.Windows[0].ResetsAt = &now
		case 3:
			card.Windows[0].NotReadSince = &now
		}
		cards = append(cards, card)
	}
	d := newDesktop()
	d.Quotas = cards
	columns := allowance.QuotaColumns(cards, 3)
	if len(columns) != 1 || columns[0] != "5 小时" {
		t.Fatal(columns)
	}
	for i, want := range []string{"user1", "user2", "user1"} {
		d.SortQuota(columns[0])
		groups := d.QuotaRows(cards, columns, now)
		if len(groups) != 1 || len(groups[0].Accounts) != 5 || groups[0].Accounts[0].Quota.User != want {
			t.Fatalf("sort %d failed", i)
		}
		cell := groups[0].Cells[0]
		if cell.Samples != 2 || cell.Share != 58 {
			t.Fatalf("average includes unavailable accounts: %+v", cell)
		}
	}
	if d.QuotaSort != "" || len(d.MakeQuotaRow(q, columns, now).Cells[0].Windows) != 2 {
		t.Fatal("lost one of the pools or did not restore order")
	}
	d.Options.QuotaUsed = true
	if got := d.QuotaRows(cards, columns, now)[0].Cells[0].Share; got != 53 {
		t.Fatalf("used = %v", got)
	}
	d.prefFile = filepath.Join(t.TempDir(), "window.json")
	key := allowance.CardID(q)
	d.MoveCard(q, 1)
	d.ToggleCard(key)
	d.Options.HiddenCards = []string{key}
	d.SaveLayout()
	if len(d.VisibleCards()) != 4 || d.OrderedCards()[1].User != q.User {
		t.Fatal("hide or reorder failed")
	}
	d.ShowHiddenCards = true
	if len(d.VisibleCards()) != 5 {
		t.Fatal("could not restore hidden cards")
	}
	saved, err := os.ReadFile(d.prefFile)
	if err != nil || strings.Contains(string(saved), q.User) || !strings.Contains(string(saved), key) {
		t.Fatal("layout should store opaque ids only")
	}
}

func TestQuotaPlanAndKeyVisibility(t *testing.T) {
	plan := provider.SubscriptionQuota{Provider: "p", User: "same name", Key: "key-a", Plan: "Pro", Windows: []provider.QuotaWindow{
		{Name: "monthly", Amount: 30, Limit: 100, Unit: "USD"}, {Name: "daily", Used: 12},
	}}
	otherPlan := plan
	otherPlan.Key = "key-b"
	key := provider.SubscriptionQuota{Provider: "p", User: plan.User, Key: plan.Key, Balance: "$49"}
	otherKey := key
	otherKey.Key, otherKey.Balance = otherPlan.Key, "$70"
	raw := []provider.SubscriptionQuota{plan, otherPlan, otherKey, key}
	d := newDesktop()
	d.Quotas = raw
	d.QuotaDisplay = allowance.PrepareQuotaCards(raw)
	got := d.VisibleCards()
	if len(got) != 2 || got[0].Balance != key.Balance || got[1].Balance != "" || raw[0].Balance != "" || raw[2].Balance != "$70" {
		t.Fatal("wrong fingerprint, duplicated window balance, or source mutation")
	}
	d.Options.HiddenWindows = []string{"p|monthly"}
	if got = d.VisibleCards(); got[1].Balance != "$70" || len(got[1].Windows) != 1 {
		t.Fatal("hiding a repeating window must restore its balance")
	}
	d.SetCardHidden(allowance.CardID(key), true)
	if got = d.VisibleCards(); got[0].Balance != "" || got[0].Plan != plan.Plan {
		t.Fatal("balance and plan could not be hidden separately")
	}
	d.ToggleQuotaVisibility(allowance.CardID(plan))
	if len(d.VisibleCards()) != 1 || len(d.Options.HiddenCards) != 2 {
		t.Fatal("hiding merged card left duplicate preferences or an orphan")
	}
	d.ToggleQuotaVisibility(allowance.CardID(plan))
	if got = d.VisibleCards(); len(got) != 2 || got[0].Balance != "$49" || len(d.Options.HiddenCards) != 0 {
		t.Fatal("showing a combined card did not restore both entries")
	}
	d.SetCardHidden(allowance.CardID(plan), true)
	if got = d.VisibleCards(); len(got) != 2 || got[0].Plan != "" || got[0].Balance != "$49" {
		t.Fatal("independently hidden plan hid a visible balance")
	}
	d.RestoreQuotaLayout()
	if len(d.Options.HiddenWindows) != 0 || len(d.Options.HiddenCards) != 0 {
		t.Fatal("restore left hidden entries")
	}
	refreshed := allowance.MergeQuotaRefresh(raw, []provider.SubscriptionQuota{plan, otherPlan, otherKey}, &plan, false)
	if len(refreshed) != 4 || refreshed[3].Balance != key.Balance || refreshed[3].ReadError == "" {
		t.Fatal("refresh lost one of two readings for the same key")
	}
}

func TestQuotaProviderFolds(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Tab = "额度"
	q := d.Quotas[0]
	second := q
	second.User = "second"
	peer := q
	peer.From = "remote"
	d.Quotas = []provider.SubscriptionQuota{q, second, peer}
	panels := d.QuotaPanels(d.VisibleCards())
	if len(panels) != 2 || len(panels[0].Accounts) != 2 || len(panels[1].Accounts) != 1 {
		t.Fatal("provider cards crossed sources")
	}
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	key := "供应商额度 " + allowance.QuotaGroupID(q)
	clickOn(t, tt, key)
	if !d.Options.FoldProviders[allowance.QuotaGroupID(q)] || d.Options.FoldProviders[allowance.QuotaGroupID(peer)] {
		t.Fatal("group folding changed a different origin")
	}
	clickOn(t, tt, "全部折叠")
	if d.AnyQuotaOpen() {
		t.Fatal("fold all left accounts open")
	}
	clickOn(t, tt, key)
	if !d.AnyQuotaOpen() || d.Options.FoldCards != d.Options.CardFolds[allowance.CardID(q)] {
		t.Fatal("reopening a provider required expanding each account again")
	}
	clickOn(t, tt, "表格")
	d.ToggleTableCard(allowance.CardID(q))
	tt.Frame()
	clickOn(t, tt, "全部折叠")
	if d.AnyQuotaOpen() {
		t.Fatal("partially expanded details did not collapse")
	}
	d.QuotaQuery = widgets.OpaqueName(allowance.CardID(second))
	d.FoldAllQuotas()
	if d.TableExpanded[allowance.CardID(q)] || !d.TableExpanded[allowance.CardID(second)] {
		t.Fatal("folding a filtered list changed unrelated rows")
	}
}

func TestQuotaPercentageAndAttachedCard(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Tab = "额度"
	q, linked := d.Quotas[0], d.Quotas[1]
	key := allowance.CardID(q)
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	clickOn(t, tt, "切换额度口径 "+key+" 5 小时")
	if !d.Options.QuotaUsed || !tt.HasText("31.0%") || d.CardLine[key] != "" {
		t.Fatal("clicking a percentage should flip the units without selecting a curve")
	}
	clickOn(t, tt, "剩余")
	if d.Options.QuotaUsed || !tt.HasText("69.0%") {
		t.Fatal("switch and meter disagree")
	}
	other := q
	other.User = "second"
	d.Quotas = []provider.SubscriptionQuota{q, other, linked}
	d.Options.Bound = map[string]string{linked.Provider: q.Provider}
	d.FoldAllQuotas()
	d.OpenCard(linked)
	tt.Frame()
	if d.Options.FoldProviders[allowance.QuotaGroupID(q)] || d.QuotaJump != "" {
		t.Fatal("attached card did not open its parent group")
	}
	now := time.Now()
	start, end := now.Add(-time.Hour), now.Add(3*time.Hour)
	w := provider.QuotaWindow{StartsAt: &start, ResetsAt: &end}
	if quota.WindowElapsed(w, now) != 25 || quota.WindowElapsed(w, end) >= 0 || quota.WindowElapsed(w, start.Add(-time.Second)) >= 0 {
		t.Fatal("incorrect elapsed progress")
	}
}

func TestQuotaBasisAcrossViews(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Options.LayoutChosen = true
	d.InheritLayout(&settings.Settings{QuotaLeft: false})
	if !d.Options.QuotaUsed {
		t.Fatal("did not inherit Magpie's percentage preference")
	}
	q := d.Quotas[0]
	key := allowance.CardID(q)
	tt := ui.NewTester(d.view, minWidth, minHeight)
	tt.Scroll(minWidth/2, minHeight/2, 0, 240)
	clickOn(t, tt, "概览额度口径")
	d.InheritLayout(&settings.Settings{QuotaLeft: false})
	if d.Options.QuotaUsed || !tt.HasText("69.0%") {
		t.Fatal("a refresh overwrote the user's percentage preference")
	}
	clickOn(t, tt, "全部额度")
	clickOn(t, tt, "表格")
	clickOn(t, tt, "切换额度口径 "+key+" 5 小时")
	if !d.Options.QuotaUsed || d.TableExpanded[key] || d.CardLine[key] != "" {
		t.Fatal("percentage click must not open a table row or switch periods")
	}
	clickOn(t, tt, "额度窗口 "+key+" 5 小时")
	if !d.TableExpanded[key] || !d.Options.QuotaUsed {
		t.Fatal("the meter must open the graph without changing the percentage")
	}
}
