package resources

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/tidwall/jsonc"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"golang.org/x/sys/windows"
)

// Magpie removes a server by name from every matching Agent and profile.
// Offer only a single, unambiguous local file. Hooks use the opaque entry
// key and may additionally move Codex trust records in config.toml.
type discoveryRemoval struct {
	agent, path, trust string
	position, handlers int
	version            [32]byte
}

// Magpie can reuse a settled file by size and mtime alone. A config editor
// can preserve both. Only explicit scans and removal confirmations need a
// fresh parse so that the edit is based on the bytes we fingerprinted.
func refreshDiscoveryFiles() {
	filememo.DropKind("bytes")
	filememo.DropKind("plain json")
}

func discoveryRemovals(view *library.View, only string) map[string]discoveryRemoval {
	if len(view.FoundServers)+len(view.FoundHooks) == 0 {
		return nil
	}
	targets := make(map[string]*library.Target)
	for _, t := range library.Targets() {
		if !t.Gone && t.Agent.WSL == "" && !slices.Contains(settings.Ref().AgentsHidden, t.Agent.ID) {
			targets[t.Agent.ID] = t
		}
	}
	plans := make(map[string]discoveryRemoval)
	files := make(map[string][32]byte)
	fileVersion := func(path string) [32]byte {
		if version, ok := files[path]; ok {
			return version
		}
		files[path] = discoveryConfigVersion(path)
		return files[path]
	}
	add := func(key string, plan discoveryRemoval, source any) {
		if only != "" && only != key || targets[plan.agent] == nil || plan.path == "" {
			return
		}
		version := fileVersion(plan.path)
		if version == ([32]byte{}) {
			return
		}
		var trust [32]byte
		if plan.trust != "" {
			if _, err := os.Lstat(plan.trust); !errors.Is(err, os.ErrNotExist) {
				trust = fileVersion(plan.trust)
				if trust == ([32]byte{}) {
					return
				}
			}
		}
		plan.version = discoveryVersion([]any{source, version, trust})
		plans[key] = plan
	}
	paths := make(map[string]string)
	for _, agent := range view.Agents {
		paths[agent.ID] = agent.MCP
	}
	for _, f := range view.FoundServers {
		s := f.Server
		if f.Own || s == nil || s.Bundle != "" || len(f.Others) != 0 || len(s.Agents) != 1 {
			continue
		}
		id := s.Agents[0]
		t := targets[id]
		if t == nil || t.MCP == nil || t.MCP.WSL || paths[id] != t.MCP.Path {
			continue
		}
		if len(t.SameMCP)+len(t.MCP.Also)+len(t.MCP.Extra)+len(t.MCP.Managed) > 0 {
			continue
		}
		add("mcp:"+s.Name, discoveryRemoval{agent: id, path: t.MCP.Path}, s)
	}
	positions := map[[2]string]int{}
	for _, h := range view.FoundHooks {
		if h.Own != "" || h.Key == "" {
			continue
		}
		group := [2]string{h.Agent, h.Event}
		positions[group]++
		if len(h.Commands) == 0 {
			continue
		}
		plan := discoveryRemoval{agent: h.Agent, path: h.File, position: positions[group], handlers: len(h.Commands)}
		if h.Agent == "codex" {
			plan.trust = filepath.Join(filepath.Dir(h.File), "config.toml")
		}
		add("hook:"+h.Key, plan, h)
	}
	return plans
}

// Hash the original bytes, including fields Magpie omits from its parsed
// server and hook records. A replaced file or redirected parent also fails.
func discoveryConfigVersion(path string) [32]byte {
	var invalid [32]byte
	volume := filepath.VolumeName(path)
	if !filepath.IsAbs(path) || len(volume) != 2 || strings.Contains(path[2:], ":") {
		return invalid
	}
	drive, err := windows.UTF16PtrFromString(volume + "\\")
	if err != nil || windows.GetDriveType(drive) != windows.DRIVE_FIXED {
		return invalid
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil || !strings.EqualFold(real, filepath.Clean(path)) {
		return invalid
	}
	file, err := os.Open(path)
	if err != nil {
		return invalid
	}
	defer file.Close()
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &info) != nil || info.NumberOfLinks != 1 ||
		info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_READONLY) != 0 {
		return invalid
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return invalid
	}
	hash := sha256.Sum256(data)
	if !unambiguousConfig(path, data) {
		return invalid
	}
	return discoveryVersion([]any{info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow, hash})
}

