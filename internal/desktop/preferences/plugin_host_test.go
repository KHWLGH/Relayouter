package preferences

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
)

// Magpie starts this test executable in place of Bun. Answer only the
// two host RPCs used by diagnostics. No plugin module is evaluated.
func init() {
	spec := os.Getenv("RELAYOUTER_TEST_HOOK_SPEC")
	if spec == "" || len(os.Args) < 2 || os.Args[1] != "run" {
		return
	}
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var call struct {
			ID     int64
			Method string
			Params struct {
				Plugins []struct{ Spec, Gateway string }
			}
		}
		if err := in.Decode(&call); err != nil {
			os.Exit(0)
		}
		var result any
		switch call.Method {
		case "init":
			entries := call.Params.Plugins
			if len(entries) != 1 || entries[0].Spec != spec || entries[0].Gateway != filepath.Join(spec, "hook.ts") {
				os.Exit(2)
			}
			item := plugin.Loaded{Spec: spec, Error: os.Getenv("RELAYOUTER_TEST_HOOK_ERROR")}
			result = map[string][]plugin.Loaded{"plugins": {item}}
		case "gatewayStates":
			result = map[string]plugin.GatewayState{spec: {Calls: 2, LastOutcome: "ready"}}
		default:
			os.Exit(3)
		}
		if err := out.Encode(map[string]any{"id": call.ID, "result": result}); err != nil {
			os.Exit(4)
		}
	}
}

func TestPluginHostRetry(t *testing.T) {
	d, _ := isolatedPluginEditor(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	spec := t.TempDir()
	page := t.TempDir()
	writePluginFixture(t, catalog.CachePath(), "{}") // no background catalog sync
	writePluginFixture(t, filepath.Join(page, "package.json"), `{"name":"static","magpie":{"page":{"file":"index.html"}}}`)
	writePluginFixture(t, filepath.Join(page, "index.html"), "<p>Local</p>")
	writePluginFixture(t, filepath.Join(spec, "package.json"), `{"name":"probe","magpie":{"hooks":"hook.ts"}}`)
	writePluginFixture(t, filepath.Join(spec, "hook.ts"), "export function onRequest() {}")
	writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{{Spec: page}, {Spec: spec}, {Spec: "disabled", Off: true}}})
	t.Setenv("MAGPIE_BUN", exe)
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:3456")
	t.Setenv("RELAYOUTER_TEST_HOOK_SPEC", spec)
	t.Setenv("RELAYOUTER_TEST_HOOK_ERROR", "fixture failed")
	was := plugin.ListInBackground(false)
	t.Cleanup(func() { plugin.ListInBackground(was) })
	t.Cleanup(plugin.Settle)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	info, err := readPluginInfo(spec, true)
	if err != nil || info.bunIssue != "" || plugin.Running() {
		t.Fatal("passive check failed", err)
	}
	detail := pluginDetail{canCheck: true}
	detail.info.Data = info
	check := func(retry, failed bool, want string) {
		t.Helper()
		report, err := info.inspectRuntime(ctx, retry)
		if err != nil || report.failed != failed || !strings.Contains(report.status+report.hooks, want) {
			t.Fatalf("unexpected host result: %+v %v", report, err)
		}
		detail.runtime.Data = report
		tt := ui.NewTester(func(c *ui.Context) { detail.runtimeBody(c, d) }, 458, 260)
		if tt.HasText("重新加载插件") != failed || tt.HasText("检查运行状态") == failed || !tt.HasText(want) {
			t.Fatal("wrong retry or status", tt.Texts())
		}
	}
	check(false, true, "fixture failed")
	t.Setenv("RELAYOUTER_TEST_HOOK_ERROR", "")
	check(false, true, "fixture failed") // an ordinary read keeps the host
	check(true, false, "调用 2 次")
	t.Setenv("RELAYOUTER_TEST_HOOK_ERROR", "unexpected second restart")
	check(true, false, "调用 2 次") // a stale retry must not restart a healthy host
	if cachedPluginRuntime().lastErrors[spec] != "" {
		t.Fatal("a recovered host still reports the old error")
	}
}
