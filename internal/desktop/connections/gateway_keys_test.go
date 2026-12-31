package connections

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

type gatewayKeyHost struct {
	credentialHost
}

func (h *gatewayKeyHost) Toggle(c *ui.Context, title string, on bool, apply func() error) {
	widgets.SwitchRow(c, title, on, false, func(bool) { h.sheet = core.Confirmation(title, "", "确定", apply) })
}

func (h *gatewayKeyHost) Confirm(title, explanation, verb string, apply func() error) {
	h.sheet = core.Confirmation(title, explanation, verb, apply)
}

func gatewayKeyRow(t *testing.T, id string) Caller {
	t.Helper()
	keys, err := access.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		if k.ID == id && k.Secret == "" {
			return Caller{Key: k}
		}
	}
	t.Fatal("missing redacted key row")
	return Caller{}
}

// Exercise the same asynchronous copy-key read as the window, without
// invoking the copy button. Tester labels may contain the synthetic value.
func revealGatewayKey(t *testing.T, tt *ui.Tester, want string) {
	t.Helper()
	if err := tt.Click("查看密钥明文"); err != nil {
		t.Fatal("missing gateway key reveal action")
	}
	for deadline := time.Now().Add(3 * time.Second); tt.HasText("正在读取…"); {
		if time.Now().After(deadline) {
			t.Fatal("gateway key read did not complete")
		}
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
	if want == "" {
		if tt.HasText("隐藏密钥") || tt.HasText("synthetic-") {
			t.Fatal("failed read exposed a credential")
		}
		return
	}
	if !tt.HasText(want) || !tt.HasText("隐藏密钥") || tt.Clipboard() != "" {
		t.Fatal("reveal did not display exactly the requested key in place")
	}
	if _, exposed := tt.Access(want); exposed {
		t.Fatal("key text was published as an accessibility label")
	}
}

func TestGatewayKeyFormAndRotation(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	h := &gatewayKeyHost{}
	d := &Manager{Runtime: &core.Runtime{Ctx: t.Context(), Section: "Gateway", Sub: "网关密钥"}, Host: h}
	d.CreateKey()
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).FillWidth().Children(func() { h.sheet.Body(c) })
	}, 458, 510)
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
	}
	save := func() Caller {
		t.Helper()
		s := h.sheet
		value, err := s.Apply(t.Context())
		if err != nil || value != "" {
			t.Fatal("gateway dialog returned credentials or failed", err)
		}
		s.Dismiss()
		s.Success(value)
		tt.Frame()
		if d.keyMenu.Selected == "" || d.keyMenu.Search != "" || tt.HasText("synthetic-") || !tt.HasText("复制完整密钥") {
			t.Fatal("saved key was not selected by ID and kept masked")
		}
		return gatewayKeyRow(t, d.keyMenu.Selected)
	}
	const first, second = "synthetic-first-0000", "synthetic-second-0000"
	click("输入应用名称")
	tt.Type("Device")
	click("输入已有密钥")
	tt.Type(first)
	click("密钥组 新建密钥组")
	click("输入密钥组名称")
	tt.Type("Desk")
	if tt.HasText(first) {
		t.Fatal("import input exposed secret")
	}
	k := save()
	if k.Group != "Desk" || k.Masked != access.Masked(first) {
		t.Fatal("import failed to create the requested group")
	}
	d.Gate.Busy = true
	revealGatewayKey(t, tt, first)
	d.Gate.Busy = false
	if err := tt.Click("隐藏密钥"); err != nil || tt.HasText(first) {
		t.Fatal("creation result did not hide on demand")
	}
	d.CreateKey()
	tt.Frame()
	click("输入应用名称")
	tt.Type("Device")
	click("输入已有密钥")
	tt.Type(second)
	click("密钥类型 只读")
	if tt.HasText("密钥组") {
		t.Fatal("offered a group for a read-only key")
	}
	other := save()
	if other.ID == k.ID || other.Masked != k.Masked || !other.ReadOnly || other.Group != "" {
		t.Fatal("identical names and masks selected the wrong key")
	}
	revealGatewayKey(t, tt, second)
	d.gatewayKeyForm(&k)
	tt.Frame()
	if tt.HasText(second) {
		t.Fatal("rotation form retained a previous key")
	}
	click("输入已有密钥")
	tt.Type(second)
	if got, err := h.sheet.Apply(t.Context()); err == nil || got != "" || strings.Contains(err.Error(), second) {
		t.Fatal("duplicate rotation accepted or value leaked")
	}
	click("输入已有密钥")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("synthetic-rotated-0001")
	rotated := save()
	if rotated.Group != k.Group || rotated.ID != k.ID || rotated.Masked == k.Masked {
		t.Fatal("rotation did not preserve key identity and settings")
	}
	revealGatewayKey(t, tt, "synthetic-rotated-0001")
	tt.Advance(30 * time.Second)
	if tt.HasText("synthetic-") || !tt.HasText("查看密钥明文") {
		t.Fatal("rotation result stayed visible after timeout")
	}
	if got, err := k.update("copy-key", access.Change{}); !errors.Is(err, core.ErrChanged) || got != "" {
		t.Fatal("stale row copied a rotated key")
	}
	if _, ok := access.Authenticate(first); ok {
		t.Fatal("old credential still worked")
	}
}

