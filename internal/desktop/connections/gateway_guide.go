package connections

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func validGatewayBase(base string) bool {
	u, err := url.Parse(base)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") &&
		u.Hostname() != "" && u.User == nil && !net.ParseIP(u.Hostname()).IsUnspecified() &&
		!strings.ContainsAny(base, "?#\r\n\t\\")
}

func localGatewayURL(base string) bool {
	u, err := url.Parse(base)
	return err == nil && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())
}

func gatewayURLLabel(base string) string {
	if localGatewayURL(base) {
		return "本机地址"
	}
	switch gateway.URLKind(base) {
	case "internet":
		return "公网地址"
	case "local":
		return "局域网地址"
	default:
		return "指定地址"
	}
}

var gatewayProtocols = []widgets.NamedValue{
	{Value: "models", Name: "模型列表"},
	{Value: "chat", Name: "OpenAI Chat"},
	{Value: "responses", Name: "OpenAI Responses"},
	{Value: "messages", Name: "Anthropic Messages"},
	{Value: "gemini", Name: "Gemini"},
	{Value: "systemone", Name: "System One"},
}

// Use an environment reference even when the key list is already open.
// The displayed and copied commands are identical and carry no credentials.
func gatewayPowerShell(base, api, model string) string {
	if !validGatewayBase(base) {
		return ""
	}
	model = widgets.Fallback(strings.TrimSpace(model), "MODEL_ID")
	id, _ := json.Marshal(model)
	headers := `@{Authorization = "Bearer $env:MAGPIE_GATEWAY_KEY"}`
	var path, body string
	switch api {
	case "models":
		path = "/v1/models"
	case "chat":
		path = "/v1/chat/completions"
		body = fmt.Sprintf(`{"model":%s,"messages":[{"role":"user","content":"Hi"}]}`, id)
	case "responses":
		path = "/v1/responses"
		body = fmt.Sprintf(`{"model":%s,"input":"Hi"}`, id)
	case "messages":
		path = "/v1/messages"
		headers = `@{
  'x-api-key' = $env:MAGPIE_GATEWAY_KEY
  'anthropic-version' = '2023-06-01'
}`
		body = fmt.Sprintf(`{"model":%s,"max_tokens":128,"messages":[{"role":"user","content":"Hi"}]}`, id)
	case "gemini":
		path = "/v1beta/models/" + url.PathEscape(model) + ":generateContent"
		headers = `@{'x-goog-api-key' = $env:MAGPIE_GATEWAY_KEY}`
		body = `{"contents":[{"parts":[{"text":"Hi"}]}]}`
	case "systemone":
		path = "/v1/systemone"
		body = fmt.Sprintf(`{"model":%s,"state":{"message":"Hi"},"questions":{"intent":{"type":"choice","instructions":"Classify the message","choices":["greeting","other"]}}}`, id)
	default:
		return ""
	}
	// PowerShell treats typographic apostrophes as string delimiters too.
	// Escape them in JSON and percent-encode non-ASCII URL components.
	u, _ := url.Parse(strings.TrimRight(base, "/") + path)
	uri := strings.ReplaceAll(u.String(), "'", "''")
	request := "$gatewayUri = '" + uri + "'\n$gatewayHeaders = " + headers + "\n"
	invoke := "Invoke-RestMethod -Uri $gatewayUri -Headers $gatewayHeaders"
	if body == "" {
		return request + invoke + " -Method Get"
	}
	body = strings.NewReplacer("'", `\u0027`, "‘", `\u2018`, "’", `\u2019`, "‚", `\u201a`, "‛", `\u201b`).Replace(body)
	return request + "$gatewayBody = '" + body + "'\n" + invoke +
		" -Method Post -ContentType 'application/json; charset=utf-8' -Body $gatewayBody"
}

func (d *Manager) gatewayExamples(g *GatewayView, base string) {
	d.Host.Prepare("接入示例", func(ctx context.Context) (*core.Sheet, error) {
		models, _, err := modelTargets(ctx, nil)
		if err != nil {
			return nil, err
		}
		var decisions []widgets.NamedValue
		for _, group := range provider.ServedDecisionGroups() {
			id := provider.GroupPrefix + group.Group.ID
			decisions = append(decisions, widgets.NamedValue{Value: id, Name: id})
		}
		for _, entry := range provider.PickerDeciders() {
			decisions = append(decisions, widgets.NamedValue{Value: entry.ID, Name: entry.ID})
		}
		return d.gatewayExampleSheet(g, base, models, decisions), ctx.Err()
	})
}

func (g *GatewayView) baseChoices() []widgets.NamedValue {
	var addresses []widgets.NamedValue
	for _, base := range append([]string{g.Url}, g.LANURLs...) {
		if validGatewayBase(base) {
			addresses = append(addresses, widgets.NamedValue{Value: base, Name: gatewayURLLabel(base) + "   " + base})
		}
	}
	return addresses
}

func (d *Manager) gatewayExampleSheet(g *GatewayView, base string, models, decisions []widgets.NamedValue) *core.Sheet {
	addresses := g.baseChoices()
	api := "models"
	var model, decision string
	if len(models) > 0 {
		model = models[0].Value
	}
	if len(decisions) > 0 {
		decision = decisions[0].Value
	}
	return &core.Sheet{Back: true, Title: "接入示例", Body: func(c *ui.Context) {
		if len(addresses) > 1 {
			widgets.SelectValue(c, "接入地址", base, addresses, func(value string) { base = value }).FillWidth()
		} else {
			widgets.KeyValue(c, gatewayURLLabel(base), base)
		}
		selected, choices := &model, models
		if api == "systemone" {
			selected, choices = &decision, decisions
		}
		widgets.Row(c, 48).Gap(8).Children(func() {
			widgets.SelectValue(c, "接入协议", api, gatewayProtocols, func(value string) { api = value }).Width(178)
			if api == "models" {
				return
			}
			if len(choices) > 0 {
				widgets.Flex(widgets.PickModel(c, "示例模型", "model", widgets.NameOf(choices, *selected), *selected, choices, func(value string) { *selected = value }))
			} else {
				widgets.Flex(widgets.SearchField(c, "示例模型", selected, "输入模型 ID")).Label(i18n.T("示例模型"))
			}
		})
		widgets.Rule(c)
		example := gatewayPowerShell(base, api, *selected)
		widgets.Row(c, 48).Children(func() {
			widgets.Heading(c, "PowerShell")
			ui.Spacer(c)
			widgets.IconButton(c, "copy", "复制示例", false, func() { d.CopyText(example) }).Disabled(example == "")
		})
		ui.Column(c).FillWidth().Padding(12).Background(widgets.Soft).Radius(6).Children(func() {
			ui.Text(c, example).FillWidth().Font(widgets.Tokens.Font.Mo).FontSize(13).LineHeight(1.55).TextColor(widgets.Ink).Selectable()
		})
		ui.Box(c).Height(14)
		widgets.Paragraph(c, "将已启用的网关密钥填入 $env:MAGPIE_GATEWAY_KEY。可先查询模型列表，确认这把密钥可用的模型 ID。")
		if localGatewayURL(base) && !g.LocalKey {
			widgets.Paragraph(c, "本机未强制密钥认证，测试时也可将变量设为 magpie。")
		} else if g.MTLS && !localGatewayURL(base) {
			widgets.Paragraph(c, "远端连接还需通过 -Certificate 提供客户端证书。")
		}
		widgets.LinkRow(c, "管理密钥", "查看授权与限额", func() {
			d.Host.PromptSheet(nil)
			d.Host.Visit("Gateway", "网关密钥")
		})
	}}
}
