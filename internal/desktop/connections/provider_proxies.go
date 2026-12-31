package connections

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/appupdate"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"golang.org/x/crypto/ssh"
)

// Keep addresses and login fields out of the list and the editable snapshot.
// A group's digest also covers changes to its members' credentials.
type proxyRow struct {
	id, name, protocol, uses string
	hasUser, hasPass, hasKey bool
	members                  []string
	models                   []string
	mode                     string
	digest                   [sha256.Size]byte
}

func proxyDisplayName(p settings.NamedProxy) string {
	name := strings.TrimSpace(p.Name)
	if strings.ContainsAny(name, "@/\\") || strings.IndexFunc(name, unicode.IsControl) >= 0 || redact.Scrub(name) != name {
		return ""
	}
	for _, private := range []string{p.URL, p.User, p.Pass, p.Key, p.HostKey} {
		if private != "" && (name == private || len(private) >= 4 && strings.Contains(name, private)) {
			return ""
		}
	}
	return name
}

func proxyProtocol(address string) string {
	scheme, _, found := strings.Cut(address, "://")
	if !found {
		return "HTTP"
	}
	switch strings.ToLower(scheme) {
	case "http", "https", "socks5", "socks5h", "ssh":
		return strings.ToUpper(scheme)
	}
	return "代理"
}

func proxyReferences(s *settings.Settings, id, updateProxy string, uses []provider.ProxyUse) (string, []string) {
	ref := settings.ProxyRef(id)
	var labels []string
	for _, item := range []struct{ value, label string }{
		{s.Proxy, "全局"}, {s.PluginProxy, "插件下载"}, {updateProxy, "Relayouter 更新"},
		{s.UpdateProxy, "Magpie 应用更新"}, {s.SyncProxy, "同步与备份"},
	} {
		if strings.TrimSpace(item.value) == ref {
			labels = append(labels, item.label)
		}
	}
	var providers, accounts, groups int
	for _, use := range uses {
		switch {
		case use.Account != "":
			accounts++
		case use.Model == "":
			providers++
		}
	}
	// Model overrides may outlive their provider. Count from the settings
	// snapshot, including entries that ProxyUses cannot associate with one.
	var models []string
	for model, choice := range s.ModelProxies {
		if strings.TrimSpace(choice) == ref {
			models = append(models, model)
		}
	}
	slices.Sort(models)
	for _, group := range s.Proxies {
		if slices.Contains(group.Members, id) {
			groups++
		}
	}
	for _, item := range []struct {
		n     int
		label string
	}{
		{providers, "供应商"}, {accounts, "账号或密钥"}, {len(models), "模型"}, {groups, "代理组"},
	} {
		if item.n > 0 {
			labels = append(labels, fmt.Sprintf("%s %d", item.label, item.n))
		}
	}
	return strings.Join(labels, "，"), models
}

var errProxyReferences = errors.New("无法读取供应商配置，请检查文件后重试")

func readProxyRows(ctx context.Context) ([]proxyRow, error) {
	s, err := settings.RefChecked()
	if err != nil {
		return nil, errors.New("无法读取代理设置，请检查配置文件后重试")
	}
	if provider.FileError() != nil {
		return nil, errProxyReferences
	}
	updateProxy, err := appupdate.LoadProxy()
	if err != nil {
		return nil, err
	}
	rows := make([]proxyRow, 0, len(s.Proxies))
	for _, p := range s.Proxies {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row := proxyRow{
			id: p.ID, name: proxyDisplayName(p),
			digest: savedProxyDigest(p, s.Proxies),
		}
		row.uses, row.models = proxyReferences(s, p.ID, updateProxy, provider.ProxyUses(p.ID))
		if p.IsGroup() {
			row.members, row.mode = slices.Clone(p.Members), p.Mode
		} else {
			row.protocol = proxyProtocol(p.URL)
			row.hasUser, row.hasPass, row.hasKey = p.User != "", p.Pass != "", p.Key != ""
		}
		rows = append(rows, row)
	}
	return rows, ctx.Err()
}

