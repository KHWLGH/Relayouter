package preferences

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/masking"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Keep just the labels and IDs. A provider.Entry also points at the
// provider's credentials and is only needed while reading the catalog.
type maskRouteView struct {
	target       string
	defaultOn    bool
	invalid      bool
	unlisted     bool
	catalogIssue bool
	providers    []widgets.Item
	models       []widgets.NamedValue
}

var errMaskRouteSettings = errors.New("无法完整读取改发设置，请重试")

func maskRouteCandidate(e provider.Entry) bool {
	return e.Group != "" || e.Provider != nil && e.Provider.Ready() && !e.Provider.DecideOnly() && e.Provider.SkipsRedaction()
}

func readMaskRoute(ctx context.Context, choices bool) (*maskRouteView, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	defer filememo.Hold()()
	defer provider.Hold()()
	s := settings.RefWhole()
	if s == nil {
		return nil, errMaskRouteSettings
	}
	v := &maskRouteView{target: s.RedactRouteTo, defaultOn: masking.WantedIn(s)}
	if provider.FileError() != nil {
		// The target is stored separately. It can still be inspected or cleared.
		v.catalogIssue = true
		return v, ctx.Err()
	}
	for _, p := range provider.All() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !p.SkipsRedaction() {
			continue
		}
		note := p.ID
		if !p.On() {
			note = "未启用 · " + note
		}
		v.providers = append(v.providers, widgets.Item{ID: p.ID, Name: widgets.Fallback(p.Shown(), p.ID), Note: note})
	}
	if id := strings.TrimSpace(v.target); id != "" {
		// Resolve also accepts old group names and provider/model IDs that
		// the catalog no longer advertises. Such a target can still receive text.
		v.invalid = !gateway.MaskRoute(id)
		v.unlisted = !v.invalid && !slices.ContainsFunc(provider.Served(), func(e provider.Entry) bool { return e.ID == id })
	}
	if !choices {
		return v, ctx.Err()
	}
	for _, e := range provider.NewestFirst(provider.Served()) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !maskRouteCandidate(e) || !gateway.MaskRoute(e.ID) {
			continue
		}
		source := "路由组"
		if e.Group == "" {
			source = widgets.Fallback(e.Provider.Shown(), e.Provider.ID)
		}
		name := widgets.Fallback(provider.ShownName(s, e.ID, e.Name), e.ID)
		v.models = append(v.models, widgets.NamedValue{Value: e.ID, Name: name + " · " + source})
	}
	return v, ctx.Err()
}

func (v *maskRouteView) summary() string {
	id := redact.Scrub(strings.TrimSpace(v.target))
	switch {
	case id == "":
		return "关闭"
	case v.catalogIssue:
		return "待核验 · " + id
	case v.invalid:
		return "已失效 · " + id
	case v.unlisted:
		return "目录外仍可改发 · " + id
	default:
		return id
	}
}

func saveMaskRoute(ctx context.Context, previous, next string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s := settings.RefWhole()
	if s == nil {
		return errMaskRouteSettings
	}
	if s.RedactRouteTo != previous {
		return core.ErrChanged
	}
	next = strings.TrimSpace(next)
	if next == strings.TrimSpace(previous) {
		return nil
	}
	// MaskRoute itself reads settings. Resolve outside Edit's write lock,
	// then compare the original value again under the lock.
	if next != "" {
		defer provider.Hold()()
		if provider.FileError() != nil {
			return errors.New("无法读取供应商配置，请重新加载")
		}
		if !slices.ContainsFunc(provider.Served(), func(e provider.Entry) bool {
			return e.ID == next && maskRouteCandidate(e)
		}) || !gateway.MaskRoute(next) {
			return errors.New("改发目标已不可用，或有成员、备用目标不允许原文，请重新选择")
		}
	}
	return settings.Edit(func(s *settings.Settings) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.RedactRouteTo != previous {
			return core.ErrChanged
		}
		s.RedactRouteTo = next
		return nil
	})
}
