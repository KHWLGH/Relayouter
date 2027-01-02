package datadir

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/pluginrt"
	"github.com/yetone/magpie/internal/settings"
	"gopkg.in/yaml.v3"
)

const routingGroup = "会话路由与账号亲和性（含会话和账号标识）"

// Only import known persistent state. Never mirror the source root, active
// gateway state, device identities, update hooks, pending jobs or caches.
var groups = []struct {
	title, files, dirs string
	optional           bool
}{
	{"供应商、路由和密钥",
		"providers.json caller-keys.json account-groups.json key-rates.json relay-prices.json maker-prices.json account-reorders.json account-ref.key oidc-rules.json relayouter-models.json",
		"icons mtls", false},
	{routingGroup, "turn-rules.json affinity.json", "", true},
	{"设置与配置方案",
		"settings.json profiles.json plugins.yml redact.key models.json claude-desktop.model claude-desktop.tiers.json relayouter-update-proxy.dat relayouter-model-picker.json relayouter-agent-lists.json",
		"masking", false},
	{"资源库、作品与记忆",
		"library.json memory.json mcp-hub-servers.json mcp-seen.json mcp-signins.json bili-plugins.json bili-saved.json relayouter-resource-sources-v1.json",
		"library artifacts mcp-icons skydive-memory", false},
	{"用量与额度历史",
		"usage.jsonl quotas.json quota-history.json group-history.json balance-history.json balance-probes.json credits-daily.json served.json usage-alerts.json wallet-spend.json",
		"usage-archive usage-others usage-remote", false},
	{"会话、请求归档与回收站",
		"session-labels.json gateway-sessions-hidden.json codex-title-key",
		"gateway-conversations kept-calls request-archive sessions trash relayouter-resource-trash", true},
	{"登录与账户状态",
		"logins.json seats.json cli-identity.json opencode-account.json sign-in-seen.json qianfan-auth.json qianwen-auth.json stepfun-auth.json",
		"app-signins claude-accounts kiro devin", true},
	{"第三方插件与授权",
		"plugins.json plugin-auth.json plugin-holds.json plugin-malware.json plugin-tools.json plugin-searches.json plugin-providers.json plugin-icons.json plugin-likes.json plugin-left-out.json relayouter-plugin-permissions.json",
		"plugins", true},
	{"备份计划与本机快照",
		"relayouter-autobackup.json autobackup.json",
		"auto-backups", true},
}

type file struct {
	name     string
	size     int64
	modified time.Time
	digest   [sha256.Size]byte
}

type Group struct {
	Title        string
	Selected     bool
	IncludesMTLS bool
	Bytes        int64
	Issue        string
	files        []file
}

func (g Group) Count() int { return len(g.files) }

type Preview struct {
	Source        string
	Groups        []Group
	Skipped       int
	GatewayPaused bool
	HTTPSExcluded bool
	hasProviders  bool
}

func (p Preview) Total() (int, int64) {
	var n int
	var size int64
	for _, g := range p.Groups {
		if g.Selected && g.Issue == "" {
			n += g.Count()
			size += g.Bytes
		}
	}
	return n, size
}

func (p Preview) ValidateSelection() error {
	var routing, providers bool
	for _, g := range p.Groups {
		if !g.Selected || g.Issue != "" {
			continue
		}
		if g.Title == routingGroup {
			routing = true
		}
		for _, f := range g.files {
			if f.name == "providers.json" {
				providers = true
				break
			}
		}
	}
	// Subscription-only profiles can have session bindings without
	// a providers file. Keep an existing file with its routing state.
	if routing && p.hasProviders && !providers {
		return errors.New("会话路由与账号亲和性需同时导入「供应商、路由和密钥」中的 providers.json")
	}
	if n, _ := p.Total(); n == 0 {
		return errors.New("请至少选择一项可导入的数据")
	}
	return nil
}

func category(name string) (int, bool) {
	for i, g := range groups {
		if slices.Contains(strings.Fields(g.files), name) {
			return i, false
		}
		if slices.Contains(strings.Fields(g.dirs), name) {
			return i, true
		}
	}
	return -1, false
}

// First launch only checks names. Opening files, parsing settings and
// walking subdirectories wait for an explicit import preview.
func hasMagpieData(dir string) (bool, error) {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		// Leave a linked or occupied source for the user to decide.
		return true, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if index, _ := category(strings.ToLower(entry.Name())); index >= 0 || strings.EqualFold(entry.Name(), "gateway-paused.json") {
			return true, nil
		}
	}
	return false, nil
}