type proxyDraft struct {
	before                   proxyRow
	name                     string
	address, user, pass, key providerValue
	group                    bool
	members                  []string
	mode                     string
}

func editProxyDraft(row proxyRow) proxyDraft {
	return proxyDraft{before: row, name: row.name, group: len(row.members) > 0,
		members: slices.Clone(row.members), mode: row.mode}
}

func (v proxyDraft) groupValue(p settings.NamedProxy, rows []proxyRow, all []settings.NamedProxy) (settings.NamedProxy, error) {
	p.Members, p.Mode = slices.Clone(v.members), v.mode
	if p.Mode != settings.ProxyInOrder && p.Mode != settings.ProxyLowestLatency {
		return p, errors.New("请选择按顺序或最低延迟")
	}
	// Settings drops missing, nested and duplicate members on save. Reject
	// those edits before normalization can silently change the user's list.
	members := settings.GroupMembers(p, all)
	if len(members) < 2 || len(members) != len(p.Members) || slices.Contains(p.Members, p.ID) {
		return p, errors.New("请选择至少两个不同的命名代理，代理组不能嵌套")
	}
	for _, member := range members {
		i := slices.IndexFunc(rows, func(row proxyRow) bool { return row.id == member.ID })
		if i < 0 || rows[i].digest != savedProxyDigest(member, all) {
			return p, core.ErrChanged
		}
	}
	return p, nil
}

func (v proxyDraft) proxyValue(p settings.NamedProxy) (settings.NamedProxy, error) {
	old := p
	var err error
	p.URL, err = v.address.resolve(old.URL)
	if err != nil || p.URL == "" || strings.ContainsAny(p.URL, "@?#") || strings.HasSuffix(strings.TrimSuffix(p.URL, "/"), ":") {
		return p, errors.New("请填写代理地址，并将用户名和密码分别填入登录字段")
	}
	p.User, err = v.user.resolve(old.User)
	if err != nil {
		return p, err
	}
	// Passwords, unlike addresses, may include leading or trailing spaces.
	if v.pass.remove {
		p.Pass = ""
	} else if old.Pass == "" || v.pass.replace {
		p.Pass = v.pass.text
		if v.pass.replace && p.Pass == "" {
			return p, errors.New("请填写新密码，或撤销更换")
		}
	}
	if p.URL != old.URL {
		p.HostKey = ""
	}
	if p.IsSSH() {
		return v.sshValue(p, old)
	}
	if !validKeyProxy(p.URL) {
		return p, errors.New("请检查代理协议、主机和端口，支持 HTTP、HTTPS、SOCKS5、SOCKS5H 和 SSH")
	}
	if old.IsSSH() {
		if old.Key != "" && p.Pass != "" && !v.pass.replace {
			return p, errors.New("请移除或更换 SSH 私钥口令后再更改代理协议")
		}
		p.Key = ""
	}
	return p, nil
}

func (v proxyDraft) sshValue(p, old settings.NamedProxy) (settings.NamedProxy, error) {
	if settings.CheckSSHProxy(p) != nil {
		return p, errors.New("请检查 SSH 服务器地址、端口和用户名")
	}
	var err error
	if old.Key == "" || v.key.replace || v.key.remove {
		p.Key, err = v.key.resolve(old.Key)
		if err != nil {
			return p, err
		}
		if p.Key != "" {
			p.Key += "\n"
		}
	}
	if p.Pass == "" && p.Key == "" {
		return p, errors.New("请填写 SSH 密码或私钥")
	}
	if p.Key != "" && (p.Key != old.Key || p.Pass != old.Pass) {
		_, err = ssh.ParsePrivateKey([]byte(p.Key))
		var missing *ssh.PassphraseMissingError
		if errors.As(err, &missing) {
			_, err = ssh.ParsePrivateKeyWithPassphrase([]byte(p.Key), []byte(p.Pass))
		}
		if err != nil {
			return p, errors.New("请检查 SSH 私钥格式和口令")
		}
	}
	return p, nil
}

