//go:build !packedassets

package resources

import (
	"context"

	"github.com/yetone/magpie/internal/library"
)

func scanSkills(ctx context.Context, guard func() (func(), error)) ([]library.SkillCheck, error) {
	// Plain Go unit tests use the unmodified upstream module.
	release, err := guard()
	if err != nil {
		return nil, err
	}
	defer release()
	return library.CheckSkills()
}