func TestGatewayKeyResultRefresh(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	const secret = "synthetic-saved-0001"
	const replacement = "synthetic-next-0001"
	for _, action := range []string{"rotate", "remove", "edit", "pending-copy", "same-mask"} {
		t.Run(action, func(t *testing.T) {
			if err := access.Restore([]access.Key{{ID: "saved", Name: "Device", Secret: secret}}); err != nil {
				t.Fatal("cannot set up isolated gateway key")
			}
			k := gatewayKeyRow(t, "saved")
			h := &gatewayKeyHost{}
			d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context(), Section: "Gateway", Sub: "网关密钥"}}
			d.keyMenu.Selected = k.ID
			d.Gate.Busy = true
			d.Gate.Data = &GatewayView{Callers: map[string]Caller{}}
			if action == "rotate" {
				old := k
				old.Masked = access.Masked("synthetic-old-0000")
				d.Gate.Data.Callers[k.ID] = old
			}
			d.showSecret(k)
			var active *gatewayCopy
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				ui.Column(c).FillWidth().Children(func() { h.sheet.Body(c) })
				active = *gatewayKeySlot(c)
			}, 458, 420)
			tt.SetWindowActive(true)
			tt.SetFocused(true)
			revealGatewayKey(t, tt, secret)
			d.Gate.Data = nil
			tt.Frame()
			fresh := k
			fresh.Spend.Today.Calls++
			d.Gate.Data = &GatewayView{Callers: map[string]Caller{k.ID: fresh}}
			d.Gate.Busy = false
			tt.Frame()
			if !tt.HasText(secret) || !tt.HasText("复制完整密钥") || active == nil {
				t.Fatal("the normal post-save refresh interrupted access to the saved key")
			}
			read := active
			next := &GatewayView{Callers: map[string]Caller{}}
			var pending context.Context
			switch action {
			case "rotate":
				fresh.Masked = access.Masked("synthetic-new-0002")
				next.Callers[k.ID] = fresh
			case "same-mask":
				if _, err := k.update("rotate-key", access.Change{Secret: replacement}); err != nil {
					t.Fatal("cannot rotate isolated key")
				}
				next.Callers[k.ID] = gatewayKeyRow(t, k.ID)
				if next.Callers[k.ID].Masked != k.Masked {
					t.Fatal("expected identical masks across the rotation")
				}
			case "edit":
				fresh.Off = true
				next.Callers[k.ID] = fresh
			case "pending-copy":
				// Hold an unfinished copy without sending a value to the clipboard.
				read.cancel()
				pending, read.cancel = context.WithCancel(t.Context())
				defer read.cancel()
				read.pending = make(chan string)
				read.value, read.reveal = "", false
			}
			d.Gate.Data = next
			tt.Frame()
			if pending != nil && pending.Err() == nil {
				t.Fatal("removing the saved key did not cancel the pending copy")
			}
			if read.cancel != nil || read.pending != nil || read.value != "" || tt.HasText(secret) {
				t.Fatal("a changed or removed key retained its previous read")
			}
			if action == "same-mask" {
				revealGatewayKey(t, tt, replacement)
				return
			}
			if tt.HasText("复制完整密钥") || !tt.HasText("请在网关密钥页重新查看") {
				t.Fatal("obsolete key actions should be replaced by a refresh hint")
			}
			d.Gate.Data = &GatewayView{Callers: map[string]Caller{k.ID: k}}
			tt.Frame()
			if tt.HasText(secret) || tt.HasText("查看密钥明文") {
				t.Fatal("an obsolete result became usable again")
			}
		})
	}
}

