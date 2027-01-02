package connections

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

// Magpie stores either exclusions or an allowlist. During a mode switch a
// missing ID has no row from which a later switch can recover its choice.
// Keep only these exceptions. Never copy agent configuration or credentials.
type offlineModels struct {
	Hidden []string `json:"hidden,omitempty"`
	Picked []string `json:"picked,omitempty"`
}

func offlineModelsFile() string { return filepath.Join(settings.Dir(), "relayouter-agent-lists.json") }

func (l *agentModelList) saveList(ctx context.Context, next provider.ModelList, apply func(provider.ModelList) error) error {
	cfg, err := settings.RefChecked()
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(l.agentListSnapshot, agentListAt(cfg, l.id)) {
		return core.ErrChanged
	}
	if next.Only == l.original.Only {
		return apply(next)
	}
	path := offlineModelsFile()
	unlock, ok := filelock.Lock(path+".lock", time.Second)
	if !ok {
		return core.ErrChanged
	}
	defer unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	records := refFields{}
	before, err := os.ReadFile(path)
	if err == nil {
		if json.Unmarshal(before, &records) != nil || records == nil {
			return errors.New("无法读取离线模型的选择记录，请检查 relayouter-agent-lists.json")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var prev offlineModels
	fields := refFields{}
	if raw, ok := records[l.id]; ok {
		if json.Unmarshal(raw, &prev) != nil || json.Unmarshal(raw, &fields) != nil || fields == nil {
			return errors.New("无法读取离线模型的选择记录，请检查 relayouter-agent-lists.json")
		}
	}
	known := map[string]bool{}
	for _, m := range l.models {
		known[m.ID] = true
	}
	// If an offline ID was explicitly changed elsewhere since the last
	// switch, the current Magpie choice wins over our remembered choice.
	missing := func(ids []string) []string {
		var out []string
		for _, ref := range ids {
			id := provider.PublicRef(ref)
			if !known[id] {
				out = append(out, id)
				known[id] = true
			}
		}
		return out
	}
	var keep offlineModels
	if next.Only {
		keep.Hidden = missing(l.original.Hidden)
		keep.Picked = missing(prev.Picked)
		next.Picked = append(next.Picked, keep.Picked...)
	} else {
		keep.Picked = missing(l.original.Picked)
		keep.Hidden = missing(slices.Concat(prev.Hidden, l.dormantHidden))
		next.Hidden = append(next.Hidden, keep.Hidden...)
	}
	if slices.Equal(prev.Hidden, keep.Hidden) && slices.Equal(prev.Picked, keep.Picked) {
		return apply(next)
	}
	// Keep other Agents and any newer fields on this Agent intact.
	delete(fields, "hidden")
	delete(fields, "picked")
	if len(keep.Hidden) > 0 {
		fields["hidden"], _ = json.Marshal(keep.Hidden)
	}
	if len(keep.Picked) > 0 {
		fields["picked"], _ = json.Marshal(keep.Picked)
	}
	if len(fields) == 0 {
		delete(records, l.id)
	} else {
		records[l.id], err = json.Marshal(fields)
		if err != nil {
			return err
		}
	}
	raw, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	if err := edit.WritePrivate(path, raw); err != nil {
		return err
	}
	if err := apply(next); err != nil {
		if len(before) == 0 {
			before = []byte("{}")
		}
		return errors.Join(err, edit.WritePrivate(path, before))
	}
	return nil
}
