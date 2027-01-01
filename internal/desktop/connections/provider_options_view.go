package connections

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func providerInput(c *ui.Context, title, hint string, value *string) ui.Element {
	return ui.TextInput(c.Key(title), value).Label(i18n.T(title)).Placeholder(i18n.T(hint)).Height(34).FontSize(14).
		PaddingX(9).Border(1, widgets.Line).Background(widgets.Soft).Radius(5)
}

func providerField(c *ui.Context, title, hint string, value *string) ui.Element {
	widgets.Label(c, title, 13, widgets.Body).MarginTop(9).MarginBottom(4)
	return providerInput(c, title, hint, value).Label(i18n.F("输入%s", i18n.T(title))).FillWidth()
}

func providerHint(c *ui.Context, text string) {
	ui.Text(c, i18n.T(text)).FillWidth().Font(c.Theme().Font).FontSize(13).LineHeight(1.45).TextColor(widgets.Body).MarginTop(5)
}

func (v *providerEditor) tabs(c *ui.Context) {
	widgets.Row(c, 33).Gap(4).MarginBottom(6).Children(func() {
		for _, tab := range []widgets.NamedValue{
			{Name: "基础设置"}, {Value: "api", Name: "更多地址"}, {Value: "request", Name: "请求与认证"}, {Value: "network", Name: "代理与兼容"},
		} {
			if tab.Value == "api" && len(v.fields) == 1 && !v.before.TakesAddresses() {
				tab.Name = "模型拉取"
			}
			widgets.Segment(c, tab.Name, tab.Name, v.tab == tab.Value, func() { v.tab = tab.Value })
		}
	})
	widgets.Rule(c)
}

func (v *providerEditor) basicFields(c *ui.Context, form *core.Sheet) {
	if v.fill.open {
		v.quickField(c, form)
	}
	widgets.Row(c, 40).MarginTop(6).Gap(8).Children(func() {
		widgets.Label(c, "名称", 13, widgets.Body).Width(64)
		widgets.Flex(providerInput(c, "显示名称", "供应商名称", &v.name)).Grow(1.4)
		widgets.Label(c, "ID", 13, widgets.Body).MarginLeft(5)
		if v.adding {
			widgets.Flex(providerInput(c, "供应商 ID", "留空自动生成", &v.id))
		} else {
			widgets.Flex(widgets.Label(c, v.id, 14, widgets.Ink)).Selectable()
		}
	})
	v.mainAddress(c, form)
	if v.adding {
		hint := "本机或内网服务可留空"
		switch {
		case v.before.IsVertex():
			hint = "留空使用 Google 凭据"
		case v.before.IsBedrock():
			hint = "也可在请求与认证中填写 AWS 访问密钥"
		case v.preset != nil && v.preset.NoKey && v.preset.Kind == provider.KindRelay:
			hint = "使用免费模型时可留空"
		case v.preset != nil && v.preset.KeyHint != "":
			hint = v.preset.KeyHint
		case v.preset != nil && v.preset.NoKey:
			hint = "可选，服务启用认证时填写"
		case v.preset != nil && v.preset.Kind != provider.KindLocal:
			hint = "填写 " + widgets.MagpieCaption(v.preset.Name) + " 的 API Key"
		}
		widgets.Row(c, 42).Gap(8).Children(func() {
			widgets.Label(c, "API Key", 13, widgets.Body).Width(64)
			key := widgets.Flex(providerInput(c, "输入 API Key", hint, &v.key).Password())
			key.OnPaste(func(text string) bool {
				if v.preset == nil && (isCurl(text) || setupEnv.MatchString(text) || setupURL.MatchString(text)) {
					form.Issue = core.ErrorText(v.fillSetup(text))
					return true
				}
				if strings.ContainsAny(text, "\r\n") {
					v.key = strings.Join(provider.SplitKeys(text), ", ")
					return true
				}
				return false
			})
			if n := len(provider.SplitKeys(v.key)); n > 1 {
				widgets.Label(c, fmt.Sprintf("%d 把", n), 13, widgets.Body)
			}
		})
		if !v.listOff && len(provider.SplitKeys(v.key)) > 1 && !v.before.IsVertex() {
			providerHint(c, "添加后将尝试逐把读取模型。读取失败的密钥保留原有模型范围。")
		}
	} else {
		providerHint(c, "更改地址后，原有密钥和请求头将用于新地址。")
	}
	ui.Box(c).Height(8)
	widgets.Rule(c)
}

