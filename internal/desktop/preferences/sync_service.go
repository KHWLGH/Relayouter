package preferences

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

var syncServices = []widgets.NamedValue{
	{Value: "WebDAV", Name: "WebDAV"},
	{Value: "S3", Name: "S3"},
	{Value: "GitHub", Name: "GitHub"},
	{Value: "Azure", Name: "Azure Blob"},
}

// Load also returns false for an unreadable setup. Never overwrite one as
// if this were a new install, or use a password from a stale editor.
func (s syncStatus) editConfig() (davsync.Config, error) {
	cfg, ok := davsync.Load()
	if !ok && s.server == "" {
		if _, err := os.Lstat(filepath.Join(settings.Dir(), "sync.json")); !errors.Is(err, os.ErrNotExist) {
			return davsync.Config{}, errors.New("已有同步配置无法读取，请先检查本机配置")
		}
		return davsync.Config{AutoEvery: davsync.Manual}, nil
	}
	if !ok || syncTarget(cfg) != s.target {
		return davsync.Config{}, core.ErrChanged
	}
	return cfg, nil
}

// A retained server has service credentials, but no encryption passphrase.
// Never carry the active server's credentials into another service.
func serviceConfig(cfg davsync.Config, kind string) davsync.Config {
	if cfg.Kind() == kind {
		return cfg
	}
	server, _ := cfg.Kept(kind)
	cfg.URL, cfg.User, cfg.Password = server.URL, server.User, server.Password
	cfg.Endpoint, cfg.Region, cfg.PathStyle = server.Endpoint, server.Region, server.PathStyle
	cfg.Branch, cfg.GitName, cfg.GitEmail = server.Branch, server.GitName, server.GitEmail
	cfg.UserAgent, cfg.Passphrase = server.UserAgent, ""
	cfg.Keys, cfg.SignIns, cfg.SessionTitles = false, false, false
	return cfg
}

type syncForm struct {
	kind, address, user, password, passphrase, repeat         string
	endpoint, region, userAgent, branch, gitName, gitEmail    string
	pathStyle, keepAddress, confirmed                         bool
	providers, preferences, profiles, agents, agentFiles      bool
	library, skills, mcp, memory, keys, localProviderSettings bool
	usage, titles, pages, signIns                             bool
}

func safeSyncURL(address string, schemes ...string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(address, "?#") {
		return false
	}
	return len(schemes) == 0 || slices.Contains(schemes, u.Scheme)
}

func s3EndpointURL(endpoint string) string {
	if !strings.Contains(endpoint, "://") {
		return "https://" + endpoint
	}
	return endpoint
}

func newSyncForm(cfg davsync.Config, kind string) syncForm {
	cfg = serviceConfig(cfg, kind)
	enabled := func(v *bool) bool { return v == nil || *v }
	f := syncForm{
		kind: kind, address: cfg.URL, user: cfg.User,
		endpoint: cfg.Endpoint, region: cfg.Region, pathStyle: cfg.PathStyle, userAgent: cfg.UserAgent,
		branch: cfg.Branch, gitName: cfg.GitName, gitEmail: cfg.GitEmail,
		providers: enabled(cfg.Providers), preferences: enabled(cfg.Settings), profiles: enabled(cfg.Profiles),
		agents: cfg.Agents, agentFiles: cfg.AgentFiles, keys: cfg.Keys, localProviderSettings: cfg.ProviderSettingsHere,
		library: enabled(cfg.Library), skills: enabled(cfg.Skills), mcp: enabled(cfg.MCP), memory: enabled(cfg.Memory),
		usage: cfg.Usage, titles: cfg.SessionTitles, pages: cfg.Pages, signIns: cfg.SignIns,
	}
	if cfg.Azure() {
		f.address = cfg.AzureContainerURL()
	}
	// Keep signed URLs and embedded credentials out of inputs and undo history.
	if cfg.URL != "" && (!safeSyncURL(f.address) || cfg.Endpoint != "" && !safeSyncURL(s3EndpointURL(cfg.Endpoint), "http", "https")) {
		f.address, f.endpoint, f.keepAddress = "", "", true
	}
	return f
}

func (f syncForm) destination(cfg *davsync.Config) error {
	address := strings.TrimSpace(f.address)
	cfg.Container, cfg.GoogleSignIn = "", ""
	if f.keepAddress {
		if cfg.URL == "" || cfg.Kind() != f.kind || address != "" {
			return core.ErrChanged
		}
	} else if f.kind != "Azure" {
		cfg.URL = address
	}
	switch f.kind {
	case "WebDAV":
		if !f.keepAddress && !safeSyncURL(address, "http", "https") {
			return errors.New("请输入 WebDAV 目录地址，账号和密码请单独填写")
		}
		cfg.User, cfg.UserAgent = strings.TrimSpace(f.user), f.userAgent
	case "S3":
		if !f.keepAddress {
			if !cfg.S3() && !strings.Contains(address, "://") {
				cfg.URL = "s3://" + address
			}
			cfg.Endpoint = strings.TrimSpace(f.endpoint)
			if !safeSyncURL(cfg.URL, "s3") || cfg.Endpoint != "" && !safeSyncURL(s3EndpointURL(cfg.Endpoint), "http", "https") {
				return errors.New("请检查 S3 存储桶和服务端点，密钥请单独填写")
			}
		}
		cfg.Region, cfg.PathStyle = strings.TrimSpace(f.region), f.pathStyle
		cfg.User, cfg.UserAgent = strings.TrimSpace(f.user), f.userAgent
		if cfg.User == "" {
			return errors.New("请填写 S3 访问密钥 ID")
		}
	case "GitHub":
		if !f.keepAddress && !cfg.GitHub() {
			cfg.URL = "github://" + strings.TrimPrefix(address, "https://github.com/")
		}
		cfg.Branch = strings.TrimSpace(f.branch)
		cfg.GitName, cfg.GitEmail = strings.TrimSpace(f.gitName), strings.TrimSpace(f.gitEmail)
	case "Azure":
		return f.azureDestination(cfg)
	default:
		return errors.New("请选择支持的同步服务")
	}
	return nil
}

