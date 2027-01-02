package connections

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func modelPickerLists(s *settings.Settings) []map[string][]string {
	return []map[string][]string{s.PickedModels, s.HiddenModels, s.OrderedModels, s.FastPicks, s.UltraPicks}
}

// The jobs in Magpie's provider/job_models.go are moved internally but
// their saved targets need to be considered before granting a new ID.
func modelJobRefs(s *settings.Settings) []string {
	refs := []string{
		s.Vision, s.Translate, s.ImageGen, s.VideoGen, s.SpeechToText, s.TextToSpeech,
		s.RedactRouteTo, s.CodexTitles, s.CodexDescriptions, s.CodexPredictions,
		s.CodexSuggestions, s.CodexSmallModel, s.CodexAutoReview, s.CodexImages,
		s.CodexSubagentModel, s.CodexCompactModel, s.AgySubagentModel, s.DesktopSubagentModel,
		s.DshCompactModel, s.GroupDraft, s.Searcher,
	}
	refs = append(refs, s.SearcherThen...)
	return slices.AppendSeq(refs, maps.Values(s.ModelEffortDeciders))
}

// Magpie moves unprefixed list entries itself. Older versions wrote
// magpie/ references as well. Keep the spelling and order of each list.
func moveLegacyPickerRefs(move func(string) string) error {
	cfg, err := settings.RefChecked()
	if err != nil {
		return err
	}
	legacy := func(id string) string {
		if strings.HasPrefix(id, "magpie/") {
			return move(id)
		}
		return id
	}
	found := slices.ContainsFunc(cfg.Fallback, func(id string) bool { return move(id) != id })
	for _, id := range cfg.ModelEffortDeciders {
		found = found || legacy(id) != id
	}
	for _, lists := range modelPickerLists(cfg) {
		for _, ids := range lists {
			found = found || slices.ContainsFunc(ids, func(id string) bool { return legacy(id) != id })
		}
	}
	if !found {
		return nil
	}
	return settings.Edit(func(s *settings.Settings) error {
		update := func(ids []string, move func(string) string) error {
			for i, id := range ids {
				if next := move(id); next != id {
					if slices.Contains(ids, next) {
						return core.ErrChanged
					}
					ids[i] = next
				}
			}
			return nil
		}
		for _, lists := range modelPickerLists(s) {
			for _, ids := range lists {
				if err := update(ids, legacy); err != nil {
					return err
				}
			}
		}
		for key, id := range s.ModelEffortDeciders {
			s.ModelEffortDeciders[key] = legacy(id)
		}
		return update(s.Fallback, move)
	})
}

func groupModelRefs(g provider.Group) []string {
	refs := []string{g.Pick, g.Review}
	if pid, model, _, ok := provider.FirstMember(g.First); ok {
		refs = append(refs, pid+"/"+model)
	} else if g.First != "" {
		refs = append(refs, g.First)
	}
	for _, ids := range [][]string{
		g.Members, g.Off, g.Fast, g.Ultra, g.Standard, g.Placed, g.Seen, g.RuleOnly, g.Exclude, g.Classifiers(),
	} {
		refs = append(refs, ids...)
	}
	refs = slices.AppendSeq(refs, maps.Keys(g.Weights))
	refs = slices.AppendSeq(refs, maps.Keys(g.WeightTenths))
	refs = slices.AppendSeq(refs, maps.Keys(g.Caps))
	refs = slices.AppendSeq(refs, maps.Keys(g.EffortMaps))
	refs = slices.AppendSeq(refs, maps.Keys(g.GroupEfforts))
	for _, rule := range g.Rules {
		refs = append(refs, rule.Uses()...)
	}
	return refs
}

