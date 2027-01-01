package preferences

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

const (
	searchAPITitle = "搜索 API"
	searchAPINote  = "服务、密钥与调用顺序"
)

// Keep only display values and opaque key references in the window. Address
// paths, query strings and user information can also carry credentials.
type searchCredential struct {
	ref, masked, rest string
	off               bool
}

type searchService struct {
	v                              provider.SearchVendor
	host, problem                  string
	known, custom, off, mix, quota bool
	pick, depth                    string
	keys                           []searchCredential
	active, resting                int
}

type searchCatalog struct {
	revision  [sha256.Size]byte
	available []provider.SearchVendor
	items     []searchService
}

type searchPanel struct {
	*Editor
	searchCatalog
}

func searchSource() ([]provider.SearchAPI, []provider.SearchVendor, [sha256.Size]byte, error) {
	if err := provider.FileError(); err != nil {
		return nil, nil, [sha256.Size]byte{}, errors.New("无法读取 providers.json，请检查供应商配置后重试")
	}
	apis, vendors := provider.StoredSearchAPIs(), provider.AllSearchVendors()
	// Include disabled credentials and the plugin definition in the check. A
	// changed plugin must not receive credentials from an old form.
	b, err := json.Marshal([]any{apis, vendors})
	return apis, vendors, sha256.Sum256(b), err
}

func searchHost(address string) string {
	if address == "" || !core.PublicEndpoint(address) || strings.ContainsAny(address, "?#") {
		return ""
	}
	u, _ := url.Parse(address)
	return u.Scheme + "://" + u.Host
}

func searchRest(why string, until time.Time) string {
	if why == "" || until.IsZero() {
		return ""
	}
	reason := map[string]string{"turned away": "认证被拒", "rate limited": "请求限流", "out of credit": "额度不足", "used up": "额度已用尽"}[why]
	return widgets.Fallback(reason, "请求被拒") + "，" + until.Local().Format("15:04:05") + " 前最后尝试"
}

func readSearchCatalog() (searchCatalog, error) {
	apis, vendors, rev, err := searchSource()
	if err != nil {
		return searchCatalog{}, err
	}
	book := searchCatalog{revision: rev}
	for _, v := range vendors {
		if !slices.ContainsFunc(apis, func(a provider.SearchAPI) bool { return a.Vendor == v.ID }) {
			book.available = append(book.available, v)
		}
	}
	for _, a := range apis {
		v, known := provider.SearchVendorOf(a.Vendor)
		if !known {
			v.ID, v.Name = a.Vendor, a.Name()
		}
		s := searchService{v: v, known: known, host: searchHost(a.Base()), custom: a.URL != "", off: a.Off,
			mix: a.Mix, pick: a.Pick, depth: a.Depth, quota: gateway.CanReadSearchQuota(a)}
		if a.Vendor == "you" && a.Key == "" && a.URL == "" {
			s.host = searchHost(provider.YouFreeSearch)
		}
		for _, k := range a.SearchKeys() {
			key := searchCredential{ref: provider.SearchKeyRef(k.Key), masked: provider.MaskSearchKey(k.Key), off: k.Off}
			if !k.Off {
				s.active++
				key.rest = searchRest(gateway.SearchKeyRest(a.Vendor, k.Key))
				if key.rest != "" {
					s.resting++
				}
			}
			s.keys = append(s.keys, key)
		}
		switch {
		case !known:
			s.problem = "服务不可用，请检查插件是否已安装并启用"
		case s.custom && searchHost(a.URL) == "":
			s.problem = "服务地址异常，请重新设置"
		case v.WantsURL() && !s.custom:
			s.problem = "请填写服务地址"
		case s.active == 0 && needsSearchKey(v):
			s.problem = "请添加或启用密钥"
		case a.Problem() != nil:
			s.problem = "请检查服务设置"
		}
		book.items = append(book.items, s)
	}
	return book, nil
}

func needsSearchKey(v provider.SearchVendor) bool {
	return !v.KeyOptional && v.Auth == "" && !v.NoKey
}

func (s searchService) target() string {
	if !s.known || s.custom && s.host == "" {
		return s.v.ID
	}
	if s.v.Plugin != "" {
		return widgets.Fallback(s.host, s.v.ID)
	}
	return widgets.Fallback(s.host, "尚未设置地址")
}