func (f syncForm) azureDestination(cfg *davsync.Config) error {
	address := strings.TrimSpace(f.address)
	// Only accept a SAS link for the container it names. The masked field
	// can supply the whole link, including the address on a new setup.
	secret := strings.TrimSpace(f.password)
	if strings.Contains(secret, "://") {
		raw, _, signed := strings.Cut(secret, "?")
		if !signed || f.keepAddress || address != "" && raw != address {
			return errors.New("请检查 SAS 链接是否完整且与容器地址一致")
		}
		address = raw
	}
	// A saved custom Blob endpoint need not be a portal or emulator URL.
	// Keep its exact storage address when editing other settings.
	if f.keepAddress || cfg.Azure() && address == cfg.AzureContainerURL() {
		return nil
	}
	target, endpoint, _, err := davsync.ParseAzureContainer(address)
	if err != nil || !safeSyncURL(address, "http", "https") || !safeSyncURL(target, "azure") {
		return errors.New("请填写 Azure 容器地址，将 SAS 链接粘贴到下方密钥栏")
	}
	// ParseAzureContainer recognizes the default service by hostname alone.
	if u, _ := url.Parse(address); endpoint == "" && u.Port() != "" {
		endpoint = u.Scheme + "://" + u.Host
	}
	cfg.URL, cfg.Endpoint = target, endpoint
	return nil
}

func (f syncForm) config(s syncStatus, temporary bool) (davsync.Config, error) {
	active, err := s.editConfig()
	if err != nil {
		return davsync.Config{}, err
	}
	saved := serviceConfig(active, f.kind)
	cfg := saved
	if err := f.destination(&cfg); err != nil {
		return davsync.Config{}, err
	}
	same := cfg.URL == saved.URL && cfg.User == saved.User && cfg.Endpoint == saved.Endpoint &&
		cfg.Region == saved.Region && cfg.PathStyle == saved.PathStyle && cfg.Branch == saved.Branch
	if cfg.Kind() != f.kind {
		return davsync.Config{}, errors.New("地址与所选的同步服务不符")
	}
	if !same {
		cfg.Password, cfg.Passphrase = "", ""
	}
	if f.password != "" {
		cfg.Password = f.password
		if cfg.GitHub() || cfg.Azure() {
			cfg.Password = strings.TrimSpace(f.password)
		}
		if cfg.Azure() {
			if _, token, ok := strings.Cut(cfg.Password, "?"); ok {
				cfg.Password = token
			}
		}
	}
	if cfg.Password == "" {
		// Configure treats removing a username as switching to anonymous
		// access. A password-only login could instead inherit the old token.
		anonymous := cfg.User == "" && (saved.User != "" || saved.Password == "")
		if f.kind != "WebDAV" || !anonymous && !same {
			return davsync.Config{}, errors.New("请填写当前目标的服务密码、访问令牌或密钥")
		}
	}
	if !temporary && f.passphrase != f.repeat {
		return davsync.Config{}, errors.New("两次输入的同步口令不一致")
	}
	if f.passphrase != "" {
		cfg.Passphrase = f.passphrase
	}
	if strings.TrimSpace(cfg.Passphrase) == "" || cfg.Password == cfg.Passphrase {
		return davsync.Config{}, errors.New("请填写独立的同步口令，与服务凭据分开设置")
	}
	if err := davsync.Check(cfg); err != nil {
		switch f.kind {
		case "GitHub":
			return davsync.Config{}, errors.New("请检查私有仓库路径、分支和令牌，提交者姓名和邮箱需同时填写或留空")
		case "Azure":
			return davsync.Config{}, errors.New("请检查 Azure 容器地址、SAS 令牌或账户密钥")
		default:
			return davsync.Config{}, errors.New("请检查同步地址、端点和高级设置")
		}
	}
	if f.signIns && (!same || !saved.SignIns) && settings.AccountDiscoveryOff() {
		return davsync.Config{}, errors.New("同步登录状态前，请在隐私与安全中开启「发现订阅账号」")
	}
	cfg.Providers, cfg.Settings, cfg.Profiles = &f.providers, &f.preferences, &f.profiles
	cfg.Library, cfg.Skills, cfg.MCP, cfg.Memory = &f.library, &f.skills, &f.mcp, &f.memory
	cfg.Agents, cfg.AgentFiles, cfg.Keys = f.agents, f.agentFiles, f.keys
	cfg.Usage, cfg.SessionTitles, cfg.Pages = f.usage, f.usage && f.titles, f.pages
	cfg.SignIns, cfg.ProviderSettingsHere = f.signIns, f.localProviderSettings
	if len(cfg.Synced()) == 0 && !cfg.SignIns && !cfg.Usage && !cfg.Pages {
		return davsync.Config{}, errors.New("请至少选择一项同步内容")
	}
	return cfg, nil
}

func (f syncForm) save(s syncStatus) error {
	if !f.confirmed {
		return errors.New("请先确认将同步配置保存在本机")
	}
	cfg, err := f.config(s, false)
	if err != nil {
		return err
	}
	return syncFailure(davsync.Configure(cfg))
}