func TestGatewayKeyMissingReadback(t *testing.T) {
	testenv.IsolateAccounts(t)
	for _, rotate := range []*Caller{nil, {Key: access.Key{ID: "rotating", Name: "Device"}}} {
		h := &gatewayKeyHost{}
		d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context(), Section: "Gateway", Sub: "网关密钥"}}
		d.keyMenu = core.Collection{Selected: "previous", Search: "Device", Revealed: "previous"}
		d.gatewayKeyForm(rotate)
		// A committed save with no identifiable redacted row returns Caller{}.
		form := h.sheet
		form.Dismiss()
		h.sheet = nil
		form.Success("")
		want := "previous"
		if rotate != nil {
			want = rotate.ID
		}
		if d.keyMenu.Selected != want || d.keyMenu.Search != "Device" || rotate == nil && d.keyMenu.Revealed != "previous" {
			t.Errorf("missing readback lost the menu state for %s", want)
		}
		if h.sheet != nil || d.Notice != "密钥已保存，请刷新列表后复制" {
			t.Fatal("missing readback should report success and request a refresh")
		}
	}
}

func TestGatewayKeyRemasking(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	long := "synthetic-" + strings.Repeat("x", 242) + "0000"
	const other = "synthetic-other-0000"
	if err := access.Restore([]access.Key{
		{ID: "one", Name: "Device", Secret: long},
		{ID: "two", Name: "Device", Secret: other, Off: true},
	}); err != nil {
		t.Fatal("cannot set up isolated gateway keys")
	}
	h := &gatewayKeyHost{}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context(), Section: "Gateway", Sub: "网关密钥", ContentWidth: 536}}
	g := &GatewayView{Callers: map[string]Caller{}}
	for _, id := range []string{"one", "two"} {
		k := gatewayKeyRow(t, id)
		g.Callers[id] = k
		g.Keys = append(g.Keys, k.menuItem())
	}
	d.Gate.Data = g
	var active *gatewayCopy
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		if d.Section == "Gateway" {
			ui.Column(c).Fill().Children(func() { d.GatewayPage(c, d.Gate.Data) })
		}
		if h.sheet != nil {
			open := true
			ui.DialogBase(c, &open, func(_, panel ui.Element) {
				panel.Width(458).Children(func() { h.sheet.Body(c) })
			})
		}
		active = *gatewayKeySlot(c)
	}, 536, 304)
	tt.SetWindowActive(true)
	tt.SetFocused(true)
	if tt.HasText("synthetic-") || !tt.HasText("复制密钥") {
		t.Fatal("compact detail did not start masked alongside the copy action")
	}
	for _, action := range []string{"hide", "blur", "inactive", "minimize", "refocus", "timeout", "search", "refresh", "sheet", "selection", "unmount"} {
		revealGatewayKey(t, tt, long)
		box, ok := tt.Find(long)
		if !ok || box.X < 0 || box.X+box.W > 536 || box.Y+box.H > 304 || box.H < 100 {
			t.Fatal("long gateway key did not wrap inside the minimum detail pane")
		}
		r := active
		switch action {
		case "hide":
			if err := tt.Click("隐藏密钥"); err != nil {
				t.Fatal("could not hide the displayed key")
			}
		case "blur":
			tt.SetFocused(false)
		case "inactive":
			tt.SetWindowActive(false)
		case "minimize":
			tt.SetWindowHidden(true)
		case "refocus":
			d.HideKeyValues()
		case "timeout":
			tt.Advance(29 * time.Second)
			if !tt.HasText(long) {
				t.Fatal("key expired prematurely")
			}
			tt.Advance(time.Second)
		case "search":
			d.keyMenu.Search = "Device"
		case "refresh":
			next := *g
			d.Gate.Data = &next
		case "sheet":
			d.showSecret(g.Callers["one"])
		case "selection":
			if err := tt.Click("选择 two"); err != nil {
				t.Fatal("could not change the key selection")
			}
		case "unmount":
			d.Section = "Agents"
		}
		tt.Frame()
		if r == nil || r.cancel != nil || r.pending != nil || r.value != "" || tt.HasText("synthetic-") {
			t.Fatalf("%s retained the displayed credential or its pending read", action)
		}
		if action == "sheet" {
			revealGatewayKey(t, tt, long)
			if active == r || active.target.sheet != h.sheet || strings.Count(strings.Join(tt.Texts(), "\n"), long) != 1 {
				t.Fatal("the result and the obscured detail shared a visible credential")
			}
		}
		if action == "selection" {
			d.ContentWidth = 980
			tt.SetSize(980, 490)
			revealGatewayKey(t, tt, other)
			if tt.HasText(long) || !tt.HasText("已停用") {
				t.Fatal("same-mask selection reused the other value or changed key state")
			}
			d.ContentWidth = 536
			tt.SetSize(536, 304)
		}
		d.keyMenu.Selected, d.keyMenu.Search, d.Section = "one", "", "Gateway"
		d.Gate.Data, h.sheet = g, nil
		tt.SetWindowHidden(false)
		tt.SetWindowActive(true)
		tt.SetFocused(true)
		tt.Frame()
		if tt.HasText("synthetic-") {
			t.Fatalf("%s allowed a credential to reappear", action)
		}
	}
	if err := access.Restore([]access.Key{{ID: "one", Name: "Device", Secret: "synthetic-changed-0001"}}); err != nil {
		t.Fatal("cannot rotate isolated key")
	}
	revealGatewayKey(t, tt, "")
	if d.Notice != "无法查看密钥，请刷新后重试" {
		t.Fatal("stale gateway key did not return the fixed, redacted error")
	}
}

