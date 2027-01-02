// Command enginebuild prepares the Relayouter-specific parts of the Go
// overlay. No file in the module cache is modified. Changes to a selected
// upstream declaration must be reviewed when upgrading the pinned engine.
package main

import (
	"bytes"
	"debug/pe"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func main() {
	if len(os.Args) == 4 && os.Args[1] == "check" {
		checkBinary(os.Args[2], os.Args[3])
		return
	}
	if len(os.Args) != 3 {
		log.Fatal("usage: enginebuild <magpie-dir> <output-dir> | check <exe> <arch>")
	}
	trimEngine(os.Args[1])
	for name, adapt := range changes {
		path := filepath.Join("internal", name)
		if strings.HasPrefix(name, "plugins/") {
			path = name
		}
		source := filepath.Join(os.Args[1], path)
		out := filepath.Join(os.Args[2], path)
		data, err := os.ReadFile(source)
		if err != nil {
			log.Fatal(err)
		}
		body := adapt(strings.ReplaceAll(string(data), "\r\n", "\n"))
		code, err := format.Source([]byte(body))
		if err != nil {
			log.Fatalf("%s: %v", source, err)
		}
		if err := os.MkdirAll(filepath.Dir(out), 0755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(out, code, 0644); err != nil {
			log.Fatal(err)
		}
	}
}

func checkBinary(path, arch string) {
	data, err := os.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	binary, err := pe.NewFile(bytes.NewReader(data))
	if err != nil {
		log.Fatal(err)
	}
	want := map[string]uint16{"amd64": pe.IMAGE_FILE_MACHINE_AMD64, "arm64": pe.IMAGE_FILE_MACHINE_ARM64}
	if want[arch] == 0 || binary.Machine != want[arch] {
		log.Fatalf("expected windows/%s, got PE machine %#x", arch, binary.Machine)
	}
	for _, blocked := range []string{
		"posthog.com", "stats-sent", "install-id", "MAGPIE_STATS_HOST", "usemagpie.ai/api/partners", "/api/plugins/report",
		"usemagpie.ai/api/plugins/tagged", "usemagpie.ai/api/plugins/readme", "usemagpie.ai/api/icon",
		"github.com/yetone/magpie/plugins/otel", "github.com/yetone/magpie/internal/otlp.", "partner-counts.json",
		"github.com/yetone/magpie/internal/artifact.", "/mcp/magpie/artifacts", "publish_artifact",
		"magpie-artifacts", "magpie artifacts [open", "/v1/magpie/page-run/", "panelArtHidden",
		"github.com/yetone/magpie/internal/gateway.(*Server).artifact", "artifact.KeepLAN",
		"github.com/yetone/magpie/internal/davsync.sharePages",
		"github.com/yetone/magpie/internal/provider.PushRemoteUpdate",
		"github.com/yetone/magpie/internal/gui.providerRoutes",
		"github.com/yetone/magpie/internal/gui.libraryRoutes",
		"github.com/yetone/magpie/internal/gui.(*updater).run",
		"github.com/yetone/magpie/internal/update.Latest",
		"github.com/yetone/magpie/internal/cli.runTUI",
	} {
		if bytes.Contains(data, []byte(blocked)) {
			log.Fatalf("unexpected engine service in %s: %s", path, blocked)
		}
	}
}

func replace(s, from, to string) string {
	if strings.Count(s, from) != 1 {
		log.Fatalf("review upstream change: expected one occurrence of %q", from)
	}
	return strings.Replace(s, from, to, 1)
}

// Preserve unknown fields before the engine's existing atomic writes.
// This includes background saves and keeps the provider watcher's hash
// in sync with the actual file.
func preserveConfig(s, value string) string {
	s = replace(s, `"github.com/yetone/magpie/internal/catalog"`, `"github.com/yetone/magpie/internal/catalog"
		"github.com/yetone/magpie/internal/configjson"`)
	return replace(s, `json.MarshalIndent(`+value+`, "", "  ")`, `configjson.MarshalFile(Path(), `+value+`)`)
}

var changes = map[string]func(string) string{
	"sessions/claude.go":         claudeLines,
	"sessions/calls.go":          compactClaudeAt("func claudeCallLine(st *callFile, b []byte) {"),
	"sessions/claude_line.go":    compactClaudeAt("func ccSaidLineOf(b []byte) (ccSaidLine, bool) {"),
	"sessions/transcript.go":     compactClaudeAt("func ccMessageUUID(b []byte) string {"),
	"sessions/manage_quick.go":   compactClaudeBefore("if bytes.Contains(b, ccTitle)"),
	"sessions/cc_copies.go":      claudeCopies,
	"sessions/cc_uuid_kept.go":   rewrite(`const ccUUIDMagic = "ccu1"`, `const ccUUIDMagic = "ccu2"`),
	"sessions/cc_family_memo.go": rewrite("const ccFamilyVersion = 1", "const ccFamilyVersion = 2"),
	"sessions/sessions.go":       rewrite(`"claude": 1, "dim": 1, "qoder": 1, "qoder-cn": 1`, `"claude": 2, "claude-desktop": 1, "dim": 1, "qoder": 2, "qoder-cn": 2`),
	"sessions/call_cache.go":     rewrite(`"qoder": 1, "qoder-cn": 1`, `"claude": 1, "claude-desktop": 1, "qoder": 2, "qoder-cn": 2`),
	"usage/ledger.go":            gatewayTail,
	"gateway/hub_skills.go":      localHubSkills,
	"library/skillcheck.go":      skillChecks,
	"library/skillnew.go":        skillDiscovery,
	"library/skills.go":          skillFetcher,
	"library/skilltree.go":       rewrite("treeUnder(src.Repo, src.Ref, src.Path)", "treeUnder(ctx, src.Repo, src.Ref, src.Path)"),
	"library/skillgit.go":        skillGit,
	// Redirect engine state only. Agent config homes and the desktop cache
	// must still resolve against the user's original XDG environment.
	"appdir/appdir.go": func(s string) string {
		s = replace(s, "func Config() string {", `var RelayouterConfig string

        func Config() string {
            if RelayouterConfig != "" { return RelayouterConfig }
            return InstalledConfig()
        }

        func InstalledConfig() string {`)
		return replace(s, "func Redirected() string {", `func Redirected() string {
            if RelayouterConfig != "" { return "" }`)
	},
	"settings/settings.go": func(s string) string {
		s = preserveConfig(s, "s")
		s = replace(s, "k := pathFrom{appdir.Portable(),", "k := pathFrom{appdir.RelayouterConfig + appdir.Portable(),")
		// Restore, sync comparisons and the preview must all agree on the
		// local-only fields. Otherwise an identical second restore consumes
		// the undo record created by the first one.
		return replace(s, "func (s *Settings) KeepOwn(cur Settings) {", `func (s *Settings) KeepOwn(cur Settings) {
		s.OTel, s.NoStats, s.NoUsageStats = cur.OTel, cur.NoStats, cur.NoUsageStats
		s.Theme, s.Contrast, s.ReduceMotion = cur.Theme, cur.Contrast, cur.ReduceMotion
		s.Tray, s.PanelUsageHidden = cur.Tray, cur.PanelUsageHidden
		s.WhatsNew, s.NoWhatsNew, s.UpdateChannel = cur.WhatsNew, cur.NoWhatsNew, cur.UpdateChannel
		s.NoUpdatePill, s.UpdateSkip, s.UpdateMirror = cur.NoUpdatePill, cur.UpdateSkip, cur.UpdateMirror
		s.NoAutoUpdate, s.UpdateEvery = cur.NoAutoUpdate, cur.UpdateEvery
		s.NoAutoDownload, s.AutoRestart = cur.NoAutoDownload, cur.AutoRestart`)
	},
	"provider/provider.go": func(s string) string { return preserveConfig(s, "f") },
	"agent/claude_statusline.go": func(s string) string {
		return replace(s, `if base != "magpie" &&`, `if base != "relayouter" && base != "magpie" &&`)
	},
	"agent/codex_statusline.go": func(s string) string {
		return replace(s, `return base == "magpie" ||`, `return base == "relayouter" || base == "magpie" ||`)
	},
	"library/self_here.go": func(s string) string {
		// Only repair commands this build can actually serve. Leave other
		// executables and unsupported subcommands as the user configured them.
		s = replace(s, `"github.com/yetone/magpie/internal/update"`, `"slices"
			"github.com/yetone/magpie/internal/mcprelay"
			"github.com/yetone/magpie/internal/update"`)
		s = replace(s, `&& magpieBinary(s.Command)`, `&& magpieBinary(s.Command) &&
			(len(s.Args) == 1 || s.Args[1] == "image" || s.Args[1] == "hub" || slices.Contains(mcprelay.Names, s.Args[1]))`)
		return replace(s, `return base == magpieCommand ||`, `return base == "relayouter" || base == magpieCommand ||`)
	},
	"plugin/catalog.go": func(s string) string {
		return replace(s, `"https://usemagpie.ai/api/plugins/tagged",`, "")
	},
	"plugin/readme_cache.go": func(s string) string {
		return replace(s, `"https://usemagpie.ai/api/plugins/readme?name=%s",`, "")
	},
	// An author-controlled image URL must never become a direct fetch.
	// A user can opt in to a proxy without enabling the upstream service.
	"iconproxy/iconproxy.go": func(string) string {
		return `package iconproxy
		import ("net/url"; "os")
		func URL(u string) string {
			base := os.Getenv("RELAYOUTER_ICON_PROXY")
			if base == "" || base == "off" { return "" }
			return base + "?url=" + url.QueryEscape(u)
		}`
	},
	"provider/plugin_icon.go": func(s string) string {
		s = replace(s, `"github.com/yetone/magpie/internal/plugin"`, `"github.com/yetone/magpie/internal/plugin"
			"github.com/yetone/magpie/internal/iconproxy"`)
		return replace(s, "u, err := iconURL(said)", `if iconproxy.URL(said) == "" { return "" }
			u, err := iconURL(said)`)
	},
	"provider/icon.go": func(s string) string {
		return replace(s, "return fetchIcon(ctx, c, iconproxy.URL(u))", `target := iconproxy.URL(u)
			if target == "" { return "", errors.New("remote icon proxy disabled") }
			return fetchIcon(ctx, c, target)`)
	},
	"library/market.go": func(s string) string {
		return replace(s, `b, err := get(iconproxy.URL(u), "image/*", 1<<20)`, `target := iconproxy.URL(u)
			if target == "" { return nil, "", errors.New("remote icon proxy disabled") }
			b, err := get(target, "image/*", 1<<20)`)
	},
	"provider/partners.go": func(s string) string {
		s = replace(s, `"https://usemagpie.ai/api/partners"`, `"off"`)
		return replace(s, `src := os.Getenv("MAGPIE_PARTNERS")`, `src := PartnersURL`)
	},
	"provider/partner_events.go": func(s string) string {
		s = replace(s, `"github.com/yetone/magpie/internal/settings"`, "")
		return replace(s, section(s, "func partnerCounting() bool {", "// livePartner reports"), "func partnerCounting() bool { return false }\n")
	},
	"gateway/gateway.go": func(s string) string {
		s = replace(s, `work.Go("provider.KeepPartnersFresh", func() { provider.KeepPartnersFresh(ctx) })`, "")
		s = replace(s, `var Version = "dev"`, `var Version = "dev"
			var RelayouterVersion = "dev"`)
		s = replace(s, `out["pid"], out["serves"] = os.Getpid(), Serves`, `out["pid"], out["serves"] = os.Getpid(), Serves
			out["client"], out["clientVersion"] = "Relayouter", RelayouterVersion`)
		return replace(s, `work.Go("egress.Keep", func() { egress.Keep(ctx, provider.ClaudeProxies) })`,
			`work.Go("egress.Keep", func() {
				egress.Keep(ctx, func() []string {
					if os.Getenv("RELAYOUTER_EGRESS") != "1" { return nil }
					return provider.ClaudeProxies()
				})
			})`)
	},
	"fx/fx.go": func(s string) string {
		return replace(s, "if !recent {", `if !recent && os.Getenv("RELAYOUTER_FX_OFF") != "1" {`)
	},
	"backup/backup.go": adaptBackup,
	"backup/auto.go":   adaptAuto,
	"stats/stats.go": func(string) string {
		return `package stats
		import ("context"; "errors")
		var disabled = errors.New("product statistics disabled")
		func Run(string,string) {}
		func InstallID() (string,error) { return "", disabled }
		func PluginCounts(context.Context) (Board,error) { return Board{}, disabled }
		func Like(context.Context,string,bool) (int,error) { return 0, disabled }`
	},
	"stats/plugins.go": func(s string) string {
		return "package stats\n" + section(s, "type Counts struct {", "// PluginCounts asks")
	},
	"stats/usage.go": func(string) string { return "package stats" },
	"cli/main.go":    adaptHelpers,
	"gui/api.go":     adaptAPI,
	"gui/memory_distill.go": func(s string) string {
		// Keep the embedded server local to a confirmed model job. A stopped
		// gateway must not become the process-wide owner of later requests.
		const start = "func completeAs(gw *gateway.Server, agent, ua string, ctx context.Context, model, effort, system, user string) (string, error) {"
		return replace(s, start, start+`
		if local,ok:=ctx.Value(relayGatewayKey{}).(*gateway.Server);ok { gw=local }
		`)
	},
	"gui/providers.go": adaptProviders,
	"gui/settings_follow.go": func(s string) string {
		// Built-in plugin switches still need settingsChanged. The native
		// updater owns release checks independently of engine settings.
		return replace(s, section(s, "// begun under the lock", "settingsChanged(now, was)"), "f.mu.Unlock()\n")
	},
	"gui/admin.go": func(s string) string {
		s = replace(s, "providerRoutes(app, nil)", "relayAdminProviders(app, nil)")
		return replace(s, "libraryRoutes(app, nil)", "relayAdminLibrary(app, nil)")
	},
	"gui/library.go": func(s string) string {
		return s + `
		func relayAdminLibrary(mux *http.ServeMux, w Windows) {
			` + routes(s, "libraryRoutes", "POST", "library/{what}/{action}") + `
		}
		func relayTranslateRoute(mux *http.ServeMux) {
			` + routes(s, "libraryRoutes", "POST", "library/market/translate") + "}\n"
	},
}

// Keep the gateway's existing admin allowlist and permissions. Only mount
// the handlers it delegates to. The local editor needs even fewer actions.
func adaptProviders(s string) string {
	s = replace(s, section(s, `case "pushlook", "pushupdate":`, `case "peekcert":`), "")
	action := routes(s, "providerRoutes", "POST", "provider/{action}")
	keys := routes(s, "providerRoutes", "POST", "keys/{action}")
	admin := routes(s, "providerRoutes", "GET", "providers", "login/usage", "signin/{id}") +
		routes(s, "providerRoutes", "POST", "login/{action}", "signin/{id}/cancel", "signin/{id}/callback")
	before, _, ok := strings.Cut(action, "var moved []agent.Move")
	if !ok {
		log.Fatal("upstream provider handler changed")
	}
	return s + `
	func relayAdminProviders(mux *http.ServeMux, w Windows) {
		groupRoutes(mux)
		` + admin + action + keys + `
	}
	func relayProviderRoutes(mux *http.ServeMux, w Windows) {
		` + before + `
		switch r.PathValue("action") {
		` + section(action, `case "key":`, `case "name":`) + section(action, `case "test":`, `case "detect":`) + `
		default:
			http.NotFound(rw, r)
		}
	})
	` + keys + "}\n"
}

// Keep the existing command parsing, signal handling and host cleanup. Only
// dispatch subprocess helpers, never the full CLI startup or service loop.
func adaptHelpers(s string) string {
	helpers := section(s, `case "mcp":
			// One P:`, `case "data": // where magpie's files`)
	s = replace(s, "err = run(os.Args[1:])", "err = runHelper(os.Args[1:])")
	return s + `
	func runHelper(args []string) error {
		switch args[0] {
		case agent.DryRunArg:
			if len(args) == 2 { return agent.DryRun(args[1]) }
		case "healthcheck":
			return healthcheck(args[1:])
		` + helpers + `
		}
		return errors.New("invalid Relayouter helper arguments")
	}`
}

func section(s, start, end string) string {
	_, rest, ok := strings.Cut(s, start)
	body, _, found := strings.Cut(rest, end)
	if !ok || !found || strings.Contains(rest, start) {
		log.Fatalf("upstream section changed: %s ... %s", start, end)
	}
	return start + body
}

// Extract complete top-level handlers with the original closure bodies.
// The original web desktop registration is unreachable in a native build.
func routes(s, function, method string, paths ...string) string {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, "", s, 0)
	if err != nil {
		log.Fatal(err)
	}
	handlers := map[string]string{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != function {
			continue
		}
		for _, stmt := range fn.Body.List {
			start, end := files.Position(stmt.Pos()).Offset, files.Position(stmt.End()).Offset
			code := s[start:end]
			for _, path := range paths {
				if strings.HasPrefix(code, "mux.HandleFunc("+strconv.Quote(method+" /api/"+path)+",") {
					handlers[path] = code
				}
			}
		}
	}
	var out strings.Builder
	for _, path := range paths {
		if handlers[path] == "" {
			log.Fatalf("missing route in %s: %s", function, path)
		}
		out.WriteString(handlers[path] + "\n")
	}
	return out.String()
}

func adaptAPI(s string) string {
	s = replace(s, "func Handler(w Windows, gw *gateway.Server)", "func fullDesktopHandler(w Windows, gw *gateway.Server)")
	return s + `
	type relayGatewayKey struct{}

	func Handler(w Windows, gw *gateway.Server) http.Handler {
		mux := http.NewServeMux()
		if gw != nil {
			relayTranslateRoute(mux)
			groupDraftRoute(mux)
			jobs:=noFramedAPI(held(mux))
			return http.HandlerFunc(func(rw http.ResponseWriter,r *http.Request){
				jobs.ServeHTTP(rw,r.WithContext(context.WithValue(r.Context(),relayGatewayKey{},gw)))
			})
		}
		mux.Handle("/", http.FileServer(http.FS(staticFS())))
		pluginPageRoutes(mux, isWeb(w))
		builtinRoutes(mux)
		relayProviderRoutes(mux, w)
		usageRoutes(mux, w)
		sessionRoutes(mux, w)
		sessionManageRoutes(mux, w)
		archiveRoutes(mux)
		privacyModelRoutes(mux, w)
		imageReaderRoutes(mux)
		modelPriceRoutes(mux)
		contextRoutesAPI(mux)
		tuneRoutes(mux)
		return noFramedAPI(held(mux))
	}`
}

func adaptBackup(s string) string {
	return replace(s, "s.UpdateHook, s.UpdateHookToken = \"\", \"\"", `s.UpdateHook, s.UpdateHookToken = "", ""
		s.OTel = settings.OTel{}
		s.NoStats, s.NoUsageStats = true, true
		s.UpdateProxy, s.UpdateProxyCustom = "", ""`)
}
