package connections

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (v *providerEditor) canDetect() bool {
	return v.tab == "" && v.preset == nil && v.before.Account == nil && len(v.fields) > 1
}

// Only the inputs to a probe cross the worker boundary. The saved provider
// is immutable. Header/body rows, unlike the saved values, are edited in place.
func (v *providerEditor) detectDraft() *providerEditor {
	clone := func(rows []*providerParam) []*providerParam {
		out := slices.Clone(rows)
		for i, row := range rows {
			value := *row
			out[i] = &value
		}
		return out
	}
	draft := &providerEditor{
		before: v.before, preset: v.preset, tab: v.tab, id: v.id, name: v.name, adding: v.adding, baseAPI: v.baseAPI,
		key: v.key, listOff: v.listOff, fields: slices.Clone(v.fields), options: v.options,
	}
	if v.modelPanel != nil {
		draft.probeIDs = modelIDs(v.modelPanel.draft.view.Models)
	}
	draft.options.headers = clone(v.options.headers)
	draft.options.body = clone(v.options.body)
	return draft
}

func (v *providerEditor) matchesDetect(draft *providerEditor) bool {
	var models []widgets.Item
	if v.modelPanel != nil {
		models = v.modelPanel.draft.view.Models
	}
	return v.canDetect() && v.before == draft.before && v.adding == draft.adding &&
		v.name == draft.name && v.id == draft.id && v.baseAPI == draft.baseAPI && v.key == draft.key &&
		slices.EqualFunc(models, draft.probeIDs, func(m widgets.Item, id string) bool { return m.ID == id }) && v.listOff == draft.listOff && slices.Equal(v.fields, draft.fields) &&
		reflect.DeepEqual(v.options, draft.options)
}

func (v *providerEditor) detectCurrent() bool {
	if v.adding {
		return true
	}
	current, err := provider.Find(v.before.ID)
	return err == nil && reflect.DeepEqual(current, v.before)
}

// A distinct endpoint keeps its own origin. A new protocol may inherit the
// primary address, never the authority of a models, media or failover URL.
func (v *providerEditor) detectAddress(api, base string) (string, error) {
	f := v.field(api)
	if f.private && (!f.replace || strings.TrimSpace(f.text) == "") {
		return "", nil
	}
	raw := provider.WithScheme(f.text, "https")
	if raw == "" && api != "models" && api != "decide" {
		raw = base
	}
	if raw == "" {
		return "", nil
	}
	if !v.displayAddress(raw) || strings.ContainsAny(raw, "\\ \r\n\t") {
		return "", errors.New("请检查协议地址，移除凭据和查询参数")
	}
	trusted := base
	if !v.adding || v.before.ID != "" {
		saved := addresses(v.before)
		trusted = primaryURL(saved, api)
		if api == "models" {
			trusted = saved.models
		}
		if trusted == "" {
			trusted = primaryURL(saved, v.baseAPI)
		}
		if trusted == "" {
			trusted = primaryURL(saved, v.initialAPI())
		}
	}
	// Validate the original input before trimming any method or model.
	// A full Gemini URL needs trimming before deriving sibling APIs.
	switch {
	case api == "models" || api == "decide":
		// The models URL is exact and DetectDecide handles its own suffix.
	case raw == base:
		raw = providerBase(provider.GeminiBase(raw), api)
	case api == "gemini":
		raw = provider.GeminiBase(raw)
	case setupAPI("", raw, "") == api:
		raw = providerBase(raw, api)
	}
	from, err := url.Parse(trusted)
	to, parseErr := url.Parse(raw)
	if err != nil || parseErr != nil || from.User != nil || from.Scheme != to.Scheme ||
		!provider.SameOrigin(from.Scheme, from.Host, to.Scheme, to.Host) {
		return "", errors.New("探测地址跨站，请检查协议、主机和端口，或另建供应商")
	}
	return raw, nil
}

func (v *providerEditor) detectProvider(needList bool) (provider.Provider, error) {
	p := *v.before
	// A successful /v1 retry in Magpie 7906 calls setV1 by provider ID.
	// Keep even an existing provider anonymous until the editor saves it.
	p.ID, p.Addresses, p.BaseAPI = "", nil, v.baseAPI
	p.Chat, p.Responses, p.Anthropic, p.Gemini, p.Decide, p.ModelsURL = "", "", "", "", "", ""
	p.ListOff = v.listOff
	if v.adding {
		if keys := provider.SplitKeys(v.key); len(keys) > 0 {
			p.Key = keys[0]
		}
	}
	main := v.field(v.baseAPI)
	base := provider.WithScheme(main.text, "https")
	if main.private && !main.replace {
		base = ""
	}
	if base == "" && (v.adding || v.baseAPI == "decide") {
		return p, errors.New("请先填写可探测的主协议地址")
	}
	targets := map[string]*string{"chat": &p.Chat, "responses": &p.Responses, "anthropic": &p.Anthropic, "gemini": &p.Gemini}
	if v.baseAPI == "decide" {
		targets = map[string]*string{"decide": &p.Decide}
	} else if needList {
		if v.listOff || v.field("models").private && !v.field("models").replace {
			return p, errors.New("模型列表已停用或使用专用地址，请填写探测模型")
		}
		targets["models"] = &p.ModelsURL
	}
	for api, target := range targets {
		address, err := v.detectAddress(api, base)
		if err != nil {
			return p, err
		}
		*target = address
	}
	if p.Decide == "" && p.Chat == "" && p.Responses == "" && p.Anthropic == "" && p.Gemini == "" {
		return p, errors.New("请先填写可探测的协议地址")
	}
	if err := v.options.apply(&p); err != nil {
		return p, errors.New("请检查请求与认证、代理和兼容设置")
	}
	if !v.adding && p.Proxy != v.before.Proxy {
		return p, errors.New("代理已改变，请先保存代理设置再使用原密钥探测")
	}
	return p, nil
}