func TestGatewayKeyConflict(t *testing.T) {
	credentialFixture(t, "http://127.0.0.1:1")
	e := gatewayKeyDraft{name: "Example", kind: gatewayNormal, secret: "synthetic-first-0000"}
	for _, secret := range []string{"synthetic-first-0000", "synthetic-second-0000"} {
		e.secret = secret
		if _, err := e.save(t.Context(), nil); err == nil || strings.Contains(err.Error(), secret) || e.allowUpstream || e.conflict != secret {
			t.Fatal("the upstream-key confirmation was missing, exposed a value or applied to a different key")
		}
		e.allowUpstream = true
	}
	keys, err := access.List()
	if err != nil || len(keys) != 0 {
		t.Fatal("an upstream value was saved before confirmation")
	}
	if k, err := e.save(t.Context(), nil); err != nil || k.ID == "" || e.secret != "" || e.conflict != "" {
		t.Fatal("explicit confirmation failed or retained the input", err)
	}
}

func TestGatewayKeyInputValidation(t *testing.T) {
	testenv.IsolateAccounts(t)
	for _, name := range []string{"   ", "demo\napp", strings.Repeat("名", 121)} {
		draft := gatewayKeyDraft{name: name, kind: gatewayNormal}
		if _, err := draft.save(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "应用名称") {
			t.Fatalf("invalid name did not produce a field error: %v", err)
		}
	}
	name := strings.Repeat("名", 120)
	const original = "synthetic-original-1234"
	draft := gatewayKeyDraft{name: " " + name + " ", kind: gatewayNormal, secret: original}
	k, err := draft.save(t.Context(), nil)
	if err != nil || k.Name != name {
		t.Fatal("valid 120-character name rejected", err)
	}
	for _, value := range []string{"   ", "short", "invalid key", "synthetic-密钥", "sk-magpie-reserved", strings.Repeat("x", 257)} {
		draft.secret = value
		if _, err := draft.save(t.Context(), &k); err == nil || strings.Contains(err.Error(), value) || !strings.Contains(err.Error(), "已有密钥") {
			t.Fatal("invalid rotation input was accepted or exposed")
		}
	}
	if _, ok := access.Authenticate(original); !ok {
		t.Fatal("invalid input rotated the key")
	}
}