func (b searchCatalog) current() ([]provider.SearchAPI, error) {
	apis, _, rev, err := searchSource()
	if err != nil {
		return nil, err
	}
	if rev != b.revision {
		return nil, core.ErrChanged
	}
	return apis, nil
}

// Each action calls one Magpie mutator. In particular, replacing the entire
// list would drop unavailable plugins and can resurrect the last removed key.
func (b searchCatalog) change(apply func() error) (searchCatalog, error) {
	if _, err := b.current(); err != nil {
		return b, err
	}
	if err := apply(); err != nil {
		if errors.Is(err, core.ErrChanged) {
			return b, core.ErrChanged
		}
		// Upstream validation errors can include the URL or server response.
		return b, errors.New("未能保存搜索 API，请检查服务设置、密钥及配置文件权限")
	}
	return readSearchCatalog()
}

func (p *searchPanel) submit(s *core.Sheet, message string, apply func() error) {
	var next searchCatalog
	s.Back, s.Resume = true, true
	s.Apply = func(ctx context.Context) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if s.Validate != nil {
			if why := s.Validate(); why != "" {
				return "", errors.New(why)
			}
		}
		var err error
		next, err = p.change(apply)
		return "", err
	}
	s.Success = func(string) {
		p.searchCatalog = next
		p.SavedNotice(message)
	}
	p.Host.PromptSheet(s)
}

func (p *searchPanel) toggle(message string, apply func() error) {
	var next searchCatalog
	p.Host.ChangeAfter(message, func() error {
		var err error
		next, err = p.change(apply)
		return err
	}, func() { p.searchCatalog = next })
}

// ManageSearchAPIs opens the same manager from Settings and the command palette.
func (d *Editor) ManageSearchAPIs() {
	d.Host.Prepare(searchAPITitle, func(ctx context.Context) (*core.Sheet, error) {
		book, err := readSearchCatalog()
		if err != nil {
			return nil, err
		}
		p := &searchPanel{Editor: d, searchCatalog: book}
		return &core.Sheet{Title: searchAPITitle, Body: p.list}, ctx.Err()
	})
}

func (s searchService) summary() string {
	var parts []string
	if s.mix {
		parts = append(parts, "并行")
	}
	switch {
	case s.off:
		parts = append(parts, "已停用")
	case s.problem != "":
		parts = append(parts, s.problem)
	case len(s.keys) > 0:
		parts = append(parts, fmt.Sprintf("密钥 %d/%d 已启用", s.active, len(s.keys)))
	case s.v.Auth != "":
		parts = append(parts, "使用登录账号")
	default:
		parts = append(parts, "免密钥")
	}
	if s.resting != 0 && !s.off {
		parts = append(parts, fmt.Sprintf("%d 把延后", s.resting))
	}
	return strings.Join(parts, "，")
}

func (p *searchPanel) list(c *ui.Context) {
	ui.Text(c, i18n.T("独立于搜索模型。按列表顺序尝试已启用的服务，调用时会发送搜索词并可能产生费用。")).FillWidth().Font(c.Theme().Font).FontSize(14).TextColor(widgets.Body).LineHeight(1.5)
	widgets.Row(c, 64).Gap(8).Children(func() {
		widgets.IconButton(c, "plus", "添加服务", true, p.add).Disabled(p.Saving || len(p.available) == 0)
		if len(p.items) > 1 {
			widgets.IconButton(c, "sort", "排序", false, func() { p.arrange(nil) }).Disabled(p.Saving)
		}
		widgets.Flex(ui.Box(c))
		widgets.Quick(c, "refresh", "刷新搜索 API", p.ManageSearchAPIs).Disabled(p.Saving)
	})
	if len(p.items) == 0 {
		widgets.DetailHeader(c, "Gateway", "尚未添加服务", "可选用内置服务或已启用的搜索插件", "")
		return
	}
	mixed := 0
	for i, s := range p.items {
		if s.mix && !s.off && s.problem == "" {
			mixed++
		}
		row := c.Key(s.v.ID)
		widgets.Row(row, 64).Gap(6).Children(func() {
			widgets.Flex(widgets.Action(row, "管理 "+s.v.ID, func() { p.detail(s.v.ID) })).Height(58).Gap(8).Disabled(p.Saving).Children(func() {
				widgets.Label(row, fmt.Sprint(i+1), 13, widgets.Body).Width(18)
				searchLabel(row, s.v.Name, s.summary())
				widgets.Icon(row, "next", 16, widgets.Body)
			})
			on := !s.off
			widgets.Switch(row, &on).Label(i18n.T("启用 ") + s.v.ID).Disabled(p.Saving || s.off && s.problem != "").OnChange(func() {
				p.toggle(s.v.Name+widgets.EnabledText(s.off), func() error { return provider.SwitchSearchAPI(s.v.ID, s.off) })
			})
			widgets.Quick(row, "trash", "移除 "+s.v.ID, func() {
				form := core.Confirmation("移除 "+s.v.Name, "这会移除该服务的地址和所有密钥，包括已停用的密钥。要保留配置，可返回并停用服务。", "移除", nil)
				p.submit(form, "已移除 "+s.v.Name, func() error { return provider.RemoveSearchAPI(s.v.ID) })
			}).Disabled(p.Saving)
		})
		widgets.Rule(row)
	}
	if len(p.items) > 1 || p.items[0].mix {
		note := "依次尝试"
		if mixed >= 2 {
			note = fmt.Sprintf("%d 项合并结果", mixed)
		}
		widgets.SheetLink(c, "并行搜索", note, p.mix).Disabled(p.Saving)
	}
}