type detectedAPI struct {
	api, base, model, status string
	ok, selected             bool
}

type detectedModel struct {
	id     string
	status []string
}

type detectReport struct {
	apis   []detectedAPI
	models []detectedModel
	note   string
}

func detectStatus(r provider.Detection) string {
	switch {
	case r.Base == "":
		return "已跳过"
	case r.OK:
		return "通过"
	case r.Status >= 300:
		return fmt.Sprintf("失败 %d", r.Status)
	case r.Error == "not asked: out of time":
		return "未发出"
	case strings.HasPrefix(r.Error, "no answer in "), strings.Contains(r.Error, "context deadline exceeded"):
		return "超时"
	case r.Status >= 200:
		return "响应无效"
	case r.Model == "":
		return "无模型"
	case strings.HasPrefix(r.Error, "no key"):
		return "密钥限制"
	default:
		return "失败"
	}
}

func (v *providerEditor) detect(ctx context.Context, typed string, each bool) (detectReport, error) {
	if err := ctx.Err(); err != nil {
		return detectReport{}, err
	}
	if !v.canDetect() || !v.detectCurrent() {
		return detectReport{}, core.ErrChanged
	}
	ids := widgets.SplitList(typed)
	model := ""
	if len(ids) == 1 {
		model = ids[0]
	}
	decide := v.baseAPI == "decide"
	if decide && (each || len(ids) > 1) {
		return detectReport{}, errors.New("System One 每次只探测一个模型")
	}
	if len(ids) == 0 && !decide {
		ids = slices.Clone(v.probeIDs)
		if len(ids) == 0 {
			ids = v.before.Models
		}
		// Detect cannot look up the saved list once the probe has no ID.
		if len(ids) == 0 && !each && !v.adding && !v.listOff {
			for _, m := range v.before.Exposed() {
				ids = append(ids, m.ID)
			}
		}
	}
	if each && len(ids) == 0 {
		return detectReport{}, errors.New("请先填写模型 ID，多个用逗号分隔")
	}
	var report detectReport
	// Only batch detection is capped. Automatic selection picks one
	// model per protocol from the entire list, even for a large catalog.
	if each && len(ids) > provider.DetectMax {
		report.note = fmt.Sprintf("共 %d 个模型，仅使用前 %d 个", len(ids), provider.DetectMax)
		ids = ids[:provider.DetectMax]
	}
	if slices.ContainsFunc(ids, v.iconSecret) {
		return detectReport{}, errors.New("模型 ID 中可能含有凭据，请检查后重试")
	}
	p, err := v.detectProvider(len(ids) == 0)
	if err != nil {
		return detectReport{}, err
	}
	wait := 25 * time.Second
	if each {
		wait = 2 * time.Minute
	}
	timed, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	var sum []provider.Detection
	var rows []provider.ModelDetection
	// Bases are already expanded for public fields. An empty fallback keeps
	// a protected field out of both requests and suggestions.
	switch {
	case decide:
		sum = []provider.Detection{p.DetectDecide(timed, model)}
	case each:
		rows, sum, err = p.DetectModels(timed, "", ids)
	default:
		sum, err = p.Detect(timed, "", model, ids...)
	}
	if ctx.Err() != nil {
		return detectReport{}, ctx.Err()
	}
	if !v.detectCurrent() {
		return detectReport{}, core.ErrChanged
	}
	if err != nil {
		return detectReport{}, errors.New("探测失败，请检查地址和模型")
	}
	// DetectModels returns completed rows even when its own budget expires.
	if timed.Err() != nil {
		report.note = strings.TrimSpace(report.note + " 探测超时，请检查地址或减少探测模型后重试")
	}
	// Retain no vendor error, account, response or credential in the panel.
	for _, r := range sum {
		base := widgets.Fallback(r.V1, r.Base)
		if !v.displayAddress(base) {
			return detectReport{}, errors.New("探测返回的协议地址含有私人信息")
		}
		if v.iconSecret(r.Model) {
			r.Model = "已隐藏"
		}
		report.apis = append(report.apis, detectedAPI{
			api: string(r.Protocol), base: base, model: r.Model, status: detectStatus(r), ok: r.OK, selected: r.OK,
		})
	}
	for _, row := range rows {
		m := detectedModel{id: row.Model}
		for _, r := range row.Results {
			m.status = append(m.status, detectStatus(r))
		}
		report.models = append(report.models, m)
	}
	return report, nil
}

func (v *providerEditor) adoptDetected(draft *providerEditor, apis []detectedAPI) error {
	if !v.matchesDetect(draft) {
		return core.ErrChanged
	}
	var selected []detectedAPI
	for _, r := range apis {
		if !r.ok || !r.selected {
			continue
		}
		f := v.field(r.api)
		if f == nil || f.private && !f.replace || r.base == "" || !v.displayAddress(r.base) {
			return core.ErrChanged
		}
		selected = append(selected, r)
	}
	if len(selected) == 0 {
		return errors.New("请选择探测通过的协议")
	}
	v.rememberFill()
	for _, r := range selected {
		v.field(r.api).text = r.base
	}
	if !slices.ContainsFunc(selected, func(r detectedAPI) bool { return r.api == v.baseAPI }) {
		v.baseAPI = selected[0].api
	}
	return nil
}