func TestGatewayKeySharedSettings(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	a := gatewayKeyDraft{name: "Alpha", kind: gatewayNormal, group: gatewayGroup{choice: newGatewayGroup, name: " Staff "}}
	k, err := a.save(t.Context(), nil)
	if err != nil || k.Group != "Staff" {
		t.Fatal("could not make key group", err)
	}
	update := func(action string, in access.Change) {
		t.Helper()
		if _, err := k.update(action, in); err != nil {
			t.Fatal(err)
		}
		k = gatewayKeyRow(t, k.ID)
	}
	noQueue := true
	update("concurrency-key", access.Change{MaxConcurrency: 4, NoQueue: &noQueue})
	update("efforts-key", access.Change{EffortMin: "minimal", EffortMax: "ultra"})
	update("routing-key", access.Change{Routing: "example/strategy"})
	update("tier-key", access.Change{ServiceTier: "priority"})
	update("usage-key", access.Change{Usage: true})
	update("admin-key", access.Change{Admin: access.AdminLocal})
	update("library-key", access.Change{Library: access.AdminAny})
	update("memory-key", access.Change{Memory: true})
	b := gatewayKeyDraft{name: "Beta", kind: gatewayNormal, group: gatewayGroup{choice: "Staff"}}
	other, err := b.save(t.Context(), nil)
	if err != nil || other.Admin != "" || other.Library != "" || other.Memory || other.Usage || other.Group != k.Group || other.MaxConcurrency != 4 || !other.NoQueue {
		t.Fatal("join lost shared rules or inherited private grants", err)
	}
	h := &gatewayKeyHost{}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.editKeyNumber(k, "sessions-key", "同时活跃的会话数", k.MaxSessions, access.MaxKeySessions, "")
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).FillWidth().Children(func() { h.sheet.Body(c) })
	}, 458, 480)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("输入同时活跃的会话数")
	if h.sheet.Dirty == nil || h.sheet.Dirty() {
		t.Fatal("session limit must start clean")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("1001")
	if !h.sheet.Dirty() {
		t.Fatal("invalid session draft would be discarded on close")
	}
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("session limit above maximum accepted")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("7")
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := other.update("group-key", access.Change{}); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale group edit accepted")
	}
	k = gatewayKeyRow(t, k.ID)
	d.editGatewayEffort(k)
	tt.Frame()
	if !tt.HasText("minimal") || !tt.HasText("ultra") {
		t.Fatal("existing endpoints were not restored")
	}
	click("minimal")
	click("选择最低强度 high")
	if h.sheet.Dirty == nil || !h.sheet.Dirty() {
		t.Fatal("changed effort range would be discarded on close")
	}
	click("ultra")
	click("选择最高强度 low")
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("inverted range accepted")
	}
	click("low")
	click("选择最高强度 xhigh")
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	k, other = gatewayKeyRow(t, k.ID), gatewayKeyRow(t, other.ID)
	if other.MaxSessions != 7 || other.EffortMin != "high" || other.EffortMax != "xhigh" || other.MaxConcurrency != 4 ||
		!other.NoQueue || other.Routing != "example/strategy" || other.ServiceTier != "priority" || !k.Usage || !k.Memory || k.Admin != access.AdminLocal || k.Library != access.AdminAny {
		t.Fatal("group edits changed unrelated or per-key settings")
	}
	update("group-key", access.Change{})
	update("access-key", access.Change{ReadOnly: true})
	if !k.ReadOnly || k.canManage() || k.Memory || k.Admin != "" || k.Library != "" || k.Usage || k.MaxSessions != 7 || k.Routing != "example/strategy" {
		t.Fatal("read-only transition left privileged grants or lost saved rules")
	}
	update("access-key", access.Change{})
	update("sessions-key", access.Change{MaxSessions: 0})
	if gatewayKeyRow(t, other.ID).MaxSessions != 7 {
		t.Fatal("leaving the group did not stop propagation")
	}
	if _, err := (gatewayGroup{choice: "Missing"}).resolve(nil); !errors.Is(err, core.ErrChanged) {
		t.Fatal("joining a vanished group would silently grant default access")
	}
}