func unambiguousConfig(path string, data []byte) bool {
	data = edit.TrimBOM(data)
	if strings.EqualFold(filepath.Ext(path), ".toml") {
		var doc map[string]any
		return edit.UnmarshalTOML(data, &doc) == nil
	}
	doc := jsonc.ToJSON(data)
	if !jsontext.Value(doc).IsValid() {
		return false
	}
	// OpenCode can hold a name under both layouts. Magpie deletes both.
	var root struct{ MCP map[string]json.RawMessage }
	if json.Unmarshal(doc, &root) != nil {
		return false
	}
	if raw := root.MCP["servers"]; raw != nil {
		var nested map[string]json.RawMessage
		if json.Unmarshal(raw, &nested) != nil {
			return false
		}
		for name := range nested {
			if _, ok := root.MCP[name]; ok {
				return false
			}
		}
	}
	return true
}

func (d *Library) confirmDiscoveryRemoval(lib *ResourceLibrary, item discoveryItem, plan discoveryRemoval) {
	backup := library.BackupDir()
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "移除原配置", Submit: "确认移除", Body: func(c *ui.Context) {
		widgets.KeyValue(c, item.title(), item.source)
		if item.kind == "hook" {
			widgets.Paragraph(c, fmt.Sprintf("从此 Agent 的全局配置中移除该事件下的第 %d 条未托管 Hook，整条记录中的 %d 个处理程序将一起移除。", plan.position, plan.handlers))
			if item.joins != "" {
				widgets.Paragraph(c, "保留资源库中的 Hook「"+bundleText(item.joins)+"」及其分配。")
			}
		} else {
			widgets.Paragraph(c, "从此 Agent 的全局配置中移除该 MCP 服务，影响使用这份配置的所有项目。")
		}
		widgets.SectionLabel(c, "源配置  "+plan.agent)
		widgets.Paragraph(c, plan.path)
		if plan.trust != "" {
			widgets.Paragraph(c, "Codex 可能同时调整其他 Hook 的信任记录。\n"+plan.trust)
		}
		widgets.SectionLabel(c, "Magpie 备份目录")
		widgets.Paragraph(c, backup)
		widgets.Paragraph(c, "写入前备份整个配置文件，随后同步资源库的 Agent 和项目分配。恢复时请从对应时间和 Agent 的备份中复制所需条目。")
	}, Apply: func(ctx context.Context) (string, error) {
		trashMu.Lock()
		defer trashMu.Unlock()
		if err := bundleCurrent(ctx, lib); err != nil {
			return "", err
		}
		filememo.Look(plan.path)
		if plan.trust != "" {
			filememo.Look(plan.trust)
		}
		refreshDiscoveryFiles()
		read := library.ReadMCP
		if item.kind == "hook" {
			read = library.Glance
		}
		view, err := read(nil)
		if err != nil {
			return "", errors.New("无法复核原配置，请重新扫描")
		}
		key := item.kind + ":" + item.key
		current, ok := discoveryRemovals(view, key)[key]
		if !ok || current != plan || backup != library.BackupDir() {
			return "", errors.New("来源、同名条目或配置文件已变化，请重新扫描")
		}
		if err := bundleCurrent(ctx, lib); err != nil {
			return "", err
		}
		var result *library.Result
		switch item.kind {
		case "mcp":
			result, err = library.RemoveFoundServer(item.key)
		case "hook":
			result, err = library.RemoveFoundHooks([]string{item.key})
		default:
			return "", core.ErrChanged
		}
		if result == nil {
			return "", errors.New("移除未完成，请核对源配置和备份目录后重新扫描")
		}
		message := "已移除 " + item.title()
		if result.Backup != "" {
			message += "\n本次备份\n" + result.Backup
		}
		if err != nil || len(result.Problems) > 0 {
			message += "\n请核对同步结果，必要时重新同步分配。"
		}
		return message, nil
	}, Success: func(message string) {
		d.Host.PromptSheet(&core.Sheet{Title: "移除结果", Body: func(c *ui.Context) {
			widgets.Paragraph(c, message)
			widgets.LinkRow(c, "重新扫描", "查看剩余的本机资源", d.Discover)
		}})
	}})
}
