package connections

import (
	"context"
	"errors"
	"slices"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

// Capture only the exact fields being moved. The provider's original ID
// remains resolvable, but a retired alias no longer names that model.
type modelAgentMove struct {
	id, name, path, field, value, suffix string
}

func modelAgentMoves(ctx context.Context, ref string) ([]modelAgentMove, error) {
	clients, err := agent.DetectedKnown()
	if err != nil {
		return nil, err
	}
	var moves []modelAgentMove
	for _, a := range clients {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if a.Disconnected() || !a.Wired() || !slices.Contains(a.Models(), ref) {
			continue
		}
		before := len(moves)
		cur := a.Values()
		for _, f := range a.Fields {
			value := cur[f.Key]
			if value == "" || f.Own || f.OwnValue != nil && f.OwnValue(value) || a.Native == nil && f.Set == nil {
				continue
			}
			model, suffix, one := value, "", true
			if a.SplitSuffix != nil {
				model, suffix, one = a.SplitSuffix(value)
			}
			if !one {
				continue
			}
			if !slices.ContainsFunc(a.Picks(f, cur), func(o agent.Option) bool {
				return o.Value == model && o.Ref == ref
			}) {
				continue
			}
			moves = append(moves, modelAgentMove{a.ID, a.Name, a.Path, f.Key, value, suffix})
		}
		if len(moves) == before {
			return nil, errors.New("有 Agent 正在使用此模型，无法安全同步配置，请先切换到其他模型")
		}
	}
	return moves, ctx.Err()
}

func migrateModelAgents(moves []modelAgentMove, to string) error {
	var problems []error
	for _, m := range moves {
		if err := m.apply(to); err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

func (m modelAgentMove) apply(to string) error {
	a, err := agent.Find(m.id)
	if err != nil {
		return err
	}
	if a.Path != m.path || a.Disconnected() || !a.Detected() {
		return core.ErrChanged
	}
	f := a.Field(m.field)
	if f == nil || f.Own || a.Native == nil && f.Set == nil {
		return core.ErrChanged
	}
	cur := a.Values()
	for _, o := range a.Picks(*f, cur) {
		if o.Ref != to || o.Value == "" {
			continue
		}
		next := o.Value + m.suffix
		if cur[m.field] == next {
			return nil
		}
		// One field may follow another. Re-read each before changing it.
		if cur[m.field] != m.value || f.OwnValue != nil && f.OwnValue(next) {
			return core.ErrChanged
		}
		if err := a.Apply(m.field, next); err != nil {
			return err
		}
		if a.Values()[m.field] != next {
			return core.ErrChanged
		}
		return nil
	}
	return core.ErrChanged
}