func TestGatewayKeyCompactLayout(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	h := &gatewayKeyHost{}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context(), Section: "Gateway", Sub: "网关密钥", ContentWidth: 466}}
	k := Caller{Key: access.Key{ID: "demo", Name: strings.Repeat("测试", 60), Masked: "sk-magpie-key-…123456"}}
	k.Used = []budget.Status{{Period: "month", Tokens: 123456789012345678, TokenLimit: 246913578024691356}}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.keyDetail(c, k) })
	}, 296, 2100)
	status, ok := tt.Find(k.status() + "  " + k.Masked)
	if !ok || status.W < 200 {
		t.Errorf("key status and mask squeezed by actions: %+v", status)
	}
	pct, ok := tt.Find("50.0%")
	if !ok || pct.X+pct.W > 296 || pct.W < 30 {
		t.Errorf("limit percentage outside narrow detail: %+v", pct)
	}
	clickModelControl(t, tt, "管理 API")
	grant := h.sheet
	d.editGatewayGroup(k)
	group := h.sheet
	d.gatewayKeyForm(&k)
	for _, s := range []*core.Sheet{grant, group, h.sheet} {
		form := modelSheetTester(s)
		name, hasName := form.Find(k.Name)
		mask, hasMask := form.Find(k.Masked)
		if !hasName || !hasMask || name.W < 50 || name.X+name.W > mask.X || mask.W < 120 || mask.X+mask.W > 446 {
			t.Errorf("%s: long name crowded out the mask: %+v %+v", s.Title, name, mask)
		}
	}
	for _, tc := range []struct {
		s            *core.Sheet
		change, undo string
	}{
		{group, "密钥组 新建密钥组", "密钥组 不分组"},
		{grant, "授权范围 仅本机", "授权范围 关闭"},
	} {
		form := modelSheetTester(tc.s)
		if tc.s.Dirty == nil || tc.s.Dirty() {
			t.Errorf("%s should start clean", tc.s.Title)
			continue
		}
		clickModelControl(t, form, tc.change)
		if !tc.s.Dirty() {
			t.Errorf("%s lost edits", tc.s.Title)
		}
		clickModelControl(t, form, tc.undo)
		if tc.s.Dirty() {
			t.Errorf("%s remained dirty after undo", tc.s.Title)
		}
	}
}