func openSource(path string) (*os.Root, error) {
	info, err := os.Lstat(path)
	if err != nil || !filepath.IsAbs(path) || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("请选择可访问的本机配置目录，不能使用链接或目录联接")
	}
	return os.OpenRoot(path)
}

// The preview and commit both walk the selected trees. Detect additions,
// deletions, rotation and replacement, even if a new file has the same size.
func Scan(ctx context.Context, source string) (*Preview, error) {
	root, err := openSource(source)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	list, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	p := &Preview{Source: source, Groups: make([]Group, len(groups))}
	for i, g := range groups {
		p.Groups[i] = Group{Title: g.title, Selected: !g.optional}
	}
	for _, entry := range list {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := entry.Name()
		// Magpie treats even an unreadable pause file as paused. Its
		// contents are a list of agents to reconnect, local to Magpie.
		if strings.EqualFold(name, "gateway-paused.json") {
			p.GatewayPaused = true
		}
		if name == "providers.json" {
			p.hasProviders = true
		}
		idx, dir := category(name)
		if idx < 0 {
			// The HTTPS setting can migrate, but a custom server key cannot.
			// Identify the excluded folder without walking or reading it.
			if strings.EqualFold(name, "https") && entry.IsDir() {
				p.HTTPSExcluded = true
			}
			p.Skipped++
			continue
		}
		g := &p.Groups[idx]
		if g.Issue != "" {
			continue
		}
		err := fs.WalkDir(root.FS(), name, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if path == name && dir != d.IsDir() || d.Type()&os.ModeSymlink != 0 {
				return errors.New("含链接或路径类型不符")
			}
			if d.IsDir() {
				return nil
			}
			info, err := d.Info()
			if err != nil || !info.Mode().IsRegular() {
				return errors.New("含不可读取的文件")
			}
			if strings.HasSuffix(d.Name(), ".tmp") || strings.HasSuffix(d.Name(), ".json.lock") {
				return nil
			}
			item := file{name: filepath.FromSlash(path), size: info.Size(), modified: info.ModTime()}
			// Check the CA, key and revocation list against the preview too.
			// Stream large journals and package trees only once, at commit.
			if name == "mtls" {
				g.IncludesMTLS = true
			}
			fingerprint := !dir && !strings.HasSuffix(name, ".jsonl")
			switch path {
			case "mtls/ca.pem", "mtls/ca-key.pem", "mtls/local-ca.pem", "mtls/local-ca-key.pem", "mtls/clients.json":
				fingerprint = true
			}
			if fingerprint {
				data, err := readConfig(root, item)
				if err != nil {
					return err
				}
				item.digest = sha256.Sum256(data)
			}
			g.files = append(g.files, item)
			g.Bytes += item.size
			return nil
		})
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			g.Issue = "请检查 " + name + " 的格式、链接或读取权限"
			g.Selected = false
		}
	}
	p.Groups = slices.DeleteFunc(p.Groups, func(g Group) bool { return g.Count() == 0 && g.Issue == "" })
	if len(p.Groups) == 0 {
		return nil, errors.New("未找到可导入的数据，请选择包含 settings.json、providers.json 或用量记录的目录")
	}
	return p, nil
}