// Inspect stored references, including pins and disabled members hidden
// from the live list. A mapping cannot merge two distinct routing choices.
func checkModelRoutingDestination(ref string) error {
	stored, err := provider.Stored()
	if err != nil {
		return err
	}
	has := func(id string) bool {
		id = strings.TrimPrefix(id, "magpie/")
		if id == ref {
			return true
		}
		m, _ := provider.MemberEffort(id)
		return m == ref
	}
	for _, p := range stored {
		if slices.ContainsFunc(p.Fallback, has) {
			return errModelDestination
		}
	}
	groups, err := provider.StoredGroups()
	if err != nil {
		return err
	}
	for _, g := range groups {
		if slices.ContainsFunc(groupModelRefs(g), has) {
			return errModelDestination
		}
		for _, excluded := range g.Exclude {
			if strings.EqualFold(strings.TrimPrefix(excluded, "magpie/"), ref) {
				return errModelDestination
			}
		}
	}
	return nil
}

// Magpie remaps exact IDs in groups. A member pinned to a specific effort
// or account is stored as provider/id:high#account, so that exact match
// misses it. Move just these decorated references before SetModelID,
// within the same providers.json rollback boundary.
func movePinnedModelMembers(from, to string) error {
	groups, err := provider.StoredGroups()
	if err != nil {
		return err
	}
	var updates []provider.Group
	for _, g := range groups {
		moved := false
		for _, ref := range groupModelRefs(g) {
			id := strings.TrimPrefix(ref, "magpie/")
			if id == from || !strings.HasPrefix(id, from) {
				continue
			}
			if model, _ := provider.MemberEffort(id); model != from {
				continue
			}
			next := strings.TrimSuffix(ref, id) + to + strings.TrimPrefix(id, from)
			g.RenameMember(ref, next)
			for _, ids := range [][]string{g.Seen, g.Exclude} {
				for i, value := range ids {
					if value == ref {
						ids[i] = next
					}
				}
			}
			g.MapClassifiers(func(x string) string {
				if x == ref {
					return next
				}
				return x
			})
			moved = true
		}
		if moved {
			updates = append(updates, g)
		}
	}
	return provider.RestoreGroups(updates)
}

// The upstream hook moves a key's allowed models, but leaves its aliases
// and scoped spending limits alone. Do not reset a budget by rewriting it.
type modelKeyMove struct {
	id            string
	before, after map[string]string
}

type modelKeyMoves []modelKeyMove

func checkModelKeyReferences(from, to string) (modelKeyMoves, error) {
	keys, err := access.List()
	if err != nil {
		return nil, err
	}
	var changes modelKeyMoves
	for _, k := range keys {
		for _, m := range k.Models {
			if strings.EqualFold(m, to) && !strings.EqualFold(m, from) {
				return nil, errModelDestination
			}
		}
		for _, limit := range k.Limits() {
			for _, id := range limit.Models {
				if strings.EqualFold(id, to) || strings.EqualFold(id, from) {
					return nil, errors.New("网关密钥对该模型设有独立用量限制，请先核对限制范围")
				}
			}
		}
		var next map[string]string
		for name, ref := range k.Aliases {
			if strings.EqualFold(name, to) || strings.EqualFold(ref, to) && !strings.EqualFold(ref, from) {
				return nil, errModelDestination
			}
			if strings.EqualFold(ref, from) {
				if next == nil {
					next = maps.Clone(k.Aliases)
				}
				next[name] = to
			}
		}
		if next != nil {
			if _, err := access.CleanAliases(next); err != nil {
				return nil, errModelDestination
			}
			changes = append(changes, modelKeyMove{k.ID, k.Aliases, next})
		}
	}
	return changes, nil
}

func (moves modelKeyMoves) apply() error {
	for _, change := range moves {
		current, err := access.List()
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(current, func(k access.Key) bool {
			return k.ID == change.id && maps.Equal(k.Aliases, change.before)
		}) {
			return core.ErrChanged
		}
		if _, err := access.Update("aliases-key", access.Change{Key: change.id, Aliases: change.after}); err != nil {
			return err
		}
	}
	return nil
}
