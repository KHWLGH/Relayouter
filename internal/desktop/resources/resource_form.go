package resources

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/capre"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Mirror library.checkName while editing. The library validates again at
// commit, including names that already exist outside the visible catalog.
var libraryNamePattern = capre.MustCompile("^[A-Za-z0-9][A-Za-z0-9_-]*$", 64)

func libraryNameIssue(kind, name string) string {
	if name == "" {
		return "请填写" + kind + "名称"
	}
	if !libraryNamePattern.MatchString(name) {
		return "名称限 64 位，以英文字母或数字开头，可含 - 和 _"
	}
	return ""
}

func skillDraftIssue(lib *ResourceLibrary, name, description, dir string, ids []string) string {
	name = strings.TrimSpace(name)
	if issue := libraryNameIssue("技能", name); issue != "" {
		return issue
	}
	if slices.ContainsFunc(lib.Categories["技能"], func(r Resource) bool { return strings.EqualFold(name, r.Name) }) {
		return "资源库已有同名技能，请修改名称"
	}
	if size := skillDescriptionSize(description); size == 0 {
		return "请填写技能说明"
	} else if size > 1024 {
		return "技能说明最多 1024 字"
	}
	if dir != "" && len(ids) == 0 {
		return "请选择项目 Agent"
	}
	return ""
}

func skillDescriptionSize(description string) int {
	return utf8.RuneCountInString(strings.Join(strings.Fields(description), " "))
}

func skillAssignmentNote(s *library.Skill) string {
	if len(s.Agents) == 0 {
		return "未全局分配"
	}
	return fmt.Sprintf("全局分配给 %d 个 Agent", len(s.Agents))
}

func serverConnectionNote(s *library.Server) string {
	if s.Transport == "stdio" {
		return fmt.Sprintf("本机命令，%d 个参数，%d 个环境变量", len(s.Args), len(s.Env))
	}
	return i18n.F("%s 连接，%d 个请求头，%d 个附加账号", strings.ToUpper(s.Transport), len(s.Headers), len(s.Accounts))
}

func serverState(s *library.Server) string {
	switch {
	case s.Hidden:
		return "已禁用"
	case len(s.Agents) > 0:
		return fmt.Sprintf("全局 %d 个 Agent", len(s.Agents))
	default:
		return "未全局分配"
	}
}

func serverTransportHint(transport string) string {
	switch transport {
	case "stdio":
		return "在本机启动程序。请确认命令来源可信。"
	case "http":
		return "连接流式 HTTP 服务。添加后可在「登录与账号」配置 OAuth。"
	default:
		return "适用于使用 SSE 的服务。部分客户端不支持此方式。"
	}
}

// Approve the actual destination, not a generic checkbox which would
// remain checked when the user changes the address a second time.
type connectionChange struct {
	transport, destination, note, extra string
}

// Store source keys so switching languages never changes an approval.
func (change *connectionChange) addWarning(key string) {
	if change.note == "" {
		change.note = key
	} else {
		change.extra = key
	}
}

func (change connectionChange) warning() string {
	text := i18n.T(change.note)
	if change.extra != "" {
		text += "\n" + i18n.T(change.extra)
	}
	return text
}

func (e *serverEditor) change() connectionChange {
	s := e.original
	if s.Name == "" {
		return connectionChange{}
	}
	change := connectionChange{transport: e.transport}
	if e.transport == "stdio" {
		change.destination = strings.TrimSpace(e.command)
		if s.Transport != "stdio" {
			change.note = "将移除原地址、请求头、附加账号和 OAuth 应用配置。"
		} else if change.destination != s.Command && (len(s.Env) > 0 || len(s.Args) > 0) {
			change.note = "新程序会收到已配置的启动参数和环境变量，请确认可以向其提供这些值。"
		}
		if s.Shared != nil && e.options.local {
			change.addWarning("设为仅本机后，将移除此服务的共享启动配置。")
		}
	} else {
		change.destination = strings.TrimSpace(e.address)
		if s.Transport == "stdio" {
			change.note = "将移除原命令、启动参数和环境变量。"
		} else {
			if change.destination != s.URL && (len(s.Headers) > 0 || len(s.Accounts) > 0 || s.OAuth != nil) {
				change.note = "新地址将沿用服务的认证配置，请确认可以向该地址发送凭据。"
			}
			if s.OAuth != nil && e.transport == "sse" {
				change.addWarning("切换为 SSE 将移除 OAuth 应用配置。")
			}
		}
	}
	return change
}

func (e *serverEditor) confirmationIssue() string {
	if change := e.change(); change.note != "" && e.approved != change {
		return "请确认连接变更对现有配置的影响"
	}
	return ""
}
