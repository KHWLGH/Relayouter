package preferences

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func checkWebDAVAddress(address string) error {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || strings.ContainsAny(address, "?#") {
		return errors.New("请输入 WebDAV 目录地址，账号和密码请单独填写")
	}
	return nil
}

func checkWebDAVCredentials(cfg davsync.Config) error {
	if cfg.Passphrase == "" || cfg.User != "" && cfg.Password == "" {
		return errors.New("请填写同步口令和对应的服务密码")
	}
	if cfg.Password == cfg.Passphrase {
		return errors.New("同步口令必须与服务密码分开设置")
	}
	return nil
}

// Load also returns false for an unreadable setup. Never treat that as a
// new install, or replace another backend from the WebDAV editor.
func (s syncStatus) webDAVConfig() (davsync.Config, error) {
	cfg, ok := davsync.Load()
	if !ok && s.server == "" {
		if _, err := os.Lstat(filepath.Join(settings.Dir(), "sync.json")); !errors.Is(err, os.ErrNotExist) {
			return davsync.Config{}, errors.New("已有同步配置无法读取，请先检查本机配置")
		}
		return davsync.Config{AutoEvery: davsync.Manual}, nil
	}
	if !ok || !s.webDAV || cfg.Kind() != "WebDAV" || syncTarget(cfg) != s.target {
		return davsync.Config{}, core.ErrChanged
	}
	return cfg, nil
}

type webDAVForm struct {
	address, user, password, passphrase, repeat string
	providers, preferences, profiles, agents    bool
	library, skills, mcp, memory, keys          bool
	keepAddress, confirmed                      bool
}

func newWebDAVForm(cfg davsync.Config) webDAVForm {
	enabled := func(v *bool) bool { return v == nil || *v }
	// Signed URLs and embedded logins must never enter an input or its undo
	// history. Retrieve the original only after rechecking the target on save.
	address := cfg.URL
	keep := address != "" && checkWebDAVAddress(address) != nil
	if keep {
		address = ""
	}
	return webDAVForm{
		address: address, keepAddress: keep, user: cfg.User,
		providers: enabled(cfg.Providers), preferences: enabled(cfg.Settings), profiles: enabled(cfg.Profiles),
		agents: cfg.Agents, keys: cfg.Keys, library: enabled(cfg.Library), skills: enabled(cfg.Skills),
		mcp: enabled(cfg.MCP), memory: enabled(cfg.Memory),
	}
}

func (f webDAVForm) save(s syncStatus) error {
	if !f.confirmed {
		return errors.New("请先确认将 WebDAV 配置保存在本机")
	}
	cfg, err := s.webDAVConfig()
	if err != nil {
		return err
	}
	address, user := strings.TrimSpace(f.address), strings.TrimSpace(f.user)
	if f.keepAddress && s.webDAV && address == "" {
		address = cfg.URL
	} else if err := checkWebDAVAddress(address); err != nil {
		return err
	}
	// Reuse credentials only for the exact target the user reviewed.
	if address != cfg.URL || user != cfg.User {
		if cfg.Password != "" && f.password == "" {
			return errors.New("地址或用户名已变化，请重新输入服务密码")
		}
		cfg.Passphrase = ""
	}
	cfg.URL, cfg.User = address, user
	if f.password != "" {
		cfg.Password = f.password
	}
	if f.passphrase != f.repeat {
		return errors.New("两次输入的同步口令不一致")
	}
	if f.passphrase != "" {
		cfg.Passphrase = f.passphrase
	}
	if err := checkWebDAVCredentials(cfg); err != nil {
		return err
	}
	cfg.Providers, cfg.Settings, cfg.Profiles = &f.providers, &f.preferences, &f.profiles
	cfg.Library, cfg.Skills, cfg.MCP, cfg.Memory = &f.library, &f.skills, &f.mcp, &f.memory
	cfg.Agents, cfg.Keys = f.agents, f.keys
	if len(cfg.Synced()) == 0 && !cfg.SignIns && !cfg.Usage && !cfg.Pages {
		return errors.New("请至少选择一项同步内容")
	}
	return syncFailure(davsync.Configure(cfg))
}

func (p *backupPage) configureWebDAV(s syncStatus) {
	title := "配置 WebDAV"
	if s.webDAV {
		title = "WebDAV 设置"
	}
	p.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		cfg, err := s.webDAVConfig()
		if err != nil {
			return nil, err
		}
		f := newWebDAVForm(cfg)
		initial := f
		return &core.Sheet{Title: title, Submit: "仅保存配置", Transient: true, Dirty: func() bool {
			return f != initial
		}, Body: func(c *ui.Context) {
			if s.webDAV {
				widgets.KeyValue(c, s.mode, "保留原定时设置 → "+s.interval)
				widgets.Paragraph(c, "地址和用户名不变时，留空可沿用已有密码和口令。更换目标时请重新输入。")
			} else {
				widgets.Paragraph(c, "首次配置使用手动双向同步。保存后点击「同步预览」，核对差异并确认后才会同步。")
			}
			if initial.keepAddress {
				label := "撤销更换地址"
				if f.keepAddress {
					widgets.Paragraph(c, "已隐藏含特殊参数的 WebDAV 地址。保存时会原样保留。")
					label = "更换 WebDAV 地址"
				}
				widgets.Button(c, label, false, func() {
					// Credentials typed for one address stay with that target.
					f.keepAddress = !f.keepAddress
					f.address, f.user = "", initial.user
					f.password, f.passphrase, f.repeat = "", "", ""
				})
			}
			if !f.keepAddress {
				widgets.Input(c, "WebDAV 地址", "https://…", &f.address)
			}
			widgets.Input(c, "用户名", "匿名访问可留空", &f.user)
			widgets.Input(c, "服务密码", "用于登录 WebDAV", &f.password).Password()
			widgets.Input(c, "同步口令", "用于加密文件，与服务密码分开设置", &f.passphrase).Password()
			widgets.Input(c, "确认同步口令", "再次输入同步口令", &f.repeat).Password()
			widgets.SectionLabel(c, "同步范围")
			widgets.Checked(c, "供应商与路由组", &f.providers)
			widgets.Checked(c, "偏好设置（不含本机设置）", &f.preferences)
			widgets.Checked(c, "配置方案", &f.profiles)
			widgets.Checked(c, "Agent 配置", &f.agents)
			widgets.Checked(c, "资源库", &f.library)
			if f.library {
				backupLibraryChecks(c, &f.skills, &f.mcp)
			}
			widgets.Checked(c, "记忆", &f.memory)
			widgets.Checked(c, "上传时包含密钥", &f.keys)
			if s.webDAV {
				widgets.Paragraph(c, "其余同步选项沿用原配置，详情见「同步状态」。")
			}
			widgets.Rule(c)
			widgets.Paragraph(c, "服务密码和同步口令会写入本机配置。保存时不会连接服务器。")
			widgets.Checked(c, "确认保存在本机", &f.confirmed)
		}, Dismiss: func() {
			f = webDAVForm{}
		}, Apply: func(ctx context.Context) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			return "", f.save(s)
		}, Success: func(string) {
			p.refresh()
			p.Tell("已保存 WebDAV 配置，可打开同步预览")
		}}, ctx.Err()
	})
}
