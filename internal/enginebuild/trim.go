package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"
)

// Apply the removals before extracting handlers and helper commands. Match
// the pinned source exactly so a change in the affected code fails the build.
type editSource func(string) string

func rewrite(from, to string) editSource {
	return func(s string) string { return replace(s, from, to) }
}

func omit(from, until string) editSource {
	return func(s string) string { return replace(s, section(s, from, until), "") }
}

func remove(fragment string) editSource { return rewrite(fragment, "") }

func trimEngine(root string) {
	for name, edits := range removals {
		adapt := changes[name]
		changes[name] = func(s string) string {
			for _, edit := range edits {
				s = edit(s)
			}
			if adapt != nil {
				s = adapt(s)
			}
			return s
		}
	}
	// The server icon picker also uses upstream's XML sanitizer. Keep just
	// that implementation, without pulling in the page store or its init code.
	svg, err := os.ReadFile(filepath.Join(root, "internal", "artifact", "svg.go"))
	if err != nil {
		log.Fatal(err)
	}
	changes["library/server_icon.go"] = func(s string) string {
		s = replace(s, `"github.com/yetone/magpie/internal/artifact"`, `"encoding/xml"
		"io"`)
		s = replace(s, "artifact.SanitizeSVG(b)", "SanitizeSVG(b)")
		_, body, ok := strings.Cut(string(svg), "// SanitizeSVG is")
		if !ok {
			log.Fatal("review upstream SVG sanitizer")
		}
		body = strings.ReplaceAll(body, "refuse(ErrAssetType, ", "(")
		return s + "\n// SanitizeSVG is" + body
	}
}

