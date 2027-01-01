package connections

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Use the full Agents catalog, including hidden installations. Quick only
// includes visible agents with a model picker.
func (d *Manager) ConnectedAgents(c *ui.Context, catalog *AgentCatalog) {
	found := false
	stale := catalog == d.Agents.Data && (d.Agents.Busy || d.Agents.Issue != "")
	for _, item := range catalog.Items {
		a := catalog.Agents[item.ID]
		if !a.Connected {
			continue
		}
		found = true
		a.Name = widgets.MagpieCaption(a.Name)
		row := c.Key(a.ID)
		widgets.TitleRow(row, a.Name, a.ID, func() {
			widgets.Button(row, "预览恢复", false, func() {
				d.previewDisconnect(a, true)
			}).Label(i18n.T("预览恢复") + " " + a.ID).Disabled(d.Saving || stale)
		})
		if a.path != "" {
			ui.Text(row, a.path).FillWidth().FontSize(13).TextColor(widgets.Body).Selectable().MarginBottom(10)
		}
		widgets.Rule(row)
	}
	if !found && !stale {
		widgets.Paragraph(c, "当前未检测到已接入的 Agent。")
	}
}
