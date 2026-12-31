package resources

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (models *subagentModels) readOpenCode() {
	for _, a := range agent.AllKnown() {
		if base, _, _ := strings.Cut(a.ID, "@"); base != "opencode" {
			continue
		}
		home, _ := os.UserHomeDir()
		config := a.Path
		if a.WSL != "" {
			home = a.Home
			config, _ = agent.WSLOpen(a, config)
		}
		auth := filepath.Join(home, ".local", "share", "opencode", "auth.json")
		if a.WSL != "" {
			auth, _ = agent.WSLOpen(a, auth)
		}
		models.addOpenCode(a.ID, config, auth)
	}
}

func (models *subagentModels) addOpenCode(target, config, auth string) {
	// Mirror Magpie's openCodeProviders. The project renderer uses a
	// bare agent with no config path, so only auth.json contributes.
	providers := make(map[string]bool)
	if data, err := os.ReadFile(auth); err == nil {
		var keys map[string]json.RawMessage
		if json.Unmarshal(data, &keys) == nil {
			for id := range keys {
				providers[id] = true
			}
		}
	}
	if target == "opencode" {
		models.projectOpenCode = maps.Clone(providers)
	}
	for _, section := range []string{"provider", "providers"} {
		raw, ok := edit.GetJSON(config, section)
		if !ok {
			continue
		}
		var entries map[string]json.RawMessage
		if json.Unmarshal([]byte(raw), &entries) != nil {
			continue
		}
		for _, pid := range slices.Sorted(maps.Keys(entries)) {
			providers[pid] = true
			var p struct{ Models map[string]json.RawMessage }
			if json.Unmarshal(entries[pid], &p) != nil {
				continue
			}
			for _, key := range slices.Sorted(maps.Keys(p.Models)) {
				var m struct{ Name string }
				_ = json.Unmarshal(p.Models[key], &m)
				models.addOpenCodeModel(pid, key, m.Name, 0)
			}
		}
	}
	models.openCode[target] = providers
	for _, pid := range slices.Sorted(maps.Keys(providers)) {
		for _, m := range catalog.ProviderShared(pid) {
			models.addOpenCodeModel(pid, m.ID, m.Name, m.Context)
		}
	}
}

func (models *subagentModels) addOpenCodeModel(pid, key, name string, window int) {
	id := pid + "/" + key
	if pid == "" || key == "" || !validModelID(id) {
		return
	}
	models.add(subagentModel{id: id, name: cmp.Or(name, id), brand: "opencode", source: "OpenCode", window: widgets.ContextWindow(window)})
}

func validModelID(id string) bool {
	if pid, model, slash := strings.Cut(id, "/"); slash && (pid == "" || model == "") {
		return false
	}
	return len(id) <= 200 && !strings.ContainsFunc(id, unicode.IsSpace) && !strings.ContainsFunc(id, unicode.IsControl)
}

// Match the target file writers in Magpie's subagent_front.go. A model
// omitted from one target can still be valid for another recipient.
func (models subagentModels) writtenModel(target, id string, project bool) string {
	base, _, _ := strings.Cut(target, "@")
	pid, model, slash := strings.Cut(id, "/")
	switch base {
	case "claude":
		if claudeModelID(id) {
			return id
		}
	case "codex":
		if !claudeModelID(id) && (!slash || pid != "" && model != "" && models.codexProviders[strings.ToLower(pid)]) {
			return id
		}
	case "opencode":
		available := models.openCode[target]
		if project {
			available = models.projectOpenCode
		}
		if pid != "" && model != "" && available[pid] {
			return id
		}
	}
	return ""
}

func (models subagentModels) checkTargets(name, id, effort string, ids []string) error {
	if !validModelID(id) {
		return fmt.Errorf("%s 的模型 ID 应为模型名或供应商/模型，长度不超过 200 字节且无空白字符", name)
	}
	if effort != "" && !slices.Contains(library.SubagentEfforts, effort) {
		return fmt.Errorf("%s 的推理强度无效，请重新选择", name)
	}
	if hasCodex(ids) {
		if err := models.checkEffort(name, models.writtenModel("codex", id, false), effort); err != nil {
			return err
		}
	}
	if includesAgent(ids, "claude") && claudeModelID(id) {
		allowed := models.byID[id].efforts
		if effort != "" && len(allowed) > 0 && !slices.Contains(allowed, effort) {
			return fmt.Errorf("%s 的 Claude Code 模型 %s 不支持 %s，请选择默认或 %s", name, id, effort, strings.Join(allowed, "、"))
		}
	}
	return nil
}

func (models subagentModels) sameTargets(before subagentModels, id string, global, project []string) bool {
	if _, known := before.byID[id]; known {
		if _, stillListed := models.byID[id]; !stillListed {
			return false
		}
	}
	if hasCodex(global) || hasCodex(project) {
		written := models.writtenModel("codex", id, false)
		if models.gateway != before.gateway || !slices.Equal(models.codexModel(written).efforts, before.codexModel(written).efforts) {
			return false
		}
	}
	for _, target := range global {
		if models.writtenModel(target, id, false) != before.writtenModel(target, id, false) {
			return false
		}
	}
	for _, target := range project {
		if models.writtenModel(target, id, true) != before.writtenModel(target, id, true) {
			return false
		}
	}
	return true
}

func (models subagentModels) targetNote(target, id, effort string, project bool) string {
	model := models.writtenModel(target, id, project)
	note := "由 Agent 选择模型"
	if model != "" {
		note = "写入 " + bundleText(model)
	} else if id != "" {
		note = "省略模型，由 Agent 选择"
		if base, _, _ := strings.Cut(target, "@"); base == "opencode" {
			note += "（需已接入的供应商/模型）"
		}
	}
	if effort != "" {
		base, _, _ := strings.Cut(target, "@")
		if base == "claude" || base == "codex" {
			note += "  推理强度 " + effort
		} else {
			note += "，由 Agent 决定推理强度"
		}
	}
	return note
}

func (models subagentModels) showTargets(c *ui.Context, id, effort string, global, project []string) {
	for _, target := range global {
		widgets.KeyValue(c, target, models.targetNote(target, id, effort, false))
	}
	for _, target := range project {
		widgets.KeyValue(c, target+"  项目", models.targetNote(target, id, effort, true))
	}
	if hasCodex(global) || hasCodex(project) {
		route := models.gateway
		switch route {
		case "":
			route = "按请求模型路由"
		case provider.CodexSubagentLead:
			route = "优先跟随主模型"
		default:
			route = "优先使用 " + route
		}
		widgets.KeyValue(c, "Codex 子 Agent 网关策略", route)
	}
}

// The gateway reports the caller and purpose, not the library role name.
func recentCodexModel(calls []gateway.Call) string {
	for i := range calls {
		call := &calls[i]
		if call.Agent == "codex" && usage.PurposeOf(call.Kind) == "kind:collab_spawn" &&
			call.Status >= 200 && call.Status < 300 && !call.Canceled && call.Error == "" && call.Usage.Served != "" {
			return call.Time.Local().Format("01-02 15:04") + "  " + bundleText(call.Usage.Served)
		}
	}
	return ""
}