func (v *providerEditor) maskingField(c *ui.Context) {
	widgets.Rule(c)
	widgets.SheetSwitch(c, "不脱敏发送", v.unredacted, false, func(on bool) { v.unredacted = on })
	widgets.Rule(c)
	providerHint(c, "仅影响发往此供应商的请求。关闭时沿用网关的默认请求脱敏规则。\n开启后，请求中的密钥、个人信息和自定义敏感词可能原样发出。")
	if v.unredacted {
		note := "本地中转可能将原文发往公网。"
		switch {
		case v.before.Account != nil:
			note = "订阅服务商可直接收到请求原文。"
		case v.before.IsRemoteMagpie():
			note = "远程 Magpie 按自身设置脱敏。"
		}
		providerHint(c, "路由组可覆盖此项，备用目标均须允许原文发送。"+note)
	}
	ui.Box(c).Height(8)
}

func (v *providerEditor) subscriptionFields(c *ui.Context) {
	p := v.before
	widgets.KeyValue(c, "订阅供应商", p.Name+"   /   "+p.ID)
	widgets.Row(c, 42).Gap(8).Children(func() {
		widgets.Label(c, "名称", 14, widgets.Ink).Width(56)
		widgets.Flex(providerInput(c, "显示名称", "留空恢复默认名称", &v.name))
	})
	v.networkFields(c, p)
	v.maskingField(c)
}

func (v *providerEditor) optionPage(c *ui.Context, form *core.Sheet) {
	if v.tab == "api" {
		v.moreAddresses(c, form)
		return
	}
	// Determine which controls apply to the pending endpoints. No probes
	// or writes are needed to evaluate these Magpie capabilities.
	p := *v.before
	if v.adding {
		p.ID, p.Key = v.id, v.key
	}
	urls := v.draftURLs()
	p.Chat, p.Responses, p.Anthropic, p.Gemini, p.Decide = urls.chat, urls.responses, urls.anthropic, urls.gemini, urls.decide
	if v.tab == "request" {
		v.requestFields(c, &p)
	} else {
		v.networkFields(c, &p)
	}
}

func (v *providerValue) actions(c *ui.Context, title string) {
	if v.replace || v.remove {
		if v.remove {
			widgets.Label(c, "将移除", 13, widgets.Body)
		}
		widgets.Button(c, "撤销", false, func() { *v = providerValue{} }).Label(i18n.T("撤销" + title))
		return
	}
	widgets.Label(c, "已保留", 13, widgets.Body)
	widgets.Button(c, "更换", false, func() { v.replace = true }).Label(i18n.T("更换" + title))
	widgets.Button(c, "移除", false, func() { v.remove = true }).Label(i18n.T("移除" + title))
}

func (v *providerValue) field(c *ui.Context, title, hint string, saved bool) {
	if saved {
		widgets.Row(c, 38).Gap(6).MarginTop(5).Children(func() {
			widgets.Flex(widgets.Label(c, title, 14, widgets.Ink))
			v.actions(c.Key(title), title)
		})
		if v.replace {
			providerInput(c, "输入"+title, hint, &v.text).Label(i18n.F("输入%s", i18n.T(title))).Password().FillWidth()
		}
		return
	}
	providerField(c, title, hint, &v.text).Password()
}

