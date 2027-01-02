package connections

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// A blank field uses the vendor's list. Removing the whole override can
// instead reveal a provider-wide or cross-provider price, or a rate.
type modelPricing struct {
	saved          settings.ModelPrice
	custom         bool
	list, fallback *catalog.Price
}

func (p ProviderInfo) modelPricing(ctx context.Context, id string) (modelPricing, error) {
	var info modelPricing
	live, err := p.currentModels(ctx)
	if err != nil {
		return info, err
	}
	if id == "" || id == "*" || !provider.ServesModel(*live, id) {
		return info, core.ErrChanged
	}
	cfg, err := settings.RefChecked()
	if err != nil {
		return info, err
	}
	return pricingForModel(live, *cfg, id), ctx.Err()
}

func pricingForModel(live *provider.Provider, cfg settings.Settings, id string) modelPricing {
	var info modelPricing
	ref := live.ID + "/" + id
	info.saved, info.custom = cfg.ModelPrices[ref]
	list, ok, _ := live.Pricer().Prices(&cfg, id)
	if !ok {
		if _, said := provider.SaidBeforeDated(&cfg, live.ID, id); !said {
			list, ok = provider.MakerPrice(id)
		}
	}
	if !ok {
		list, ok = provider.SamePriceIn(&cfg, live.ID, id)
	}
	if ok {
		info.list = &list
	}
	if info.custom {
		cfg.ModelPrices = maps.Clone(cfg.ModelPrices)
		delete(cfg.ModelPrices, ref)
	}
	if fallback, priced, _ := provider.BasePriceIn(&cfg, live.ID, id); priced {
		info.fallback = &fallback
	}
	return info
}

type modelRates [5]string

type modelPriceFields struct {
	base, long modelRates
	above      string
}

func modelRate(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

func rateText(input, output, read, write, hour float64) modelRates {
	rates := modelRates{modelRate(input), modelRate(output), modelRate(read), modelRate(write)}
	if hour > 0 {
		rates[4] = modelRate(hour)
	}
	return rates
}

func priceFields(price *catalog.Price) modelPriceFields {
	var fields modelPriceFields
	if price != nil {
		fields.base = rateText(price.Input, price.Output, price.CacheRead, price.CacheWrite, price.CacheWrite1h)
		if len(price.Tiers) != 0 {
			t := price.Tiers[0]
			fields.above = strconv.Itoa(t.Above)
			fields.long = rateText(t.Input, t.Output, t.CacheRead, t.CacheWrite, t.CacheWrite1h)
		}
	}
	return fields
}

func (v modelRates) parse(hints modelRates) (catalog.Price, error) {
	var price catalog.Price
	for i, dst := range []*float64{&price.Input, &price.Output, &price.CacheRead, &price.CacheWrite, &price.CacheWrite1h} {
		value := strings.TrimSpace(v[i])
		if value == "" {
			value = hints[i]
		}
		if value == "" {
			if i < 2 {
				return catalog.Price{}, errors.New("没有参考价，请填写输入和输出单价")
			}
			continue
		}
		n, err := strconv.ParseFloat(value, 64)
		if err != nil || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			return catalog.Price{}, errors.New("单价须为非负的美元数字")
		}
		*dst = n
	}
	return price, nil
}

