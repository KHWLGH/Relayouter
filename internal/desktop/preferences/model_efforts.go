package preferences

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/modelchoices"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func effortName(level string) string {
	labels := map[string]string{"": "自动", "none": "关闭", "minimal": "最低", "low": "低", "medium": "中", "high": "高", "xhigh": "极高", "max": "最高", "ultra": "超高"}
	return widgets.Fallback(labels[level], level)
}

type jobEffort struct {
	model, picked, effective string
	levels                   []string
}

func readJobEffort(s settings.Settings, key string) (jobEffort, error) {
	defer provider.Hold()()
	switch key {
	case "visionEffort":
		ref := s.Vision
		if ref == "" || gateway.VisionMissing() != "" {
			ref = gateway.AutoVision()
		}
		return jobEffort{ref, s.VisionEffort, gateway.VisionEffortNow(), gateway.VisionEfforts()}, nil
	case "searcherEffort":
		return jobEffort{gateway.Searcher(), s.SearcherEffort, gateway.SearchEffortNow(), gateway.SearchEfforts()}, nil
	default:
		ref := s.GroupDraft
		if _, _, ok := provider.Resolve(ref); ref == "" || !ok {
			var err error
			ref, err = modelchoices.AutoTextModel(s)
			if err != nil {
				return jobEffort{}, err
			}
		}
		return jobEffort{ref, s.GroupDraftEffort, gateway.SideEffort(ref, s.GroupDraftEffort), gateway.ModelEfforts(ref)}, nil
	}
}

func (d *Editor) editJobEffort(f Preference) {
	d.Host.Prepare(f.Title, func(ctx context.Context) (*core.Sheet, error) {
		s, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		e, err := readJobEffort(s, f.Key)
		if err != nil {
			return nil, err
		}
		choice := e.picked
		options := []widgets.NamedValue{{Name: "自动"}}
		for _, level := range e.levels {
			options = append(options, widgets.NamedValue{Value: level, Name: effortName(level)})
		}
		if choice != "" && !slices.Contains(e.levels, choice) {
			options = append(options, widgets.NamedValue{Value: choice, Name: effortName(choice) + "（已保存）"})
		}
		return &core.Sheet{Title: f.Title, Dirty: func() bool { return choice != e.picked }, Body: func(c *ui.Context) {
			widgets.KeyValue(c, "当前模型", widgets.Fallback(e.model, "暂无可用模型"))
			if len(e.levels) == 0 {
				modelHint(c, "当前模型未提供可选推理强度。已有设置会保留，也可以恢复自动。")
			} else if e.effective != e.picked {
				modelHint(c, "已保存的强度不在当前模型的可选范围内，实际使用「"+effortName(e.effective)+"」。")
			} else {
				modelHint(c, "仅列出当前模型支持的强度。自动模式由网关根据模型能力决定。")
			}
			widgets.NamedChoice(c, "推理强度", &choice, options)
		}, Apply: func(context.Context) (string, error) {
			if choice != "" && choice != e.picked {
				now, err := settings.LoadChecked()
				if err != nil {
					return "", err
				}
				current, err := readJobEffort(now, f.Key)
				if err != nil || current.model != e.model || !slices.Contains(current.levels, choice) {
					return "", core.ErrChanged
				}
			}
			data, _ := json.Marshal(choice)
			return "", saveSetting(f.Key, e.picked, data)
		}}, ctx.Err()
	})
}