func TestGatewayKeyLimitDraft(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	h := &gatewayKeyHost{}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	k, err := (&gatewayKeyDraft{name: "test", kind: gatewayNormal}).save(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	d.editLimit(k, 0)
	s := h.sheet
	tt := modelSheetTester(s)
	tt.SetSize(458, 800)
	edit := func(label, text string) {
		t.Helper()
		field, ok := tt.AccessByRole(ui.RoleTextField, label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		r := field.Bounds
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(text)
	}
	const cost = "金额上限（USD）"
	if s.Dirty == nil || s.Dirty() {
		t.Fatal("limit draft must start clean")
	}
	edit(cost, "2")
	if !s.Dirty() {
		t.Fatal("limit edit was not protected")
	}
	edit(cost, "0")
	if s.Dirty() {
		t.Fatal("restoring initial amount did not clear dirty state")
	}
	edit("Token 上限", "10")
	for _, value := range []string{"NaN", "+Inf", "-1", "1e308"} {
		edit(cost, value)
		if _, err := s.Apply(t.Context()); err == nil || !strings.Contains(err.Error(), "金额") {
			t.Fatalf("expected field error for %s, got %v", value, err)
		}
	}
	edit(cost, "1.25")
	edit("Token 上限", "-1")
	if _, err := s.Apply(t.Context()); err == nil || !strings.Contains(err.Error(), "Token") {
		t.Fatalf("negative token limit: %v", err)
	}
	edit("Token 上限", "10")
	clickModelControl(t, tt, "每月")
	clickModelControl(t, tt, "选择重置周期 hours")
	edit("循环间隔", "8761")
	if _, err := s.Apply(t.Context()); err == nil || !strings.Contains(err.Error(), "8760") {
		t.Fatalf("invalid hours: %v", err)
	}
	edit("循环间隔", " 5 ")
	if _, err := s.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	saved := gatewayKeyRow(t, k.ID)
	if saved.Limit == nil || saved.Limit.Hours != 5 || saved.Limit.Tokens != 10 || saved.Limit.Cost != 1.25 {
		t.Fatal("valid retry lost part of the limit")
	}
}

func TestGatewayKeyTypes(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	h := &gatewayKeyHost{}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context(), Section: "Gateway", Sub: "网关密钥"}}
	k := Caller{}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.keyDetail(c, k) })
	}, 296, 2100)
	for _, tc := range []struct {
		key          access.Key
		has, missing []string
	}{
		{access.Key{}, []string{"密钥组", "会话并发", "推理强度", "管理 API", "资料库 API", "查看本机全部请求与用量", "允许签发临时密钥"}, nil},
		{access.Key{ReadOnly: true}, []string{"受限时查看订阅额度", "可查看全部订阅额度", "额度账号范围"}, []string{"管理 API", "会话并发", "MCP 工具", "查看本机全部请求与用量", "允许签发临时密钥", "密钥组"}},
		{access.Key{Models: []string{"studio/*"}}, []string{"查看订阅额度"}, []string{"可查看全部订阅额度", "受限时查看订阅额度"}},
		{access.Key{Browser: true, ReadOnly: true}, []string{"仅浏览器扩展连接", "轮换密钥"}, []string{"管理 API", "查看订阅额度", "模型范围", "MCP 工具", "密钥组", "添加限额"}},
		{access.Key{LAN: true}, []string{"默认共享密钥", "会话并发"}, []string{"管理 API", "允许远程读写", "同时列出图像", "密钥组"}},
		{access.Key{Expires: time.Now().Add(time.Hour)}, []string{"有效期", "路由策略"}, []string{"资料库 API", "允许签发临时密钥", "密钥组"}},
	} {
		k.Key = tc.key
		k.ID, k.Name, k.Masked = "demo", "Demo", "…1234"
		tt.Frame()
		for _, label := range tc.has {
			if !tt.HasText(label) {
				t.Errorf("missing %s", label)
			}
		}
		for _, label := range tc.missing {
			if tt.HasText(label) {
				t.Errorf("offered incompatible setting %s", label)
			}
		}
	}
}
