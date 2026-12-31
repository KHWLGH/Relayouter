package connections

import (
	"errors"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func groupRedactionFixture(t *testing.T) {
	t.Helper()
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	for _, id := range []string{"first", "second"} {
		p := provider.Provider{
			ID: id, Name: id, Key: "synthetic-" + id, Chat: "https://" + id + ".test/v1",
			Models: []string{"shared", id + "-model"}, NoBalanceProbe: true,
		}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
}

func storedRouteGroup(t *testing.T, id string) provider.Group {
	t.Helper()
	groups, err := provider.StoredGroups()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range groups {
		if g.ID == id && !g.Hidden {
			return g
		}
	}
	t.Fatalf("missing saved group %q", id)
	return provider.Group{}
}

func TestGroupRedactionFollow(t *testing.T) {
	groupRedactionFixture(t)
	cfg := settings.Load()
	cfg.RedactNewGroups = true
	if err := settings.Save(cfg); err != nil {
		t.Fatal(err)
	}
	g := provider.Group{ID: "existing", Members: []string{"first/first-model", "second/second-model"}, Redact: provider.RedactOff}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	original := storedRouteGroup(t, g.ID)
	next := original
	next.Redact, next.Note = "", "keep override"
	if _, err := saveGroup(original, next, true); err != nil {
		t.Fatal(err)
	}
	current := storedRouteGroup(t, g.ID)
	if current.Redact != provider.RedactOff {
		t.Fatal("an unrelated edit cleared the previous override")
	}
	next = current
	next.Redact = provider.RedactFollow
	if _, err := saveGroup(original, next, true); !errors.Is(err, core.ErrChanged) {
		t.Fatalf("stale request to clear redaction: %v", err)
	}
	if _, err := saveGroup(current, next, true); err != nil {
		t.Fatal(err)
	}
	got := storedRouteGroup(t, g.ID)
	if got.Redact != "" || got.Note != current.Note || !slices.Equal(got.Members, current.Members) {
		t.Fatalf("restoring provider policy saved redact=%q, note=%q, members=%v", got.Redact, got.Note, got.Members)
	}
}

func TestGroupEditorRedaction(t *testing.T) {
	groupRedactionFixture(t)
	widgets.LoadDesign()
	legacy := provider.Group{
		ID: "legacy", Name: "旧组", Note: "旧配置", Routing: provider.Ordered, Affinity: provider.AffinitySession,
		Members: []string{"first/first-model", "second/second-model"}, Off: []string{"second/second-model"},
	}
	if err := provider.SaveGroup(legacy); err != nil {
		t.Fatal(err)
	}
	var found string
	for _, g := range provider.Groups() {
		if g.Auto && slices.Contains(g.Members, "first/shared") {
			found = g.ID
		}
	}
	if found == "" {
		t.Fatal("no automatically discovered group")
	}
	// The host prepares synchronously. The window is a zero value, never opened.
	h := &providerEditorHost{t: t}
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context(), Win: &mygo.Window{}}, Host: h}
	save := func(id, newName, initial, choose, want string) {
		t.Helper()
		cat, err := ReadProviders(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		d.Providers.Data = cat
		d.EditGroup(id)
		tt := groupEditorTester(h.sheet, 660, 780)
		policy, ok := tt.AccessByRole(ui.RoleGroup, "请求脱敏")
		if !ok || policy.Description != initial {
			t.Fatalf("editing %q %q: displayed %q, want %q", id, newName, policy.Description, initial)
		}
		if id == "" {
			if field, ok := tt.AccessByRole(ui.RoleTextField, "路由组 ID"); !ok || field.ReadOnly || field.Value != "" {
				t.Fatal("new group should start with an editable, empty ID")
			}
			enter := func(label, value string) {
				t.Helper()
				field, ok := tt.AccessByRole(ui.RoleTextField, label)
				if !ok || field.ReadOnly || field.Offscreen {
					t.Fatalf("missing editable field %s", label)
				}
				r := field.Bounds
				tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
				tt.Type(value)
			}
			enter("名称", newName)
			enter("按优先级排列成员（每行一个模型或路由组 ID）", "first/first-model")
			id = newName
		}
		if choose != "" {
			editorClick(t, tt, "请求脱敏 "+choose)
		}
		saved, err := h.sheet.Apply(t.Context())
		if err != nil || saved != id {
			t.Fatalf("saving %q as %q: %v", id, saved, err)
		}
		if got := storedRouteGroup(t, id).Redact; got != want {
			t.Fatalf("saved %q with %q: got %q, want %q", id, choose, got, want)
		}
	}
	save("", "plain", "跟随供应商", "", "")
	cfg := settings.Load()
	cfg.RedactNewGroups = true
	if err := settings.Save(cfg); err != nil {
		t.Fatal(err)
	}
	save("", "masked", "强制脱敏", "", provider.RedactOn)
	save("", "follow", "强制脱敏", "跟随供应商", "")
	save("masked", "", "强制脱敏", "跟随供应商", "")
	save(found, "", "跟随供应商", "", "")
	save(legacy.ID, "", "跟随供应商", "", "")
	save(legacy.ID, "", "跟随供应商", "强制脱敏", provider.RedactOn)
	save(legacy.ID, "", "强制脱敏", "跳过脱敏", provider.RedactOff)
	save(legacy.ID, "", "跳过脱敏", "跟随供应商", "")
	got := storedRouteGroup(t, legacy.ID)
	if got.Name != legacy.Name || got.Note != legacy.Note || got.Routing != legacy.Routing || got.Affinity != legacy.Affinity ||
		!slices.Equal(got.Members, legacy.Members) || !slices.Equal(got.Off, legacy.Off) {
		t.Fatal("redaction edit changed the legacy group")
	}
}

func groupEditorTester(sheet *core.Sheet, w, h int) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Width(510).FillHeight().PaddingX(26).Background(widgets.Paper).Font(widgets.Tokens.Font.En).Children(func() {
			widgets.Row(c, 66).Children(func() { widgets.Label(c, sheet.Title, 24, widgets.Ink).FontWeight(700) })
			widgets.Rule(c)
			widgets.ScrollPage(c, "form", func() {
				ui.Box(c).Height(20)
				sheet.Body(c)
			})
			widgets.Rule(c)
			widgets.Row(c, 66).Gap(12).Justify(ui.End).Children(func() {
				widgets.Button(c, "取消", false, func() {})
				widgets.Button(c, "保存", true, func() {})
			})
		})
	}, w, h)
}

