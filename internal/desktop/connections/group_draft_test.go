package connections

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

func TestGroupDraftReviewAndEdit(t *testing.T) {
	defer i18n.Set(i18n.Lang())
	groupRedactionFixture(t)
	widgets.LoadDesign()
	if err := settings.Edit(func(s *settings.Settings) error {
		s.RedactNewGroups, s.GroupDraft = true, "first/first-model"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h := &providerEditorHost{t: t}
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}, Host: h}
	d.openGroupDraft(&ProviderCatalog{}, "")
	if h.sheet == nil || h.sheet.Apply != nil || !groupEditorTester(h.sheet, 560, 420).HasText("前往网关") {
		t.Fatal("drafting must not silently use an external gateway")
	}
	for _, id := range []string{"", "work"} {
		cat, err := ReadProviders(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		before := cat.Stored[id]
		target, err := groupDraftTarget()
		if err != nil || target.model != "first/first-model" {
			t.Fatal(target, err)
		}
		lang := "zh"
		if id != "" {
			lang = "ja"
		}
		calls := 0
		client := magpieapi.Client{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			var ask provider.DraftAsk
			if err := json.NewDecoder(r.Body).Decode(&ask); err != nil || r.URL.Path != "/api/groups/draft" ||
				ask.Text != "优先快速模型" || ask.Lang != lang || (ask.Before != nil) != (id != "") {
				t.Fatal("unexpected draft request", err, ask)
			}
			if id != "" && ask.Before.ID != id {
				t.Fatal("wrong edit target", ask.Before)
			}
			draft, err := provider.DraftGroup(r.Context(), ask, func(ctx context.Context, system, user string) (string, error) {
				return `{"id":"work","name":"工作","routing":"order","members":["first/first-model","second/second-model"],"roles":{"first/first-model":"快速回复"},"summary":"先询问主模型。","unmet":["没有视频模型"]}`, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			draft.Group.Redact = provider.RedactOff // never accept model-supplied privacy changes
			if err := json.NewEncoder(w).Encode(groupDraftReply{Draft: draft, Model: target.model}); err != nil {
				t.Fatal(err)
			}
		})}
		form := d.groupDraftSheet(cat, id, "智能草拟", target, nil, client)
		if _, err := form.Apply(t.Context()); err == nil || calls != 0 {
			t.Fatal("empty draft sent", err)
		}
		tt := groupEditorTester(form, 560, 600)
		changeCredentialField(t, tt, "路由需求", "优先快速模型")
		if !form.Dirty() {
			t.Fatal("input was not staged")
		}
		i18n.Set(lang)
		if _, err := form.Apply(t.Context()); err != nil || calls != 1 {
			t.Fatal(err, calls)
		}
		i18n.Set("zh")
		review := form.Next()
		if !review.Back || !review.CommitsParent || review.Dirty() {
			t.Fatal("invalid review lifecycle")
		}
		tt = groupEditorTester(review, 560, 600)
		if text := strings.Join(tt.Texts(), " "); !strings.Contains(text, "没有视频模型") || !strings.Contains(text, "快速回复") {
			t.Fatal("missing review details", text)
		}
		groups, err := provider.StoredGroups()
		if err != nil || groupByID(groups, "work").ID != before.ID {
			t.Fatal("draft saved without review", err)
		}
		if _, err := review.Apply(t.Context()); err != nil {
			t.Fatal(err)
		}
		got := storedRouteGroup(t, "work")
		if got.Redact != provider.RedactOn || !slices.Equal(got.Members, []string{"first/first-model", "second/second-model"}) {
			t.Fatal("bad proposal", got)
		}
		if id == "" {
			got.Note = "保留备注"
			got.Affinity = provider.AffinitySession
			if err := provider.SaveGroup(got); err != nil {
				t.Fatal(err)
			}
		} else if got.Note != "保留备注" || got.Affinity != provider.AffinitySession {
			t.Fatal("smart edit lost unrelated preferences", got)
		}
		if id == "" {
			if _, err := review.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
				t.Fatal("overwrote an existing group", err)
			}
		}
	}
}

func TestGroupDraftRejectsChangedModel(t *testing.T) {
	groupRedactionFixture(t)
	widgets.LoadDesign()
	if err := settings.Edit(func(s *settings.Settings) error {
		s.GroupDraft, s.Vision = "missing/old", "first/first-model"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	target, err := groupDraftTarget()
	if err != nil || target.model != "first/first-model" || target.picked != "missing/old" {
		t.Fatal("automatic replacement", target, err)
	}
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	client := magpieapi.Client{Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("sent to a different model") })}
	form := d.groupDraftSheet(&ProviderCatalog{}, "", "草稿", target, nil, client)
	tt := groupEditorTester(form, 560, 600)
	if !strings.Contains(strings.Join(tt.Texts(), " "), "已不可用") {
		t.Fatal("no fallback disclosure")
	}
	changeCredentialField(t, tt, "路由需求", "低成本")
	if err := settings.Edit(func(s *settings.Settings) error { s.GroupDraft = "second/second-model"; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := form.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal(err)
	}
}
