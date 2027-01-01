package resources

import (
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/tidwall/jsonc"
	"github.com/yetone/magpie/internal/library"
)

// Match Magpie's serversIn in the Library client. Treat even malformed
// snippets as local input, never as a query for the public MCP registry.
func looksLikeServerConfig(text string) bool {
	text = strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	return strings.ContainsAny(text, "{}\r\n") || strings.HasPrefix(text, "[") ||
		strings.HasPrefix(text, "//") || strings.HasPrefix(text, "/*") ||
		strings.HasPrefix(text, "```") || strings.HasPrefix(text, "\"") && strings.Contains(text, ":") ||
		strings.Contains(text, "\"mcpServers\"")
}

var (
	invalidServerConfig = errors.New("未识别到有效的 MCP 配置，请检查 JSON 格式、重复字段和服务类型")
	invalidServerChars  = regexp.MustCompile("[^A-Za-z0-9_-]+")
	inlineCredential    = regexp.MustCompile(`(?i)(^|\s)(bearer\s+|(?:--?)?(?:authorization|api[-_]?key|access[-_]?token|token|secret|password)\s*[:=]|--(?:token|password|api-key|secret)\s+)`)
)

func privateSearchTerm(q string) bool {
	return looksLikeServerConfig(q) || inlineCredential.MatchString(q) || bundleSourceCredentials(q)
}

// Only connection details are transferable here. In particular, pasted
// Agents, permissions, plugin identity and paths must never grant access.
type pastedServer struct {
	Name, Transport, Type        string
	URL, ServerURL, HTTPURL, URI string
	Command                      json.RawMessage
	Args                         []string
	Env, Environment, Headers    map[string]string
	HTTPHeaders                  map[string]string `json:"http_headers"`
}

func parseServerConfig(text string) ([]library.Server, error) {
	text = strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	if len(text) > 1<<20 {
		return nil, errors.New("单次导入的 MCP 配置不能超过 1 MB")
	}
	if strings.HasPrefix(text, "```") && strings.HasSuffix(text, "```") {
		_, text, _ = strings.Cut(strings.TrimSuffix(text, "```"), "\n")
		text = strings.TrimSpace(text)
	}
	if strings.HasPrefix(text, "\"") {
		text = "{" + text + "}"
	}
	data := jsonc.ToJSON([]byte(text))
	var entries map[string]json.RawMessage
	if !jsontext.Value(data).IsValid() || json.Unmarshal(data, &entries) != nil {
		return nil, invalidServerConfig
	}
	wrapped := false
	for _, key := range []string{"mcpServers", "servers", "mcp", "context_servers"} {
		if raw := entries[key]; raw != nil {
			entries = nil
			if json.Unmarshal(raw, &entries) != nil {
				return nil, invalidServerConfig
			}
			wrapped = true
			break
		}
	}
	if !wrapped {
		for _, key := range []string{"command", "url", "serverUrl", "httpUrl", "uri"} {
			if entries[key] != nil {
				entries = map[string]json.RawMessage{"": data}
				break
			}
		}
	}
	if len(entries) == 0 {
		return nil, invalidServerConfig
	}
	var servers []library.Server
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		var in pastedServer
		if err := json.Unmarshal(entries[name], &in); err != nil {
			return nil, invalidServerConfig
		}
		if name == "" {
			name = in.Name
		}
		s := library.Server{Name: strings.Trim(invalidServerChars.ReplaceAllString(name, "-"), "-")}
		for _, value := range []string{in.URL, in.ServerURL, in.HTTPURL, in.URI} {
			if value != "" {
				if s.URL != "" {
					return nil, invalidServerConfig
				}
				s.URL = value
			}
		}
		if s.URL != "" {
			if in.Command != nil || in.Headers != nil && in.HTTPHeaders != nil {
				return nil, invalidServerConfig
			}
			s.Transport = "http"
			if in.Type == "sse" || in.Transport == "sse" || strings.HasSuffix(strings.TrimSuffix(s.URL, "/"), "/sse") {
				s.Transport = "sse"
			}
			s.Headers = in.Headers
			if s.Headers == nil {
				s.Headers = in.HTTPHeaders
			}
		} else {
			s.Transport = "stdio"
			if json.Unmarshal(in.Command, &s.Command) != nil {
				var parts []string
				if json.Unmarshal(in.Command, &parts) != nil || len(parts) == 0 {
					return nil, invalidServerConfig
				}
				s.Command, s.Args = parts[0], parts[1:]
			}
			if strings.TrimSpace(s.Command) == "" || in.Env != nil && in.Environment != nil {
				return nil, invalidServerConfig
			}
			s.Args = append(s.Args, in.Args...)
			s.Env = in.Env
			if s.Env == nil {
				s.Env = in.Environment
			}
		}
		servers = append(servers, s)
	}
	return servers, nil
}

func pastedServerDraft(s library.Server) *serverEditor {
	editor := serverDraft(&library.Custom{Name: s.Name, Transport: s.Transport, URL: s.URL, Command: s.Command, Args: s.Args})
	editor.pasted = true
	// Use replacements, so newly imported headers go through the same
	// duplicate-name and single-line checks as manually entered ones.
	fields := func(entries map[string]string) serverFields {
		var rows serverFields
		for _, key := range slices.Sorted(maps.Keys(entries)) {
			rows = append(rows, serverField{name: key, replacement: entries[key]})
		}
		return rows
	}
	editor.env, editor.headers = fields(s.Env), fields(s.Headers)
	return editor
}