func (v *providerEditor) requestFields(c *ui.Context, p *provider.Provider) {
	o := &v.options
	if p.IsVertex() && p.Key == "" {
		credentials, account := false, false
		if p.Vertex != nil {
			credentials = p.Vertex.Credentials != ""
			account = p.Vertex.Impersonate != ""
		}
		o.credentials.field(c, "Google 凭据文件", "完整路径，留空使用默认凭据", credentials)
		o.impersonate.field(c, "模拟服务账号", "服务账号邮箱，可留空", account)
	}
	if vendor := provider.AsksAccessKey(*p); vendor != "" {
		name := map[string]string{"aws": "AWS", "tencent": "腾讯云", "alibaba": "阿里云", "volcengine": "火山引擎"}[vendor]
		o.accessID.field(c, name+" 访问密钥 ID", "Access Key ID", p.AccessKeyID != "")
		o.secret.field(c, name+" 访问密钥", "Secret Access Key", p.SecretAccessKey != "")
		if vendor == "aws" {
			o.session.field(c, "AWS 会话令牌", "临时密钥的 Session Token，可留空", p.SessionToken != "")
			providerHint(c, "API Key 留空时，使用 AWS 访问密钥签名。")
		} else {
			providerHint(c, "可选，仅用于读取套餐用量。推理请求使用 API Key。")
		}
	}
	if thirdPartyAuth(*p) {
		providerChoice(c, "Anthropic 认证头", o.auth, []widgets.NamedValue{
			{Name: "同时发送"}, {Value: provider.AuthXAPIKey, Name: "x-api-key"}, {Value: provider.AuthBearer, Name: "Authorization: Bearer"},
		}, func(s string) { o.auth = s })
	}
	var hints []string
	if v.preset != nil {
		hints = v.preset.HeaderHints
	}
	v.params(c.Key("headers"), "额外请求头", "头名称", "请求头值", &o.headers, hints)
	providerHint(c, "在认证后应用。值中可用 ${sessionId}、${threadId}。")
	v.params(c.Key("body"), "额外请求体", "字段名", "JSON 值", &o.body, nil)
	providerHint(c, "字段名加 ! 可覆盖原值。字符串需带双引号，例如 \"auto\"。")
	v.target.reveal(c, "透传请求头", providerField(c, "透传请求头", "X-Tenant-Id，多个名称用逗号分隔", &o.pass))
	v.target.reveal(c, "透传响应头", providerField(c, "透传响应头", "X-Trace-Id，多个名称用逗号分隔", &o.reply))
}

// BothAuth tests the headers actually emitted, which are empty until
// the new provider has a key. Evaluate the transport independently.
func thirdPartyAuth(p provider.Provider) bool {
	p.Key = "draft"
	return p.BothAuth()
}

func (v *providerEditor) params(c *ui.Context, title, keyHint, valueHint string, rows *[]*providerParam, hints []string) {
	header := widgets.Row(c, 43).MarginTop(6).Gap(6)
	v.target.reveal(c, title, header)
	header.Children(func() {
		widgets.Flex(widgets.Label(c, title, 14, widgets.Ink)).FontWeight(600)
		if len(hints) > 0 {
			widgets.PickValue(c, "常用请求头", "plus", "常用", "", widgets.Values(hints), func(name string) {
				*rows = append(*rows, &providerParam{name: name})
			}).Width(85)
		}
		widgets.IconButton(c, "plus", "添加", false, func() {
			*rows = append(*rows, &providerParam{})
		}).Label(i18n.T("添加" + title))
	})
	widgets.Rule(c)
	for i, param := range *rows {
		row := c.Key(param)
		label := fmt.Sprintf("%s %d", title, i+1)
		widgets.Row(row, 40).Gap(6).Children(func() {
			if param.saved {
				name := redact.Scrub(param.name)
				if containsCredential(v.before, name) || v.privateOption(name) {
					name = label
				}
				widgets.Flex(widgets.Label(row, name, 14, widgets.Ink))
				param.actions(row, label)
				return
			}
			widgets.Flex(providerInput(row, label+" 名称", keyHint, &param.name))
			widgets.Flex(providerInput(row, label+" 值", valueHint, &param.text).Password()).Grow(1.4)
			widgets.Button(row, "移除", false, func() {
				*rows = slices.Delete(*rows, i, i+1)
			}).Label(i18n.T("移除" + label))
		})
		if param.replace {
			providerInput(row, label+" 值", valueHint, &param.text).Password().FillWidth()
		}
	}
}