func (v modelPriceFields) price(info modelPricing) (*catalog.Price, error) {
	v.above = strings.TrimSpace(v.above)
	for i := range v.base {
		v.base[i], v.long[i] = strings.TrimSpace(v.base[i]), strings.TrimSpace(v.long[i])
	}
	if v == (modelPriceFields{}) {
		return nil, nil
	}
	hints := priceFields(info.list)
	// The runtime derives a missing one-hour write from the model and
	// input price, even when the vendor lists a separate one-hour price.
	hints.base[4] = ""
	price, err := v.base.parse(hints.base)
	if err != nil {
		return nil, err
	}
	if info.list != nil {
		price.Tiers = slices.Clone(info.list.Tiers)
	}
	if v.above == "" && v.long == (modelRates{}) {
		return &price, nil
	}
	if len(info.saved.Tiers) > 0 {
		price.Tiers = slices.Clone(info.saved.Tiers)
	}
	if len(price.Tiers) != 0 {
		hints = priceFields(&price)
	} else {
		hints.long = priceFields(&price).base
	}
	above, err := provider.ParseTokens(widgets.Fallback(v.above, hints.above))
	if err != nil || above <= 0 {
		return nil, errors.New("请填写正数作为长上下文阈值，例如 128k")
	}
	if len(price.Tiers) > 1 && above >= price.Tiers[1].Above {
		return nil, fmt.Errorf("阈值须小于下一阶梯的 %d Token", price.Tiers[1].Above)
	}
	long, err := v.long.parse(hints.long)
	if err != nil {
		return nil, err
	}
	if len(price.Tiers) == 0 {
		price.Tiers = make([]catalog.Tier, 1)
	}
	price.Tiers[0] = catalog.Tier{Above: above, Input: long.Input, Output: long.Output,
		CacheRead: long.CacheRead, CacheWrite: long.CacheWrite, CacheWrite1h: long.CacheWrite1h}
	return &price, nil
}

func (v *modelRates) draw(c *ui.Context, prefix string, hints modelRates, hour bool) {
	labels := [...]string{"输入", "输出", "缓存读取", "缓存写入", "写入 1 小时"}
	for i := 0; i < 5; i += 2 {
		if i == 4 && !hour {
			break
		}
		widgets.Row(c, 39).Gap(10).Children(func() {
			for j := i; j < min(i+2, len(labels)); j++ {
				title := prefix + labels[j] + "单价"
				widgets.Label(c, labels[j], 13, widgets.Body).Width(72)
				widgets.Flex(widgets.SearchField(c, title, &v[j], hints[j])).Label(i18n.T(title))
			}
		})
	}
}

const modelPriceTitle = "单模型价格"

