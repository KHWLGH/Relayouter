package connections

import (
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func isEffort(id string) bool {
	return id == "effort" || strings.HasSuffix(id, "_effort")
}

// An existing override may no longer be offered by the current model.
// Keep it at its own stop, without adding a writable option to the catalog.
func effortStops(options []widgets.NamedValue, value string) ([]widgets.NamedValue, int) {
	if i := slices.IndexFunc(options, func(o widgets.NamedValue) bool { return o.Value == value }); i >= 0 {
		return options, i
	}
	at := 0
	if rank := slices.Index(effortOrder, value); rank >= 0 {
		for at < len(options) && slices.Index(effortOrder, options[at].Value) <= rank {
			at++
		}
	}
	label := widgets.Fallback(effortNames[value], widgets.Fallback(value, "默认"))
	return slices.Insert(slices.Clone(options), at, widgets.NamedValue{Value: value, Name: label}), at
}

type effortTrack struct {
	value                string
	options              []widgets.NamedValue
	at                   float64
	armed, cancel, focus bool
}

func effortBars(stops, options []widgets.NamedValue, at, current int) int {
	level, total := 0, 0
	for i, o := range stops {
		switch o.Value {
		case "", "off", "none", "auto":
			continue
		}
		// Agent-specific options count. An unknown, previously saved
		// override is displayed but cannot rank among those levels.
		if i == current && len(stops) > len(options) && !slices.Contains(effortOrder, o.Value) {
			continue
		}
		total++
		if i == at {
			level = total
		}
	}
	if level == 0 {
		return 0
	}
	return max(1, int(math.Round(4*float64(level)/float64(total))))
}

// SliderBase handles keyboard steps, thumb dragging and accessibility.
// Keep drag positions in this widget and commit only the settled stop.
func effortSlider(c *ui.Context, id string, field widgets.Item, options []widgets.NamedValue, blocked, tray bool, choose func(string)) {
	stops, current := effortStops(options, field.Note)
	last := len(stops) - 1
	box := ui.Column(c.Key(id + "/" + field.ID)).FillWidth().Shrink(0)
	s := ui.Local(box, "effort-track", func() effortTrack { return effortTrack{focus: tray} })
	if s.value != field.Note || !slices.Equal(s.options, options) || blocked {
		s.value, s.options, s.at = field.Note, options, float64(current)
		s.cancel, s.armed = s.armed || s.cancel, false
	}
	disabled := blocked || last == 0
	label := func(i int) string { return i18n.T(stops[i].Name) }
	commit := func() {
		s.armed = false
		to := int(s.at)
		if !disabled && !s.cancel && to >= 0 && to <= last && to != current {
			s.focus = true
			// The catalog (including the optimistic preview), not a lingering
			// pointer position, owns the next frame after a failed save.
			s.at = float64(current)
			choose(stops[to].Value)
		}
	}
	box.Children(func() {
		at := int(s.at)
		track := func() {
			slider := ui.SliderBase(c.Key("rail"), &s.at, 0, float64(max(1, last))).Step(1).PaddingX(8).Height(28).
				Label(i18n.F("调整%s", i18n.T(field.Name))).Cursor(ui.CursorPointer).Disabled(disabled)
			if tray {
				slider.FillWidth()
			} else {
				widgets.Flex(slider)
			}
			if s.focus && !disabled {
				slider.Focus()
				s.focus = false
			}
			button, pressed := slider.PressedButton()
			held := pressed && button == 0
			if slider.PressCanceled() || s.cancel && !held {
				s.cancel, s.armed, s.at = false, false, float64(current)
				at = current
			} else if held && !s.cancel {
				s.armed = true
			} else if !held && s.armed {
				commit()
			}
			slider.Value(label(at)).OnChange(func() {
				if !held {
					commit()
				}
			})
			widgets.Tip(c, slider, "拖动后松开即可保存，也可以按方向键、Home 或 End。")
			slider.Draw(func(p *ui.Painter, r ui.Rect) {
				left, center, w := r.X+8, r.Y+r.H/2, max(0, r.W-16)
				step := w / float32(max(1, last))
				x := left + float32(at)*step
				p.Fill(ui.Rect{X: left, Y: center - 1.5, W: w, H: 3}, widgets.Line, 1.5)
				p.Fill(ui.Rect{X: left, Y: center - 1.5, W: x - left, H: 3}, widgets.Ink, 1.5)
				for i := 0; i <= last; i++ {
					dot := widgets.Dim
					if i < at {
						dot = widgets.Ink
					}
					p.Fill(ui.Rect{X: left + step*float32(i) - 2.5, Y: center - 2.5, W: 5, H: 5}, dot, 2.5)
				}
				p.Fill(ui.Rect{X: x - 7, Y: center - 7, W: 14, H: 14}, widgets.Ink, 7)
				p.Fill(ui.Rect{X: x - 4, Y: center - 4, W: 8, H: 8}, widgets.Reverse, 4)
			})
		}
		value := func() {
			lit := effortBars(stops, options, at, current)
			ui.Row(c).AlignItems(ui.End).Gap(2).Children(func() {
				for i := range 4 {
					col := widgets.Line
					if i < lit {
						col = widgets.Ink
					}
					ui.Box(c).Size(2, float32(4+3*i)).Radius(1).Background(col)
				}
			})
			text := widgets.RawTip(c, widgets.RawLabel(c, label(at), 13, widgets.Ink).FontWeight(600).TruncateMiddle().MaxWidthPercent(40), label(at))
			if !tray {
				// Fix the thumb geometry across short and long level names.
				var width float32
				for i := range stops {
					w, _ := c.MeasureText(0, ui.Span{Text: label(i), Font: c.Theme().Font, Weight: 600, Size: 13})
					width = max(width, w)
				}
				text.Width(width + 2)
			}
		}
		if !tray {
			widgets.Row(c, 30).Gap(7).Children(func() { track(); value() })
			return
		}
		widgets.Row(c, 36).Gap(7).Children(func() {
			widgets.Flex(widgets.Label(c, field.Name, 13, widgets.Body))
			value()
		})
		track()
		widgets.Row(c, 22).Children(func() {
			widgets.RawLabel(c, label(0), 12, widgets.Body).MaxWidthPercent(48)
			ui.Spacer(c)
			if last > 0 {
				widgets.RawLabel(c, label(last), 12, widgets.Body).MaxWidthPercent(48)
			}
		})
	})
}

// TrayEffort uses the same option IDs as the main pane. Only named levels
// returned by the agent can be written.
func TrayEffort(c *ui.Context, a AgentInfo, f widgets.Item, blocked bool, save func(agent.Option)) bool {
	if !isEffort(f.ID) || len(a.Options[f.ID]) == 0 {
		return false
	}
	options := a.Options[f.ID]
	levels := a.Choices[f.ID]
	if len(levels) == 0 {
		levels = agentChoices(orderedEfforts(options), effortNames)
	}
	effortSlider(c, a.ID, f, levels, blocked, true, func(value string) {
		if i := slices.IndexFunc(options, func(o agent.Option) bool { return o.Value == value }); i >= 0 {
			save(options[i])
		}
	})
	return true
}
