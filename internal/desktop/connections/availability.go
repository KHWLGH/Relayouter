package connections

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var pauseHours = [...]int{1, 4, 12, 24}

func sameExpiry(a, b *time.Time) bool {
	return a == b || a != nil && b != nil && a.Equal(*b)
}

func pauseStatus(until *time.Time) string {
	return "停用至 " + until.Local().Format("01/02 15:04")
}

func (p ProviderInfo) setEnabled(on bool, pause time.Duration) error {
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
	live, err := p.requestTarget()
	if err != nil {
		return err
	}
	if !sameExpiry(live.OffUntilAt(), p.offUntil) {
		return core.ErrChanged
	}
	if pause > 0 {
		return provider.SetOffFor(p.ID, time.Now().Add(pause))
	}
	return provider.SetOff(p.ID, !on)
}

const lastKeyHint = "请先启用另一把密钥，或停用整个供应商"

func (p ProviderInfo) canPauseKey(k provider.KeyInfo) bool {
	return !k.Active || slices.ContainsFunc(p.Keys, func(other provider.KeyInfo) bool {
		return other.On && other.ID != k.ID
	})
}

func (p ProviderInfo) setKeyEnabled(k provider.KeyInfo, on bool, pause time.Duration) error {
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
	live, err := currentKey(p, k)
	if err != nil {
		return err
	}
	// Disabling the active key promotes the next enabled one. It may
	// have been switched off in a different window since this row loaded.
	if !on && k.Active && len(live.KeysOn()) < 2 {
		return errors.New(lastKeyHint)
	}
	if pause > 0 {
		return provider.SetKeyOffFor(p.ID, k.ID, time.Now().Add(pause))
	}
	return provider.SetKeyOn(p.ID, k.ID, on)
}

func (d *Manager) pauseFor(name string, hours int, apply func(time.Duration) error) {
	d.Host.PromptSheet(nil)
	d.Host.Change(i18n.F("%s 已停用 %d 小时", name, hours), func() error {
		return apply(time.Duration(hours) * time.Hour)
	})
}

func (d *Manager) pauseMenu(name string, apply func(time.Duration) error) func(*ui.Menu) {
	return func(m *ui.Menu) {
		for _, hours := range pauseHours {
			if m.Item(i18n.F("停用 %d 小时", hours)).Chosen() {
				d.pauseFor(name, hours, apply)
			}
		}
	}
}

func (d *Manager) pauseButtons(c *ui.Context, name string, apply func(time.Duration) error) {
	widgets.SectionLabel(c, "临时停用")
	widgets.Row(c, 55).Gap(8).Children(func() {
		for _, hours := range pauseHours {
			widgets.Button(c, fmt.Sprintf("%d 小时", hours), false, func() {
				d.pauseFor(name, hours, apply)
			}).Disabled(d.Saving)
		}
	})
}