func searchLabel(c *ui.Context, title, note string) {
	widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
		widgets.Tip(c, widgets.Label(c, title, 14, widgets.Ink).FontWeight(600), title)
		widgets.Tip(c, widgets.Label(c, note, 13, widgets.Body), note)
	})
}

func (p *searchPanel) arrange(service *searchService) {
	type item struct{ id, name, note string }
	var initial []item
	s := &core.Sheet{Title: "服务顺序"}
	if service == nil {
		for _, v := range p.items {
			initial = append(initial, item{v.v.ID, v.v.Name, v.summary()})
		}
	} else {
		s.Title = "密钥顺序"
		for _, k := range service.keys {
			initial = append(initial, item{k.ref, k.masked, widgets.EnabledText(!k.off)})
		}
	}
	order := slices.Clone(initial)
	s.Dirty = func() bool { return !slices.Equal(order, initial) }
	s.Body = func(c *ui.Context) {
		for i, it := range order {
			row := c.Key(it.id)
			widgets.Row(row, 58).Gap(6).Children(func() {
				widgets.Label(row, fmt.Sprint(i+1), 13, widgets.Body).Width(17)
				searchLabel(row, it.name, it.note)
				widgets.Button(row, "上移", false, func() { order[i], order[i-1] = order[i-1], order[i] }).Label(i18n.F("上移第 %d 项", i+1)).Disabled(i == 0)
				widgets.Button(row, "下移", false, func() { order[i], order[i+1] = order[i+1], order[i] }).Label(i18n.F("下移第 %d 项", i+1)).Disabled(i+1 == len(order))
			})
			widgets.Rule(row)
		}
	}
	p.submit(s, "已保存"+s.Title, func() error {
		var ids []string
		for _, it := range order {
			ids = append(ids, it.id)
		}
		if service != nil {
			return provider.ArrangeSearchKeys(service.v.ID, ids)
		}
		return provider.ArrangeSearchAPIs(ids)
	})
}

func (p *searchPanel) mix() {
	var initial []string
	for _, a := range p.items {
		if a.mix {
			initial = append(initial, a.v.ID)
		}
	}
	selected := slices.Clone(initial)
	s := &core.Sheet{Title: "并行搜索", Dirty: func() bool { return !slices.Equal(selected, initial) }}
	s.Validate = func() string {
		if len(selected) == 1 {
			return "至少选择两项，或全部取消"
		}
		return ""
	}
	s.Body = func(c *ui.Context) {
		widgets.Paragraph(c, "并行搜索会将同一搜索词发给多个服务，合并去重后返回结果。每个服务都可能单独计费。启用且可用的服务不足两项时，仍按顺序尝试。")
		for _, a := range p.items {
			name := a.v.Name
			if a.off || a.problem != "" {
				name += "（暂不参与）"
			}
			i := slices.Index(selected, a.v.ID)
			widgets.SheetSwitch(c.Key(a.v.ID), name, i >= 0, false, func(on bool) {
				if on {
					selected = append(selected, a.v.ID)
				} else {
					selected = slices.Delete(selected, i, i+1)
				}
			})
		}
	}
	p.submit(s, "已保存并行搜索设置", func() error { return provider.MixSearchAPIs(selected) })
}
