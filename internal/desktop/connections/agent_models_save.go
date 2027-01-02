package connections

import (
	"context"
	"reflect"
	"slices"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

// Compare the stored lists before normalizing anything. An old, unsorted
// list is valid. An empty pick list is different from an absent pick list.
type agentListSnapshot struct {
	original                                      provider.ModelList
	global, dormantHidden                         []string
	joins, tiersHidden, rawOwnHidden, rawOwnShown bool
}

func agentListAt(s *settings.Settings, id string) agentListSnapshot {
	l := agentListSnapshot{
		global:       s.HiddenModels[provider.EveryAgent],
		joins:        slices.Contains(s.PicksJoin, id),
		tiersHidden:  slices.Contains(s.PickerTiersHidden, id),
		rawOwnHidden: slices.Contains(s.OwnModelsHidden, id),
		rawOwnShown:  slices.Contains(s.OwnModelsShown, id),
	}
	if names, ok := s.Visible[id]; ok {
		l.original.Visible = &names
	}
	l.original.Order = s.OrderedModels[id]
	if picked, ok := s.PickedModels[id]; ok {
		l.original.Only, l.original.Picked = true, picked
		l.dormantHidden = s.HiddenModels[id]
	} else {
		l.original.Hidden = s.HiddenModels[id]
	}
	return l
}

// Check and update the exact fields of this agent under Magpie's settings
// lock. The provider catalog has its own locks, so never consult it here.
func (l *agentModelList) editSettings(ctx context.Context, refresh bool, change func(*settings.Settings)) error {
	err := settings.Edit(func(s *settings.Settings) error {
		if l.id == "" || l.id == provider.EveryAgent || !reflect.DeepEqual(l.agentListSnapshot, agentListAt(s, l.id)) {
			return core.ErrChanged
		}
		change(s)
		return ctx.Err()
	})
	if err == nil && refresh {
		catalog.Touched()
	}
	return err
}

func putModelIDs(dst *map[string][]string, id string, ids []string, present bool) {
	if !present {
		delete(*dst, id)
		return
	}
	if *dst == nil {
		*dst = map[string][]string{}
	}
	if ids == nil {
		ids = []string{}
	}
	(*dst)[id] = ids
}

func (l *agentModelList) writeList(ctx context.Context, next provider.ModelList, after *agentListSnapshot) error {
	return l.editSettings(ctx, true, func(s *settings.Settings) {
		if !reflect.DeepEqual(l.original.Visible, next.Visible) {
			if next.Visible == nil {
				delete(s.Visible, l.id)
			} else {
				putModelIDs(&s.Visible, l.id, *next.Visible, true)
			}
		}
		if !slices.Equal(l.original.Order, next.Order) {
			putModelIDs(&s.OrderedModels, l.id, next.Order, len(next.Order) > 0)
		}
		if l.moved || l.reset {
			return
		}
		if next.Only {
			putModelIDs(&s.PickedModels, l.id, next.Picked, true)
			if !l.original.Only {
				delete(s.HiddenModels, l.id)
			}
		} else {
			delete(s.PickedModels, l.id)
			putModelIDs(&s.HiddenModels, l.id, next.Hidden, len(next.Hidden) > 0)
		}
		if after != nil {
			*after = agentListAt(s, l.id)
		}
	})
}

func setListFlag(ids []string, id string, on bool) []string {
	ids = slices.DeleteFunc(ids, func(v string) bool { return v == id })
	if on {
		ids = append(ids, id)
		slices.Sort(ids)
	}
	return ids
}
