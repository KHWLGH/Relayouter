package connections

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Keep saved entries in order, including private addresses. A replacement
// never puts the saved URL in an input, and removing it can be undone.
type providerAlternate struct {
	original string
	providerValue
}

const maxProviderAlternates = 8 // provider.checkAddresses

func (v *providerEditor) alternateURLs() ([]string, error) {
	scheme := "https"
	if v.before.IsRemoteMagpie() {
		scheme = "http"
	}
	var urls []string
	for _, row := range v.alternates {
		raw, err := row.resolve(row.original)
		if err != nil {
			return nil, errors.New("请填写备用地址，或撤销更换")
		}
		if raw == "" {
			continue
		}
		if row.original == "" || row.replace {
			raw = provider.WithScheme(raw, scheme)
			if !v.displayAddress(raw) || v.privateOption(raw) {
				return nil, errors.New("备用地址须为 HTTP 或 HTTPS 地址，不能包含凭据或查询参数")
			}
		}
		urls = append(urls, raw)
	}
	if len(urls) > maxProviderAlternates {
		return nil, errors.New("最多可设置 8 个备用地址")
	}
	return urls, nil
}

func (v *providerEditor) applyAlternates(p *provider.Provider) error {
	if len(v.alternates) == 0 {
		return nil
	}
	urls, err := v.alternateURLs()
	if err != nil {
		return err
	}
	if len(urls) > 0 && !p.TakesAddresses() {
		return errors.New("此供应商不支持备用地址，请检查主地址和供应商 ID")
	}
	// Save handles duplicate entries and endpoint suffixes according to
	// BaseAPI, or derives a remote Magpie root for each address.
	p.Addresses = urls
	return nil
}

func (v *providerEditor) alternateFields(c *ui.Context, form *core.Sheet) {
	remaining := maxProviderAlternates
	for _, row := range v.alternates {
		if !row.remove {
			remaining--
		}
	}
	widgets.Row(c, 42).Gap(6).MarginTop(6).Children(func() {
		widgets.Flex(widgets.Label(c, "备用地址", 14, widgets.Ink)).FontWeight(600)
		widgets.Button(c, "添加备用地址", false, func() {
			v.alternates = append(v.alternates, &providerAlternate{})
		}).Disabled(remaining <= 0)
	})
	providerHint(c, "主地址连接失败时按顺序尝试，使用同一组密钥和请求头。最多 8 个，可粘贴多行。")
	for i, row := range v.alternates {
		rc := c.Key(row)
		title := fmt.Sprintf("备用地址 %d", i+1)
		if row.original != "" {
			widgets.Row(rc, 38).Gap(6).Children(func() {
				name := row.original
				if !v.displayAddress(name) {
					name = title + "专用地址"
				}
				widgets.Tip(rc, widgets.Flex(widgets.Label(rc, name, 13, widgets.Body)).TruncateMiddle(), name)
				row.actions(rc, title)
			})
			if !row.replace {
				continue
			}
		}
		widgets.Row(rc, 40).Gap(6).Children(func() {
			hint := "https://…/v1"
			if v.before.IsRemoteMagpie() {
				hint = "http://主机:端口"
			}
			in := widgets.Flex(providerInput(rc, "输入"+title, hint, &row.text).Label(i18n.F("输入%s", i18n.T(title))))
			if !v.displayAddress(row.original) || !v.displayAddress(provider.WithScheme(row.text, "https")) {
				in.Password()
			}
			in.OnPaste(func(text string) bool {
				if !strings.ContainsAny(text, "\r\n") {
					return false
				}
				lines := strings.Fields(text)
				if len(lines) == 0 {
					return true
				}
				if len(lines)-1 > remaining {
					form.Issue = "最多可设置 8 个备用地址"
					return true
				}
				row.text, form.Issue = lines[0], ""
				var more []*providerAlternate
				for _, line := range lines[1:] {
					more = append(more, &providerAlternate{providerValue: providerValue{text: line}})
				}
				v.alternates = slices.Insert(v.alternates, i+1, more...)
				return true
			})
			if row.original == "" {
				widgets.Button(rc, "移除", false, func() {
					v.alternates = slices.Delete(v.alternates, i, i+1)
				}).Label(i18n.T("移除" + title))
			}
		})
	}
	widgets.Rule(c)
}