func TestGroupEditorLayout(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	t.Cleanup(func() { widgets.Theme(false) })
	g := provider.Group{
		ID: "long-routing-group-id-for-high-dpi", Name: "常用模型", Redact: provider.RedactOff,
		Routing: provider.Ordered, Affinity: provider.AffinitySession, Members: []string{"first/shared", "second/shared"},
	}
	cat := &ProviderCatalog{Stored: map[string]provider.Group{g.ID: g}}
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	for _, size := range []struct {
		w, h  int
		scale float32
	}{{560, 420, 1}, {660, 600, 1.5}, {1180, 780, 2}} {
		for _, night := range []bool{false, true} {
			widgets.Theme(night)
			tt := groupEditorTester(d.groupSheet(cat, g.ID, false), size.w, size.h)
			tt.SetDark(night)
			tt.SetScale(size.scale)
			tt.Frame()
			name, left := tt.AccessByRole(ui.RoleTextField, "名称")
			id, right := tt.AccessByRole(ui.RoleTextField, "路由组 ID")
			if !left || !right || name.ReadOnly || !id.ReadOnly || id.Value != g.ID ||
				math.Abs(float64((name.Bounds.Y-id.Bounds.Y)*size.scale)) >= 0.5 ||
				name.Bounds.H != id.Bounds.H || name.Bounds.W != id.Bounds.W {
				t.Fatalf("%dx%d: misaligned or editable ID %v / %v", size.w, size.h, name.Bounds, id.Bounds)
			}
			labels := []string{"请求脱敏 跟随供应商", "请求脱敏 强制脱敏", "请求脱敏 跳过脱敏", "添加路由成员"}
			if size.h >= 600 {
				labels = append(labels, "编辑条件规则 0 条")
				picker, ok := tt.Find("添加路由成员")
				note, present := tt.AccessByRole(ui.RoleTextField, "备注")
				if !ok || !present || picker.X != note.Bounds.X || picker.W != note.Bounds.W {
					t.Fatalf("misaligned member and note fields %v / %v", picker, note.Bounds)
				}
			}
			for _, label := range labels {
				r, ok := tt.Find(label)
				if !ok || r.X < 25 || r.X+r.W > 485 || r.Y < 66 || r.Y+r.H > float32(size.h)-66 {
					t.Fatalf("%dx%d scale %v, dark %t: clipped %s %v", size.w, size.h, size.scale, night, label, r)
				}
			}
			if dir := os.Getenv("RELAYOUTER_PREVIEWS"); dir != "" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				file, err := os.Create(filepath.Join(dir, fmt.Sprintf("group-%d-dark-%t.png", size.w, night)))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(file, tt.Image())
				if closeErr := file.Close(); closeErr != nil || err != nil {
					t.Fatal("writing group preview failed")
				}
			}
			tt.Scroll(35, 170, 0, 640)
			tt.Advance(180 * time.Millisecond)
			editorClick(t, tt, "编辑条件规则 0 条")
			if !tt.HasText("Magpie 路由规则") {
				t.Fatal("rule editor unreachable")
			}
		}
	}
}