func readConfig(root *os.Root, f file) ([]byte, error) {
	data, err := root.ReadFile(f.name)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != f.size {
		return nil, errChanged
	}
	invalid := fmt.Errorf("请检查 %s 的格式", f.name)
	if f.name == "plugins.yml" {
		var config pluginrt.File
		if yaml.Unmarshal(data, &config) != nil || !slices.Contains([]string{"", "all", "essentials"}, config.Preset) {
			return nil, invalid
		}
		before := len(config.Plugins)
		config.Plugins = slices.DeleteFunc(config.Plugins, func(r pluginrt.Row) bool { return r.ID == "otel" })
		if len(config.Plugins) != before {
			return yaml.Marshal(config)
		}
	}
	if filepath.Ext(f.name) != ".json" {
		return data, nil
	}
	data = edit.TrimBOM(data)
	if !json.Valid(data) {
		return nil, invalid
	}
	switch f.name {
	case "turn-rules.json", "affinity.json":
		// Both are conversation-keyed maps. Preserve the original bytes,
		// including optional fields. The gateway applies its own expiry.
		var records map[string]struct {
			At   time.Time
			Who  string
			Turn *int
			By   *struct{ Model string }
		}
		if json.Unmarshal(data, &records) != nil || records == nil {
			return nil, invalid
		}
		for _, rec := range records {
			if rec.At.IsZero() || f.name == "affinity.json" && rec.Who == "" ||
				f.name == "turn-rules.json" && (rec.Turn == nil || rec.By == nil) {
				return nil, invalid
			}
		}
	case "settings.json", "plugins.json", "providers.json", "library.json", "autobackup.json", "relayouter-autobackup.json":
		var fields map[string]json.RawMessage
		if json.Unmarshal(data, &fields) != nil || fields == nil {
			return nil, invalid
		}
		switch f.name {
		case "settings.json":
			var cfg settings.Settings
			if json.Unmarshal(data, &cfg) != nil {
				return nil, invalid
			}
			for key := range fields {
				switch strings.ToLower(key) {
				case "otel", "updatehook", "updatehooktoken", "updatesource", "updatemirror", "updatechannel", "updateskip", "updateevery", "autorestart", "noautoupdate", "noautodownload", "noupdatepill", "nostats", "nousagestats":
					delete(fields, key)
				}
			}
			fields["noStats"] = json.RawMessage("true")
			fields["noUsageStats"] = json.RawMessage("true")
		case "plugins.json":
			// Preserve unrecognized options and auth data. Imported code
			// requires an explicit enable in the new directory.
			for key, raw := range fields {
				if !strings.EqualFold(key, "plugins") {
					continue
				}
				var plugins []map[string]json.RawMessage
				if json.Unmarshal(raw, &plugins) != nil {
					return nil, invalid
				}
				for _, plugin := range plugins {
					if plugin == nil {
						return nil, invalid
					}
					for k := range plugin {
						if strings.EqualFold(k, "off") || strings.EqualFold(k, "autoUpdate") {
							delete(plugin, k)
						}
					}
					plugin["off"] = json.RawMessage("true")
					plugin["autoUpdate"] = json.RawMessage(`"off"`)
				}
				fields[key], err = json.Marshal(plugins)
				if err != nil {
					return nil, err
				}
			}
		case "providers.json", "library.json":
			return data, nil
		default:
			// Never prune backups belonging to the original installation.
			for k := range fields {
				if strings.EqualFold(k, "dir") {
					delete(fields, k)
				}
			}
		}
		return json.MarshalIndent(fields, "", "  ")
	}
	return data, nil
}

var errChanged = errors.New("来源已变化，请重新预览后再导入")

func (s State) Import(ctx context.Context, p *Preview) error {
	if err := p.ValidateSelection(); err != nil {
		return err
	}
	profile := Profile{
		Name:          "导入于 " + time.Now().Format("2006-01-02 15:04:05"),
		ImportedPause: s.Active == "" && p.GatewayPaused,
	}
	return s.create(ctx, profile, func(dir string) error {
		source, err := openSource(p.Source)
		if err != nil {
			return err
		}
		defer source.Close()
		dest, err := os.OpenRoot(dir)
		if err != nil {
			return err
		}
		defer dest.Close()
		for _, g := range p.Groups {
			if !g.Selected || g.Issue != "" {
				continue
			}
			for _, f := range g.files {
				if err := ctx.Err(); err != nil {
					return err
				}
				if err := copyFile(ctx, source, dest, f); err != nil {
					return err
				}
			}
		}
		after, err := Scan(ctx, p.Source)
		if err != nil {
			return err
		}
		if s.Active == "" && after.GatewayPaused != p.GatewayPaused {
			return errChanged
		}
		for _, g := range p.Groups {
			if !g.Selected {
				continue
			}
			i := slices.IndexFunc(after.Groups, func(other Group) bool { return other.Title == g.Title })
			if i < 0 || after.Groups[i].Issue != "" || !slices.Equal(g.files, after.Groups[i].files) {
				return errChanged
			}
		}
		return nil
	})
}

func copyFile(ctx context.Context, src, dst *os.Root, f file) error {
	info, err := src.Lstat(f.name)
	if err != nil || !info.Mode().IsRegular() || info.Size() != f.size || !info.ModTime().Equal(f.modified) {
		return errChanged
	}
	if dir := filepath.Dir(f.name); dir != "." {
		if err := dst.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	if f.digest != [sha256.Size]byte{} {
		data, err := readConfig(src, f)
		if err != nil {
			return err
		}
		if sha256.Sum256(data) != f.digest {
			return errChanged
		}
		return dst.WriteFile(f.name, data, 0600)
	}
	in, err := src.Open(f.name)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := dst.OpenFile(f.name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	written, err := io.Copy(out, contextReader{ctx, in})
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if written != f.size {
		return errChanged
	}
	return nil
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(b)
}
