package connections

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type identityTestHost struct {
	*modelPriceHost
}

func (h *identityTestHost) PluginActions(*ui.Context, string, string, string) {}

func TestProviderIdentityActions(t *testing.T) {
	p := credentialFixture(t, "http://127.0.0.1:1")
	root := os.Getenv("USERPROFILE")
	for _, variable := range agentenv.Vars {
		t.Setenv(variable, "")
	}
	t.Setenv("PATH", root)
	t.Setenv("CODEX_HOME", filepath.Join(root, ".codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, ".claude"))
	t.Setenv("MAGPIE_NO_STATS", "1")
	agent.Rescan()
	t.Cleanup(agent.Rescan)
	widgets.LoadDesign()
	h := &identityTestHost{&modelPriceHost{providerEditorHost: &providerEditorHost{t: t}}}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context(), ContentWidth: 536}}
	original, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	original.Was = []string{"former-fixture"}
	original.Icon = "openai"
	original.Headers = map[string]string{"X-Fixture": "private-header"}
	if err := provider.Save(*original); err != nil {
		t.Fatal(err)
	}
	p.Icon = original.Icon
	tt := ui.NewTester(func(c *ui.Context) { d.providerIdentity(c, p) }, 360, 300)
	open := func(label string) *ui.Tester {
		t.Helper()
		if err := tt.Click("供应商更多操作"); err != nil {
			t.Fatal(err)
		}
		for _, op := range []string{"供应商请求记录", "临时停用供应商", "复制供应商", "修改供应商 ID", "删除供应商"} {
			if !tt.HasText(op) {
				t.Fatal("missing action", op, tt.Texts())
			}
		}
		if err := tt.Click(label); err != nil || h.sheet == nil || h.sheet.Title != label {
			t.Fatal("action did not open", label, err)
		}
		form := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Children(func() { h.sheet.Body(c) })
		}, 458, 380)
		if text := strings.Join(form.Texts(), ""); strings.Contains(text, "synthetic-") || strings.Contains(text, "private-header") {
			t.Fatal("credential exposed in identity operation")
		}
		return form
	}
	open("复制供应商")
	saved, err := h.sheet.Apply(t.Context())
	if err != nil || saved != p.ID+"-copy" {
		t.Fatal("copy", err)
	}
	h.sheet.Success(saved)
	cp, err := provider.Find(saved)
	if err != nil || cp.Icon != original.Icon || cp.Key != original.Key || !slices.Equal(cp.Keys, original.Keys) ||
		!slices.Equal(cp.Models, original.Models) || len(cp.Was) != 0 || cp.Headers["X-Fixture"] != "private-header" || d.ProviderMenu.Selected != saved {
		t.Fatal("copy did not isolate history and preserve keys, headers and model selection", err)
	}
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("a duplicate retry created an additional copy")
	}
	g := provider.Group{ID: "pool", Members: []string{p.ID + "/sample", saved + "/sample"}}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	form := open("修改供应商 ID")
	changeModelField(t, form, "输入新供应商 ID", saved)
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("accepted a duplicate ID")
	}
	changeModelField(t, form, "输入新供应商 ID", "renamed")
	next, err := h.sheet.Apply(t.Context())
	if err != nil || next != "renamed" {
		t.Fatal("rename", err)
	}
	h.sheet.Success(next)
	live, err := provider.Find(next)
	groups, groupErr := provider.StoredGroups()
	if err != nil || live.Key != original.Key || !slices.Contains(live.Was, p.ID) || groupErr != nil ||
		len(groups) != 1 || !slices.Equal(groups[0].Members, []string{next + "/sample", saved + "/sample"}) || h.usage != 1 || d.ProviderMenu.Selected != next {
		t.Fatal("model refs, keys, selection or usage did not follow the rename", err, groupErr)
	}
}

func TestProviderIdentityStaleEdit(t *testing.T) {
	p := credentialFixture(t, "http://127.0.0.1:1")
	h := &providerEditorHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.copyProvider(p)
	live, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	live.Headers = map[string]string{"X-Changed": "value"}
	if err := provider.Save(*live); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("concurrent change was missed", err)
	}
	d.renameProvider(p)
	if err := os.WriteFile(settings.Path(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	form := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { h.sheet.Body(c) }) }, 458, 380)
	changeModelField(t, form, "输入新供应商 ID", "new-id")
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("attempted rename with unreadable preferences")
	}
	if live, err := provider.Find(p.ID); err != nil || live.ID != p.ID {
		t.Fatal("original provider changed after a rejected operation")
	}
}
