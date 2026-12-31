package resources

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func TestSubagentTargetModels(t *testing.T) {
	isolateResources(t)
	entries := []provider.Entry{
		{ID: "demo/review", Name: "Review", Efforts: []string{"medium", "high"}},
		{ID: "group/backup", Group: "backup", Efforts: []string{"low"}},
	}
	models := subagentChoices(entries, "group/backup", &settings.Settings{})
	config, auth := filepath.Join(t.TempDir(), "opencode.json"), filepath.Join(t.TempDir(), "auth.json")
	if err := os.WriteFile(config, []byte(`{"provider":{"demo":{"models":{"specific":{"name":"Local model"}}}}, "providers":{"test-v2":{"models":{"other":{}}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(auth, []byte(`{"signed-in":{"key":"private-fixture"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	models.addOpenCode("opencode", config, auth)
	for _, test := range []struct {
		target, model    string
		project, written bool
	}{
		{"opencode", "demo/review", false, true},
		{"opencode", "demo/specific", true, false},
		{"opencode", "test-v2/other", false, true},
		{"opencode", "signed-in/example", true, true},
		{"opencode@wsl:linux", "demo/specific", false, false},
		{"opencode", "group/backup", false, false},
		{"opencode", "demo/", false, false},
		{"codex@wsl:linux", "demo/review", false, true},
		{"codex", "codex/native", false, true},
		{"codex", "test-v2/other", false, false},
		{"codex", "sonnet", true, false},
		{"codex", "gpt-example", true, true},
		{"claude", "claude-test", false, true},
		{"claude", "inherit", true, true},
		{"claude", "demo/review", false, false},
		{"cursor", "sonnet", false, false},
	} {
		if got := models.writtenModel(test.target, test.model, test.project); (got == test.model) != test.written {
			t.Fatalf("target %q, model %q, project %v wrote %q", test.target, test.model, test.project, got)
		}
	}
	choices := func(id string) []string {
		var out []string
		for _, m := range models.choicesFor("", []string{id}) {
			out = append(out, m.id)
		}
		return out
	}
	openCode := choices("opencode")
	if !slices.Contains(openCode, "demo/specific") || !slices.Contains(openCode, "test-v2/other") ||
		slices.Contains(openCode, "group/backup") || slices.Contains(choices("codex"), "test-v2/other") || len(choices("cursor")) != 1 {
		t.Fatal("model choices escaped target", openCode)
	}
	if models.checkTargets("reviewer", "test-v2/other", "high", []string{"codex"}) == nil ||
		models.checkTargets("reviewer", "test-v2/other", "high", []string{"opencode"}) != nil ||
		models.checkTargets("reviewer", "bad id", "", nil) == nil || models.checkTargets("reviewer", "", "invalid", nil) == nil {
		t.Fatal("fallback or field validation missing")
	}
	changed := models
	changed.gateway = provider.CodexSubagentLead
	if models.sameTargets(changed, "demo/review", nil, []string{"codex"}) || !models.sameTargets(changed, "sonnet", []string{"claude"}, nil) {
		t.Fatal("gateway recheck ignored recipients")
	}
}

func TestSubagentRecentCodexServedModel(t *testing.T) {
	calls := []gateway.Call{
		{Agent: "codex", Kind: "collab_spawn", Status: 503, Usage: gateway.Usage{Served: "failed"}},
		{Agent: "codex", Status: 200, Usage: gateway.Usage{Served: "lead"}},
		{Agent: "codex", Kind: "collab_spawn", Status: 200, Model: "asked", Usage: gateway.Usage{Served: "actual"}},
	}
	if got := recentCodexModel(calls); !strings.HasSuffix(got, "actual") || recentCodexModel(calls[:2]) != "" {
		t.Fatal("actual model must come from the last successful subagent reply", got)
	}
}
