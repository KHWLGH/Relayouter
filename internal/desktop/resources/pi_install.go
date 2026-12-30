package resources

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

var piSearch = library.MarketPiPackages

var piKeywords = regexp.MustCompile(`^[\pL\pN_. -]*$`)

// PiDirectAt looks up npm names in the registry, even for a direct source.
// Resolve explicit npm pins locally, especially when reading a private project.
func piDirect(input string) *library.PiMarketPackage {
	s := strings.TrimSpace(input)
	if s == "" || redact.Scrub(s) != s || strings.ContainsAny(s, "\\?#%") ||
		strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return nil
	}
	plain := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(s), "https://"), "http://"), "www.")
	if strings.HasPrefix(plain, "npmjs.com/package/") || strings.HasPrefix(plain, "npmjs.org/package/") {
		name := s[strings.Index(strings.ToLower(s), "/package/")+len("/package/"):]
		s = "npm:" + strings.Replace(strings.TrimSuffix(name, "/"), "/v/", "@", 1)
	} else if strings.HasPrefix(strings.ToLower(s), "npm:") {
		s = "npm:" + s[4:]
	}
	if !strings.Contains(s, "/") || strings.HasPrefix(s, "@") || strings.HasPrefix(s, "npm:") {
		source := "npm:" + strings.TrimPrefix(s, "npm:")
		m := nativeNPM.FindStringSubmatch(source)
		if m == nil {
			return nil
		}
		return &library.PiMarketPackage{Kind: "npm", Name: m[1], Source: source, ID: "npm:" + m[1], Version: strings.TrimPrefix(m[3], "@")}
	}
	// Only pass repository forms to PiDirectAt. Prefix repository shorthands
	// explicitly so they cannot fall through to a registry lookup.
	if !strings.Contains(s, "://") && !strings.HasPrefix(s, "git:") {
		s = "git:" + s
	}
	address := strings.TrimPrefix(s, "git:")
	if strings.Contains(address, "://") {
		u, err := url.Parse(address)
		if err != nil || u.Hostname() == "" {
			return nil
		}
		switch u.Scheme {
		case "https", "http", "ssh", "git":
		default:
			return nil
		}
		if u.User != nil && (u.Scheme != "ssh" || u.User.String() != "git") {
			return nil
		}
	}
	return library.PiDirectAt(s, nil)
}

func piGitID(source string) string {
	if strings.HasPrefix(source, "git:") || strings.Contains(source, "://") || strings.HasPrefix(source, "git@") {
		if pkg := piDirect(source); pkg != nil && pkg.Kind == "git" {
			return pkg.ID
		}
	}
	return ""
}

func piPortable(source string) bool {
	return nativeNPM.MatchString(source) && redact.Scrub(source) == source || piGitID(source) != ""
}

func piSourceID(source string) string {
	if strings.HasPrefix(source, "npm:") {
		if i := strings.LastIndex(source, "@"); i > len("npm:") {
			return source[:i]
		}
	} else if id := piGitID(source); id != "" {
		return id
	}
	return source
}

func (d *Library) piSourceForm(lib *ResourceLibrary, title string, choose func(library.PiMarketPackage)) {
	var input string
	var pkg *library.PiMarketPackage
	d.Host.PromptSheet(&core.Sheet{Title: title, Submit: "下一步", Transient: true, Body: func(c *ui.Context) {
		widgets.Input(c, "npm 包或 Git 仓库", "npm:pi-demo@1.2.3", &input)
		widgets.Paragraph(c, "支持 npm 包名、git:github.com/组织/仓库@版本和 Git 地址。请使用不含凭据的来源。")
	}, Apply: func(ctx context.Context) (string, error) {
		if _, err := lib.current(); err != nil {
			return "", core.ErrChanged
		}
		pkg = piDirect(input)
		if pkg == nil {
			return "", errors.New("请核对 npm 包名、版本或 Git 地址，并移除凭据和查询参数")
		}
		return "", ctx.Err()
	}, Success: func(string) { choose(*pkg) }})
}

func (d *Library) installPi(lib *ResourceLibrary) {
	var query string
	var results []library.PiMarketPackage
	var partial bool
	d.Host.PromptSheet(&core.Sheet{Title: "安装 Pi 原生包", Submit: "搜索", Transient: true, Body: func(c *ui.Context) {
		piLink(c, "直接安装", "指定 npm 包、版本或 Git 仓库", func() {
			d.piSourceForm(lib, "直接安装 Pi 包", func(pkg library.PiMarketPackage) { d.installPiInto(lib, pkg) })
		})
		widgets.Input(c, "npm 市场关键词", "留空查看热门 Pi 包", &query)
		widgets.Paragraph(c, "搜索会向 npm 注册表发送关键词。")
	}, Apply: func(ctx context.Context) (string, error) {
		q := strings.TrimSpace(query)
		if !piKeywords.MatchString(q) || strings.Contains(q, "..") || redact.Scrub(q) != q {
			return "", errors.New("请输入搜索关键词。包名和仓库地址可用「直接安装」")
		}
		if _, err := lib.current(); err != nil {
			return "", core.ErrChanged
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		list, err := piSearch(q)
		partial = err != nil
		results = nil
		for _, pkg := range list {
			if pkg.Source == "npm:"+pkg.Name && nativeNPM.MatchString(pkg.Source) && redact.Scrub(pkg.Source) == pkg.Source {
				pkg.ID = piSourceID(pkg.Source)
				results = append(results, pkg)
			}
		}
		if partial && len(results) == 0 {
			return "", errors.New("npm 搜索失败，请检查网络或使用直接安装")
		}
		return "", ctx.Err()
	}, Success: func(string) {
		d.Host.PromptSheet(&core.Sheet{Title: "Pi 包市场", Width: 580, Body: func(c *ui.Context) {
			widgets.Button(c, "重新搜索", false, func() { d.installPi(lib) })
			if partial {
				widgets.Paragraph(c, "npm 搜索未完成，仅显示已有结果。")
			}
			if len(results) == 0 {
				widgets.Empty(c, "没有匹配的 Pi 包")
			}
			for i, pkg := range results {
				note := piSafeName(pkg.Version, "")
				if pkg.Downloads > 0 {
					note += fmt.Sprintf(" · 月下载 %d", pkg.Downloads)
				}
				if pkg.Description != "" {
					note += " · " + redact.Scrub(strings.Join(strings.Fields(pkg.Description), " "))
				}
				piLink(c.Key(i), pkg.Name, strings.TrimPrefix(note, " · "), func() { d.installPiInto(lib, pkg) })
			}
		}})
	}})
}

func (d *Library) installPiInto(lib *ResourceLibrary, pkg library.PiMarketPackage) {
	item := piTransfer{name: pkg.Source, source: pkg.Source, id: pkg.ID}
	d.pickPi(lib, item, "", func(pi library.PiHere) {
		text := "安装到此实例，影响使用它的所有项目。Pi 可能执行第三方代码，请确认你信任此来源。"
		if pi.WSL != "" {
			text += "WSL 实例先写入设置，下次启动 Pi 时安装。"
		} else {
			text += "可用时执行 pi install，否则先写入设置，下次启动 Pi 时安装。"
		}
		d.confirmPi(lib, "安装", pkg.Source, text, []library.PiHere{pi}, func() (string, error) {
			res, err := piInstall(pi.ID, pkg.Source)
			if res != nil && res.Pending {
				return "已写入设置，Pi 下次启动时安装", err
			}
			return "已安装，重启 Pi 或执行 /reload 后加载", err
		})
	})
}