func priceSheet(pid, id, name string, info modelPricing) (*core.Sheet, func(*settings.Settings) (*catalog.Price, bool, error)) {
	var fields modelPriceFields
	if saved, bad := info.saved.Price(); bad == "" {
		fields = priceFields(&saved)
	}
	original := fields
	hints := priceFields(info.list)
	hour := strings.Contains(strings.ToLower(id), "claude") || fields.base[4] != "" || hints.base[4] != "" || fields.long[4] != "" || hints.long[4] != ""
	hints.base[4] = "自动"
	if fields.above != "" {
		hints.above, hints.long = fields.above, fields.long
	} else if hints.above == "" {
		hints.long = modelRates{"同基础价", "同基础价", "同基础价", "同基础价", "同基础价"}
	}
	if info.list == nil {
		hints.base[0], hints.base[1], hints.base[2], hints.base[3] = "必填", "必填", "0", "0"
	}
	tiered := fields.above != "" || hints.above != ""
	restore := false
	ref := pid + "/" + id
	s := &core.Sheet{Back: true, Title: modelPriceTitle, Submit: "保存价格", Body: func(c *ui.Context) {
		widgets.Row(c, 34).Gap(8).Children(func() {
			widgets.Tip(c, widgets.Flex(widgets.Heading(c, id)), ref)
			if info.custom {
				ui.Checkbox(c, &restore, i18n.T("恢复默认价格")).Label(i18n.T("恢复默认价格"))
			}
		})
		widgets.KeyValue(c, "美元 / 百万 Token", name)
		if !restore {
			fields.base.draw(c, "", hints.base, hour)
			widgets.Checked(c, "自定义长上下文阶梯价", &tiered).MarginTop(10).Label(i18n.T("长上下文阶梯价"))
			if tiered {
				widgets.Row(c, 42).Gap(10).Children(func() {
					widgets.Label(c, "总输入超过", 13, widgets.Body)
					widgets.Flex(widgets.SearchField(c, "阶梯阈值", &fields.above, widgets.Fallback(hints.above, "例如 128k"))).Label(i18n.T("阶梯阈值"))
					widgets.Label(c, "Token", 13, widgets.Body)
				})
				fields.long.draw(c, "长上下文", hints.long, hour)
				widgets.Paragraph(c, "总输入含缓存读写，超出阈值整次按阶梯价计费。")
				if len(info.saved.Tiers) > 1 {
					widgets.KeyValue(c, "保留后续阶梯", fmt.Sprintf("下一档超过 %d Token", info.saved.Tiers[1].Above))
				}
			} else if info.list != nil && len(info.list.Tiers) != 0 {
				widgets.KeyValue(c, "沿用列表阶梯价", fmt.Sprintf("总输入超过 %d Token", info.list.Tiers[0].Above))
			}
		}
		fallback := "暂无计价"
		if pr := info.fallback; pr != nil {
			fallback = "输入 " + modelRate(pr.Input) + "，输出 " + modelRate(pr.Output)
		}
		widgets.KeyValue(c, "默认基础价", fallback)
		if !restore {
			widgets.Paragraph(c, "基础单价留空取列表价，全部清空恢复默认。自定义价独立于供应商倍率，密钥倍率和时段规则仍适用。")
		}
		widgets.Paragraph(c, "保存后将重算此供应商该模型的历史用量费用。")
	}}
	s.Dirty = func() bool {
		return restore || fields != original || tiered != (original.above != "" || hints.above != "")
	}
	return s, func(base *settings.Settings) (*catalog.Price, bool, error) {
		next := fields
		if !tiered {
			next.long, next.above = modelRates{}, ""
		}
		if restore {
			next = modelPriceFields{}
		}
		if !restore && next == original {
			return nil, false, nil
		}
		price, err := next.price(info)
		if err != nil {
			return nil, false, err
		}
		if price != nil {
			// Check the same bounds as the ledger, including derived rates.
			cfg := *base
			cfg.ModelPrices = map[string]settings.ModelPrice{ref: settings.StatedPrice(*price)}
			if _, ok, _ := provider.BasePriceIn(&cfg, pid, id); !ok {
				return nil, false, errors.New("单价超过用量统计支持的范围")
			}
		}

		return price, true, nil
	}
}

func (e modelEditor) editDraftPrice(id string) {
	e.draftOption(id, modelPriceTitle, func(live *provider.Provider, cfg *settings.Settings, row *preferenceRow) (*core.Sheet, func() error, error) {
		info := pricingForModel(live, *cfg, id)
		info.custom, info.saved = row.value.price != "", settings.ModelPrice{}
		if info.custom && json.Unmarshal([]byte(row.value.price), &info.saved) != nil {
			return nil, nil, core.ErrChanged
		}
		s, resolve := priceSheet(live.ID, id, live.Shown(), info)
		return s, func() error {
			price, changed, err := resolve(cfg)
			if err != nil || !changed {
				return err
			}
			if price == nil {
				row.value.price = ""
				return nil
			}
			row.value.price = optionJSON(settings.StatedPrice(*price))
			return nil
		}, nil
	})
}

func (d *Manager) modelPrice(p ProviderInfo, m widgets.Item) {
	d.Host.Prepare(modelPriceTitle, func(ctx context.Context) (*core.Sheet, error) {
		info, err := p.modelPricing(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		ref := p.ID + "/" + m.ID
		s, resolve := priceSheet(p.ID, m.ID, p.Name, info)
		s.Apply = func(ctx context.Context) (string, error) {
			now, err := p.modelPricing(ctx, m.ID)
			if err != nil {
				return "", err
			}
			if !reflect.DeepEqual(now, info) {
				return "", core.ErrChanged
			}

			price, changed, err := resolve(settings.Ref())
			if err != nil || !changed {
				return "", err
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			return "changed", provider.SetModelPrice(ref, price)
		}
		s.Success = func(changed string) {
			if changed == "" {
				return
			}
			d.Host.RepriceUsage()
			d.Tell("单模型价格已更新，正在重算用量")
		}
		return s, ctx.Err()
	})
}
