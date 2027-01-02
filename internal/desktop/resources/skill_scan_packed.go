//go:build packedassets

package resources

import (
	"context"

	"github.com/yetone/magpie/internal/library"
)

func scanSkills(ctx context.Context, guard func() (func(), error)) ([]library.SkillCheck, error) {
	return library.CheckSkillsContext(ctx, guard)
}
