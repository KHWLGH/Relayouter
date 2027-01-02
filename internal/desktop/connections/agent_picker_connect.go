package connections

import (
	"crypto/sha256"
	"errors"
	"maps"
	"os"
	"slices"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// ChoiceWarning is shared by the Agents page and the tray. A directly
// accessed model can remove the gateway wiring, even without touching the
// connection switch. Joined clients keep the gateway alongside their own.
func (a AgentInfo) ChoiceWarning(f widgets.Item, value string) string {
	if a.restoreGroup != "" {
		return i18n.F("将路由组「%s」恢复到 %s 的模型列表并切换到该组。", a.restoreGroup, a.Name)
	}
	if !a.Connected || a.native || f.Note == value || isEffort(f.ID) {
		return ""
	}
	if a.listID == "reasonix" && value == "" {
		if old := a.selectedOption(f); old == nil || old.Ref == "" {
			return ""
		}
		for _, other := range a.Fields {
			if o := a.selectedOption(other); other.ID != f.ID && o != nil && o.Ref != "" {
				return ""
			}
		}
		return i18n.F("还原此角色后，%s 将不再使用网关，并移除网关供应商和专用凭据。", a.Name)
	}
	main := "model"
	if len(a.Options[main]) == 0 {
		for _, field := range a.Fields {
			if slices.ContainsFunc(a.Options[field.ID], func(o agent.Option) bool { return o.Ref != "" }) {
				main = field.ID
				break
			}
		}
	}
	if main != f.ID || value != "" && a.joined {
		return ""
	}
	if old := a.selectedOption(f); old != nil && old.Direct != "" {
		return ""
	}
	if value == "" {
		return i18n.F("使用默认模型会断开 %s 的网关连接。若要恢复接入前的配置，请取消并选择「断开接入」。", a.Name)
	}
	next := a.selectedOption(widgets.Item{ID: f.ID, Note: value})
	if next != nil && next.Direct != "" && !next.Via {
		return i18n.F("切换到「%s」会断开 %s 的网关连接，改用自己的账号直连 %s。", widgets.Fallback(next.Label, value), a.Name, next.Direct)
	}
	if a.typedModel == value {
		return i18n.F("「%s」不在模型列表中。使用此 ID 可能会断开 %s 的网关连接。", value, a.Name)
	}
	return ""
}

// Model picks on an unconnected client first install the gateway and only
// then set the requested model. Keep the adapter's own restoration record
// and use its Disconnect implementation, never replace the user's files.
func pickWithRecovery(live *agent.Agent, f agent.Field, option agent.Option, before map[string]string) error {
	v := option.Value
	if option.Ref == "" || live.Native != nil || f.Rewire != nil || f.Own || f.OwnValue != nil && f.OwnValue(v) || live.Wired() {
		return live.Pick(f.Key, v)
	}
	if f.Set == nil {
		return core.ErrChanged
	}
	connected, err := live.ConnectHow()
	if err != nil {
		return err
	}
	if connected.How == "kept" {
		return core.ErrChanged
	}
	after := live.Values()
	if after[f.Key] == v {
		return nil
	}
	revision, readable := agentFileRevision(live.Path)
	if !slices.ContainsFunc(agentPicks(live, f, after), func(o agent.Option) bool {
		return o.Value == v && o.Ref == option.Ref && o.Direct == option.Direct && o.Via == option.Via
	}) {
		err = core.ErrChanged
	} else {
		err = live.Apply(f.Key, v)
	}
	if err == nil {
		return nil
	}
	// A failed Set may have modified part of the configuration, or the
	// client may have changed it independently. Undo only our own connect.
	recheck, ok := agentFileRevision(live.Path)
	if !readable || !ok || revision != recheck || !maps.Equal(after, live.Values()) || !live.Wired() {
		return errors.Join(err, errors.New("接入后配置已变化，未自动断开。请检查当前连接和模型。"))
	}
	if undo := live.Disconnect(); undo != nil {
		return errors.Join(err, errors.New("模型切换失败，未能恢复接入前的配置。"), undo)
	}
	if live.Wired() || !maps.Equal(before, live.Values()) {
		return errors.Join(err, errors.New("模型切换失败，请检查恢复后的连接和模型。"))
	}
	return err
}

func agentFileRevision(path string) ([sha256.Size]byte, bool) {
	if path == "" {
		return [sha256.Size]byte{}, true
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return [sha256.Size]byte{}, true
	}
	return sha256.Sum256(b), err == nil
}