func (v proxyDraft) apply(s *settings.Settings, rows []proxyRow, remove bool, uses []provider.ProxyUse, updateProxy string) error {
	id := v.before.id
	i := slices.IndexFunc(s.Proxies, func(p settings.NamedProxy) bool { return p.ID == id })
	var p settings.NamedProxy
	if id != "" {
		if i < 0 || v.before.digest != savedProxyDigest(s.Proxies[i], s.Proxies) || v.group != s.Proxies[i].IsGroup() {
			return core.ErrChanged
		}
		p = s.Proxies[i]
	} else if remove {
		return core.ErrChanged
	} else {
		p.ID = settings.NewProxyID()
	}
	if remove {
		if refs, _ := proxyReferences(s, id, updateProxy, uses); refs != "" {
			return fmt.Errorf("请先解除引用（%s）", refs)
		}
		s.Proxies = slices.Delete(s.Proxies, i, i+1)
		return nil
	}
	keepHiddenName := id != "" && v.before.name == "" && v.name == ""
	if !keepHiddenName {
		p.Name = strings.TrimSpace(v.name)
	}
	for _, existing := range s.Proxies {
		if existing.ID != p.ID && strings.EqualFold(strings.TrimSpace(existing.Name), p.Name) {
			return errors.New("代理或代理组名称已被使用")
		}
	}
	var err error
	if v.group {
		p, err = v.groupValue(p, rows, s.Proxies)
	} else {
		p, err = v.proxyValue(p)
	}
	if err != nil {
		return err
	}
	if !keepHiddenName && proxyDisplayName(p) == "" {
		return errors.New("请填写不含地址、登录信息或特殊分隔符的代理名称")
	}
	if id == "" {
		s.Proxies = append(s.Proxies, p)
	} else {
		s.Proxies[i] = p
	}
	return nil
}

// A removed provider has no model editor. Clear only the reviewed
// references, rechecking them under the same lock as the settings write.
func (row proxyRow) clearModelProxies(ctx context.Context, selected []bool) error {
	if len(selected) != len(row.models) || !slices.Contains(selected, true) {
		return errors.New("请先选择要解除引用的模型")
	}
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	ref := settings.ProxyRef(row.id)
	err := settings.Edit(func(s *settings.Settings) error {
		if digest, ok := proxyDigestIn(ref, s.Proxies); !ok || digest != row.digest {
			return core.ErrChanged
		}
		for i, model := range row.models {
			if !selected[i] {
				continue
			}
			if strings.TrimSpace(s.ModelProxies[model]) != ref {
				return core.ErrChanged
			}
			delete(s.ModelProxies, model)
		}
		return ctx.Err()
	})
	if err != nil && !errors.Is(err, core.ErrChanged) && !errors.Is(err, ctx.Err()) {
		return errors.New("无法解除模型代理引用，请检查本机设置和文件权限")
	}
	return err
}

func (v proxyDraft) save(ctx context.Context, rows []proxyRow, remove bool) error {
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if remove {
		// ProxyUses reads settings itself, so call it outside Edit's lock
		// while serialized with provider and per-key proxy writers.
		if provider.FileError() != nil {
			return errProxyReferences
		}
		uses := provider.ProxyUses(v.before.id)
		// Keep the independent selection locked until settings.Edit commits.
		// A concurrent editor must either see the deletion or block it.
		return appupdate.EditProxy(func(choice string) (string, error) {
			return choice, v.write(ctx, rows, true, uses, choice)
		})
	}
	return v.write(ctx, rows, false, nil, "")
}

func (v proxyDraft) write(ctx context.Context, rows []proxyRow, remove bool, uses []provider.ProxyUse, updateProxy string) error {
	var issue error
	err := settings.Edit(func(s *settings.Settings) error {
		issue = v.apply(s, rows, remove, uses, updateProxy)
		if issue == nil {
			issue = ctx.Err()
		}
		return issue
	})
	if issue != nil {
		return issue
	}
	if err != nil {
		// Native errors can quote private addresses or unrelated settings.
		return errors.New("无法保存代理，请检查本机设置和文件权限")
	}
	if v.before.protocol == "SSH" {
		netproxy.CloseSSH(v.before.id)
	}
	return nil
}