func providerChoice(c *ui.Context, title, value string, choices []widgets.NamedValue, choose func(string)) {
	widgets.Row(c, 44).Gap(8).Children(func() {
		widgets.Flex(widgets.Label(c, title, 14, widgets.Ink))
		widgets.SheetChoices(c, title, value, choices, choose)
	})
	widgets.Rule(c)
}

func (v *providerEditor) networkFields(c *ui.Context, p *provider.Provider) {
	o := &v.options
	custom := proxyChoice(p.Proxy) == "custom"
	proxyRow := widgets.Row(c, 46).Gap(8)
	v.target.reveal(c, "代理与兼容", proxyRow)
	proxyRow.Children(func() {
		widgets.Label(c, "上游代理", 14, widgets.Ink)
		title := widgets.NameOf(o.proxies, o.proxyMode)
		if title == o.proxyMode {
			title = "原代理已不可用"
		}
		widgets.Flex(widgets.PickValue(c, "上游代理", "switch", title, o.proxyMode, o.proxies, func(s string) { o.proxyMode = s }))
		if o.proxyMode != proxyChoice(p.Proxy) || o.proxy.replace {
			widgets.Button(c, "撤销", false, func() {
				o.proxyMode, o.proxy = proxyChoice(p.Proxy), providerValue{}
			}).Label(i18n.T("撤销代理更改"))
		} else if custom {
			widgets.Button(c, "更换", false, func() { o.proxy.replace = true }).Label(i18n.T("更换代理地址"))
		}
	})
	if o.proxyMode == "custom" {
		if custom && !o.proxy.replace {
			widgets.Label(c, "已保留专用代理地址", 13, widgets.Body).MarginBottom(8)
		} else {
			providerInput(c, "代理地址", "http://127.0.0.1:7890 或 socks5://…", &o.proxy.text).Password().FillWidth().MarginBottom(8)
		}
	}
	if !v.adding {
		providerHint(c, "模型代理优先于账号或密钥代理，最后使用供应商代理。可在「可用模型」的模型菜单中调整。")
	}
	widgets.Rule(c)
	if p.Account == nil && p.TakesStreamOff() {
		stream := ""
		if o.streamOff {
			stream = "off"
		} else if o.streamOnly {
			stream = "only"
		}
		providerChoice(c, "上游传输", stream, []widgets.NamedValue{
			{Name: "跟随请求"}, {Value: "only", Name: "仅流式"}, {Value: "off", Name: "仅非流式"},
		}, func(s string) { o.streamOff, o.streamOnly = s == "off", s == "only" })
	}
	if p.TakesSocket() && (p.Account != nil || !o.streamOff) {
		providerChoice(c, "Responses WebSocket", o.socket, []widgets.NamedValue{
			{Name: "默认"}, {Value: provider.SocketAuto, Name: "自动"}, {Value: provider.SocketOn, Name: "启用"}, {Value: provider.SocketOff, Name: "关闭"},
		}, func(s string) { o.socket = s })
	}
	toggle := func(name string, value *bool) {
		widgets.SheetSwitch(c, name, *value, false, func(on bool) { *value = on })
		widgets.Rule(c)
	}
	if p.CarriesCompaction() || p.Account == nil && o.compact {
		toggle("使用 Responses 原生上下文压缩", &o.compact)
	}
	if p.Account != nil {
		return
	}
	if !p.OwnClient() {
		toggle("发送客户端的 User-Agent", &o.passUA)
	}
	if p.TakesHTTP1() {
		toggle("强制使用 HTTP/1.1", &o.http1)
	}
	if p.Chat != "" {
		toggle("回传 Chat 历史推理内容", &o.replay)
	}
	if p.Preset == "" && (p.Responses != "" || p.Anthropic != "") {
		toggle("由供应商执行联网搜索", &o.searches)
	}
	if p.TakesPassErrors() {
		toggle("透传上游错误并跳过重试", &o.passErrors)
	}
}
