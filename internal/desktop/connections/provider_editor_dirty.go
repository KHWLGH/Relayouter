package connections

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Compare the form as displayed. A saved workspace URL can be a template
// here, and moving a local server also moves each field's reset value.
func (v *providerEditor) addressInputs() []string {
	values := []string{v.baseAPI, provider.WithScheme(v.server, "http"), strings.TrimSpace(v.workspace),
		strings.TrimSpace(v.project), strings.TrimSpace(v.location)}
	for _, field := range v.fields {
		values = append(values, v.addressURL(field))
	}
	return values
}

// Checking a draft must not run validation, project URLs into the editor,
// look up a remote icon or persist an uploaded image.
func (v *providerEditor) dirty() bool {
	p := v.before
	if v.preview.plan != nil || v.unredacted != p.Unredacted || v.options.dirty(p) || v.modelPanel != nil && v.modelPanel.pending() {
		return true
	}
	if p.Account != nil {
		return strings.TrimSpace(v.name) != strings.TrimSpace(p.DisplayName)
	}
	if strings.TrimSpace(v.name) != strings.TrimSpace(p.Name) || strings.TrimSpace(v.id) != p.ID ||
		v.listOff != p.ListOff || strings.TrimSpace(v.key) != "" || strings.TrimSpace(v.fill.text) != "" ||
		!slices.Equal(v.initialAddresses, v.addressInputs()) {
		return true
	}
	for _, field := range v.fields {
		// An empty replacement explicitly removes a private protocol URL.
		if field.private && field.replace {
			return true
		}
	}
	for _, row := range v.alternates {
		if row.changed(row.original) {
			return true
		}
	}
	icon := &v.icon
	address := strings.TrimSpace(icon.address)
	return icon.icon != p.Icon || icon.from != p.IconFrom || len(icon.data) != 0 ||
		address != "" && address != icon.from
}

// Opening a protected value for replacement leaves it untouched until
// something is entered. Explicit removal has its own control.
func (v providerValue) changed(original string) bool {
	text := strings.TrimSpace(v.text)
	return v.remove || text != "" && text != original
}

func (o *providerOptions) dirty(p *provider.Provider) bool {
	if o.providerBehavior != behaviorOf(p) || o.proxyMode != proxyChoice(p.Proxy) ||
		o.proxyMode == "custom" && o.proxy.changed(p.Proxy) {
		return true
	}
	if p.Account != nil {
		return false
	}
	var vertex provider.Vertex
	if p.Vertex != nil {
		vertex = *p.Vertex
	}
	if o.credentials.changed(vertex.Credentials) || o.impersonate.changed(vertex.Impersonate) ||
		o.accessID.changed(p.AccessKeyID) || o.secret.changed(p.SecretAccessKey) || o.session.changed(p.SessionToken) {
		return true
	}
	if headerListChanged(o.pass, p.PassHeaders) || headerListChanged(o.reply, p.ReplyHeaders) {
		return true
	}
	for _, row := range o.headers {
		if (!row.saved && strings.TrimSpace(row.name) != "") || row.changed(p.Headers[row.name]) {
			return true
		}
	}
	for _, row := range o.body {
		if (!row.saved && strings.TrimSpace(row.name) != "") || row.changed(string(p.ExtraBody[row.name])) {
			return true
		}
	}
	return false
}

func headerListChanged(text string, saved []string) bool {
	initial := strings.Join(saved, ", ")
	return text != initial && !slices.Equal(widgets.SplitList(text), widgets.SplitList(initial))
}
