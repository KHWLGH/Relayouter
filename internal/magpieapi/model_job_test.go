package magpieapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/gui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

// Exercise the real in-process handlers and gateway with a local fake model.
// The release overlay must keep both routes and the request's gateway.
func TestEngineNativeModelJobs(t *testing.T) {
	testenv.IsolateAccounts(t)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "private-skill-name") {
			t.Error("private skill name leaked")
		}
		reply := `["读取项目文件。"]`
		if strings.Contains(string(body), "prefer local-big") {
			reply = `{"name":"First","id":"first","summary":"Starts with local-big","members":["test-jobs/local-big","test-jobs/local-small"],"routing":"order"}`
		}
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"id": "msg_1", "type": "message", "role": "assistant", "model": "local-big", "content": []map[string]string{{"type": "text", "text": reply}}, "stop_reason": "end_turn", "usage": map[string]int{"input_tokens": 12, "output_tokens": 5}})
	}))
	t.Cleanup(upstream.Close)
	if err := provider.Save(provider.Provider{ID: "test-jobs", Name: "Jobs", Anthropic: upstream.URL, Key: "test", Models: []string{"local-big", "local-small"}, NoBalanceProbe: true}); err != nil {
		t.Fatal(err)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.Translate = "test-jobs/local-big"
		s.GroupDraft = s.Translate
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	gw := gateway.New()
	const path = "library/market/translate"
	in := map[string]any{"lang": "zh", "installed": true, "items": []library.TranslateItem{{Name: "private-skill-name", Text: "Reads files in this project."}}}
	if err := Local.ModelJob(t.Context(), gw, path, in, nil); err == nil {
		t.Fatal("accepted stopped gateway")
	}
	client := Client{Handler: gui.Handler(nil, gw)}
	var out struct {
		Texts      []string
		Unanswered bool
	}
	if err := client.ModelJob(t.Context(), gw, path, in, &out); err != nil || !out.Unanswered || calls.Load() != 0 {
		t.Fatal("translation without consent", out, err, calls.Load())
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.TranslateSkills = map[string]string{"test-jobs": settings.SkillsTranslated}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := client.ModelJob(t.Context(), gw, path, in, &out); err != nil || len(out.Texts) != 1 || out.Texts[0] != "读取项目文件。" || calls.Load() != 1 {
			t.Fatal("translation or cache", out, err, calls.Load())
		}
	}
	var draft provider.Draft
	if err := client.ModelJob(t.Context(), gw, "groups/draft", provider.DraftAsk{Text: "prefer local-big", Lang: "zh"}, &draft); err != nil || draft.Group.ID != "first" || calls.Load() != 2 {
		t.Fatal("draft", draft, err, calls.Load())
	}
	if gs, err := provider.StoredGroups(); err != nil || len(gs) > 0 {
		t.Fatal("draft persisted", gs, err)
	}
}