var removals = map[string][]editSource{
	"agent/agents.go": {omit("// a comment sent to agy starts", "// a Copilot CLI signed in")},
	"gateway/gateway.go": {
		remove(`"github.com/yetone/magpie/internal/artifact"`),
		omit("// signedIn is the artifact runtime", "// handedOff:"),
		omit("// and executes declarative endpoints.schedules", "for _, f := range WhileServing"),
		omit("cutsNothing := s.handingOver()", "// a socket's connection was taken"),
		omit("// an agent at work on a page's comment", "s.subscription.abortAll()"),
		remove("CloseAllReplSessions()"),
		omit("// artifactAPIRoutes are", "// routes are the client APIs"),
		omit("mux.HandleFunc(ArtifactsMCPPath,", "mux.HandleFunc(ImageMCPPath,"),
		remove("ArtifactsMCPPath, "),
		omit(`mux.HandleFunc("POST "+visitorRunPath`, `mux.HandleFunc("/mcp/{name}"`),
		omit("if heldFromVisitors(r, p)", `if p.Account != nil && p.Account.Agent == "claude"`),
	},
	"gateway/lan.go":     {remove(" || visitorRunOf(r) != nil")},
	"gateway/routing.go": {remove(" || bodyHas(raw, visitorHeldWords)")},
	// Only the page call bridge can set geminiLiveCtx. The public
	// realtime and voice endpoints keep their existing protocol.
	"gateway/realtime.go": {
		remove(`if geminiLive(r.Context()) {
			u, why = geminiLiveURL(try.p)
		}`),
		remove(`if geminiLive(r.Context()) {
		sess.live, sess.host = true, provider.HostOf(c.p.Gemini)
	}`),
		remove("sess.liveCounted()"),
		omit("if geminiLive(ctx)", "if err := p.Sign(dctx, req, proto, nil)"),
		omit("// live: the session speaks", "\n\n"),
		omit("turn    *Usage // a Gemini Live", "\n"),
		remove("case fromClient && rs.live && liveAudio(b):"),
		omit("if rs.live {", "switch kind {"),
	},
	"gateway/cors.go":    {omit("// an artifact's page asks", `if origin == "null" && !keyedCaller`)},
	"gateway/guesses.go": {rewrite("return !artifactPageRead(r) && !artifactAPICall(r)", "return true")},
	"gateway/key_surface.go": {
		omit("// an artifact page's own calls", `"POST /v1/chat/completions"`),
		remove("ArtifactsMCPPath: true,"),
		remove(`"POST " + ArtifactPagePath + "{ref}/_api/mcp": true,`),
	},
	"gateway/localkey.go": {
		omit("// an artifact's page opens", "// a CI job's OIDC token"),
		omit("if strings.HasPrefix(r.URL.Path, artifactBlobPath)", "\n\t}\n\treturn strings.HasPrefix(r.URL.Path, ArtifactPagePath)"),
		rewrite(`return strings.HasPrefix(r.URL.Path, ArtifactPagePath) && strings.Contains(r.URL.Path, "/"+artifactAPIDir)`, "return false"),
	},
	"gateway/oneport.go": {
		omit("// and an artifact's page (ArtifactPagePath)", "\n}"),
		omit("// an artifact page's _api", "for _, pre := range clientPrefixes"),
	},
	"gateway/own_mcp.go": {
		omit("// and the artifacts: pages kept", "if gwtool.Served(gwtool.PluginTools)"),
		omit("case artifactsServerName:", `case "magpie-tools":`),
	},
	"gateway/search_mcp.go": {
		remove(`{"artifacts", ArtifactsMCPPath},`),
		rewrite("closedToSent(server, call)", "call"),
	},
	"gateway/hub_mcp.go": {
		omit("//\n// Base is the address a caller", "type HubCaller struct"),
		omit("Base    string\n\t// Sent is the run a comment", "\n}"),
		omit("// HubBaseMeta is", "// HubKeyMeta is"),
		// Preserve the hub's existing message limit for third-party tools.
		rewrite("const hubBody = artifactsMCPBody", "const hubBody = 96 << 20"),
		omit("if !local(r) {\n\t\tc.Base = imageMCPBase(r)", "r = r.WithContext(WithHubCaller"),
		omit("// so is one that isn't open to a run", "release, err := reserveFor"),
	},
	"mcprelay/servers.go": {
		remove(`ArtifactsPath = "/mcp/magpie/artifacts"`),
		remove(`, "artifacts"`),
		omit(`case "artifacts":`, "\n\t}"),
		omit("// Artifacts passes each line", "// withFolder sends"),
	},
	"mcpearly/turn_unix.go": {remove(`, "artifacts"`)},
	"browsermcp/serve.go":   {omit(`case "artifacts":`, "\n\t}")},
	"browsermcp/browsermcp.go": {
		remove(`"encoding/json"`),
		omit("// RunArtifacts serves", "func wslFilePath("),
	},
	"cli/main.go": {
		omit("  magpie artifacts [open", "\n"),
		omit(`if len(args) > 1 && args[1] == "artifacts"`, `if len(args) > 1 && args[1] == "settings"`),
		omit(`case "artifacts", "artifact":`, `case "quota", "quotas":`),
	},
	"cli/help_cli.go": {remove(`case "artifacts", "artifact":
		return artifactsUsage`)},
	"plugins/library/library.go": {
		remove(`, {Slot: "nav.page", Key: "artifacts"}`),
		remove(`"artifacts.js", `),
	},
	"library/market.go": {
		remove("artifactsServer(),"),
		remove(` || s.Args[1] == "artifacts"`),
	},
	"library/mcp.go": {omit("case artifactsKey:", "case memoryKey:")},
	"library/mcp_hub.go": {
		omit("// openToSent is", "// ownMCPPaths begins"),
		remove(" || (serverKey(s) == artifactsKey && slices.Contains(artifactsInFolder, tool))"),
		omit(`if gateway.HubCallerOf(ctx).Sent != ""`, "// the router asks the gateway"),
		omit(`if c := gateway.HubCallerOf(ctx); c.Base != ""`, `if c := gateway.HubCallerOf(ctx); c.Session != ""`),
	},
	"library/mcp_run.go": {
		omit("// sentRun is the run", "// runIdle is"),
		omit("// sentCall is the call", "// ServeRun is"),
		omit("// so is a call of a run", `if m.Method == "initialize"`),
	},
	"library/mcp_wsl.go":     {remove(`s.Args[1] == "artifacts" || `)},
	"library/agent_files.go": {omit(`if str, ok := e.(string); ok && s.agent == "claude" && str == "Artifact"`, "if !plainValue(homeOut(e, home))")},
	"library/mcp_tools_off.go": {
		omit("// Claude Code's own artifacts", "if len(want) == 0 && len(a.ToolRules)"),
		omit("// magpie's deny the user took out", "list, mine := offList(cur, a.ToolRules, want)"),
	},
	"library/plugin_tools.go": {
		rewrite("plugins, bridges, arts := l.adoptPlugins(), l.adoptBridges(), l.withdrawArtifacts(); !plugins && !bridges && !arts", "plugins, bridges := l.adoptPlugins(), l.adoptBridges(); !plugins && !bridges"),
	},
	"library/library.go": {
		omit("// ArtifactsOffered is", "// BridgesOn are"),
		omit("// ArtifactOwn:", "// Hooks are the entries magpie wrote"),
		remove(" && !a.ArtifactOwn"),
		remove("artifactsOffered, artifactsWithdrawn := l.ArtifactsOffered, l.ArtifactsWithdrawn"),
		remove("l.ArtifactsOffered, l.ArtifactsWithdrawn = artifactsOffered, artifactsWithdrawn"),
		remove("l.ArtifactsOffered, l.ArtifactsWithdrawn = false, false"),
	},
	// Erase the wire fields as well as the worker. A previously enabled
	// sync must never read, upload, reconcile, or delete local pages.
	"davsync/davsync.go": {
		remove(`"github.com/yetone/magpie/internal/artifact"`),
		omit("// Pages is whether the Artifacts pages go too", "// ProviderSettingsHere keeps"),
		omit("// PageMB is how big a version of an Artifacts", "\n}"),
		omit("// Pages is this computer's Artifacts", "// Undo is the file"),
		remove("c.PageMB = old.PageMB"),
		remove("st.Pages = st.Pages.off()"),
		omit("// the pages that came stay:", "defer filememo.Forget()"),
		omit("// Pages is whether the Artifacts pages go (", "// UsageError is"),
		omit("// PageMB is how big a version of a page", "// Undo is whether"),
		remove("PageMB: c.pageMB(), "),
		omit("if c.Pages && st.Pages != nil", "if c.library()"),
		remove("v.Pages, "), remove("c.Pages, "),
		remove("sharePages(ctx, c, &st, force)"),
	},
	"davsync/usage.go": {rewrite("return pageFile(name)", "return false")},
	"davsync/setuptext.go": {
		omit("Pages      bool", "\n"),
		remove("Pages: c.Pages, "),
	},
	"cli/webdav_cli.go": {
		// The native app exposes sync through its settings, never through
		// these CLI commands. Omit their five embedded usage screens.
		func(s string) string {
			s = replace(s, section(s, "const webdavUsage =", "// syncKind is"), `const webdavUsage, s3Usage, azureUsage, driveUsage, githubUsage = "", "", "", "", ""

`)
			return strings.ReplaceAll(s, ", artifacts, agent-settings", ", agent-settings")
		},
		omit(`case "page-size":`, `case "follow":`),
		remove("Pages: c.Pages, "),
		remove(`, key == "artifacts"`),
		omit(`case "artifacts":`, `case "provider-settings-here":`),
		omit("if v.Pages {", `fmt.Println("  syncs",`),
		omit("if v.PagesSaid != nil", "if len(v.SignIn)"),
		omit("if v.Pages && v.PageMB", "every := fmtSyncAutoEvery"),
		omit("// pagesLines says", "// printPlan says"),
	},
	"settings/settings.go":       {omit("// PanelArtHidden:", "// UseFor is")},
	"settingsapi/settingsapi.go": {remove("in.PanelArtHidden = cur.PanelArtHidden")},
	"netfs/netfs.go":             {remove("Artifacts' data, ")},
	"gui/slowread.go":            {remove(`"artifacts": true, `)},
	"gui/panel_page.go": {func(s string) string {
		return strings.ReplaceAll(s, `"plugins/library/artifacts.js",`, "")
	}},
	"gui/usefor.go": {func(s string) string {
		return strings.ReplaceAll(s, `, "artifacts"`, "")
	}},
	"gui/backup.go": {omit(`case "page-size":`, `case "follow-server":`)},
	"gui/api.go": {
		remove(`mux.HandleFunc("GET /vendor/mermaid/mermaid.min.js", readmeMermaid)`),
		omit("// A loopback browser can reach this Web page", "// and the version that served"),
		remove("artifactRoutes(mux)"),
		omit("// the tray panel's Artifacts tab", "// what the routing groups saved"),
	},
	"gui/web_artifacts.go": {func(s string) string {
		return `package gui
		import ("net/url";"os";"strings")
		` + section(s, "// WebURL is MAGPIE_WEB_URL", "// ArtifactsAt is")
	}},
	"gui/web.go": {
		remove("gateway.SetArtifactsAt(ArtifactsAt())"),
		remove(`gateway.SetArtifactsAt("")`),
		rewrite(`webArtifactPages(webGuard("magpie_web_"+port, key, where, box, webArtifactLinks(webOwnPage(page))))`, `webGuard("magpie_web_"+port, key, where, box, webOwnPage(page))`),
		remove(" || strings.HasPrefix(r.URL.Path, gateway.ArtifactPagePath) && (!gateway.ArtifactsOpenAway() || webArtifactTab(r) && signedIn(r))"),
	},
}
