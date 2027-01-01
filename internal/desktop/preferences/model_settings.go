package preferences

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

var modelAliases = map[string]string{
	"vision":          "识图 看图 图片识别 图像识别 图片描述 多模态 magpie-vision",
	"imageGen":        "图像模型 图片模型 生图 绘图 文生图 图片生成 magpie-image",
	"videoGen":        "视频模型 文生视频 图生视频 magpie-image",
	"speechToText":    "语音模型 转录 语音识别 ASR STT",
	"textToSpeech":    "语音模型 朗读 语音合成 TTS",
	"imageTimeout":    "图片超时 生图等待 分钟",
	"searcher":        "主搜索模型 搜索引擎 联网搜索 magpie-web-search",
	"keepHeldAfter":   "保持等待状态",
	"translateOK":     "启用翻译 市场翻译",
	"translateSkills": "翻译技能 供应商 授权 撤销",
	"codexWarmQuiet":  "免打扰 安静时段 禁止预热",
	"claudeWarmQuiet": "免打扰 安静时段 禁止预热",
}

// Keep the controls for each task together independently of settingsapi's
// CLI order. New settings remain reachable even before they are grouped.
var modelGroups = []struct{ title, keys string }{
	{"图片与视频", "vision visionEffort imageGen videoGen imageResolution imageTimeout"},
	{"语音", "speechToText textToSpeech"},
	{"联网搜索", "searcher searcherEffort searcherThen searchFirst"},
	{"翻译", "translate translateOK translateSkills"},
	{"路由组与备用模型", "groupDraft groupDraftEffort fallback groupSink groupFirstToken groupPatience classifyTimeout"},
	{"请求与重试", "retryCount refusalRetries retryCodes passCodes retryAfterCap keepHeldAfter noLoopGuard"},
	{"模型名称与回复", "modelNameFormat replyModel conciseOutput"},
	{"账号预热", "codexWarmup claudeWarmup codexWarmAts claudeWarmAts codexWarmQuiet claudeWarmQuiet"},
	{"Claude", "claudeLeanPrompt claudePrintMode claudeNoExtraUsage claudeRegionHold claudeWaysOut"},
}

func (d *Editor) modelSections(c *ui.Context, fields []Preference, width float32) {
	remaining := make(map[string]*Preference, len(fields))
	for i := range fields {
		remaining[fields[i].Key] = &fields[i]
	}
	var rows []Preference
	for _, group := range modelGroups {
		rows = rows[:0]
		for key := range strings.FieldsSeq(group.keys) {
			if field := remaining[key]; field != nil {
				rows = append(rows, *field)
				delete(remaining, key)
			}
		}
		if len(rows) != 0 {
			settingHeading(c, group.title)
			d.fieldRows(c.Key(group.title), rows, width)
			if group.title == "联网搜索" {
				settingLink(c, searchAPITitle, searchAPINote, d.ManageSearchAPIs)
			}
		}
	}
	for _, field := range fields {
		if remaining[field.Key] != nil {
			d.settingRow(c.Key(field.Key), field, width)
		}
	}
}

func prepareModelField(f *Preference, s *settings.Settings, raw any) bool {
	if n, ok := modelLimits[f.Key]; ok {
		f.Value = n.label(limitValue(raw))
		return true
	}
	switch f.Key {
	case "vision", "imageGen", "videoGen", "speechToText", "textToSpeech", "translate", "searcher", "groupDraft":
		ref := raw.(string)
		f.Value = widgets.Fallback(s.ModelNames[ref], ref)
		if ref == "" {
			f.Value = "自动"
		} else if ref == "off" {
			f.Value = "关闭"
		}
		if f.Key == "videoGen" && s.ImageGen == "off" {
			f.blocked = "已随图像生成关闭"
		}
	case "visionEffort", "searcherEffort", "groupDraftEffort":
		f.Value = effortName(raw.(string))
		if f.Key == "visionEffort" && s.Vision == "off" || f.Key == "searcherEffort" && s.Searcher == "off" {
			f.blocked = "已随模型关闭"
		}
	case "translateSkills":
		allowed := 0
		for _, state := range s.TranslateSkills {
			if state == settings.SkillsTranslated {
				allowed++
			}
		}
		f.Value = fmt.Sprintf("已允许 %d 家供应商", allowed)
	case "translateOK":
		if s.Translate == "off" {
			f.blocked = "翻译已关闭"
		} else if s.Translate != "" {
			f.blocked = "已指定翻译模型"
		}
		return false
	case settings.ClockCodexQuiet, settings.ClockClaudeQuiet:
		f.Value = widgets.Fallback(raw.(string), "关闭")
	default:
		return false
	}
	return true
}

func (d *Editor) editModelField(field Preference) bool {
	if limit, ok := modelLimits[field.Key]; ok {
		d.editModelLimit(field, limit)
		return true
	}
	switch field.Key {
	case "vision", "imageGen", "videoGen", "speechToText", "textToSpeech", "translate", "searcher", "groupDraft":
		d.editJobModel(field)
	case "visionEffort", "searcherEffort", "groupDraftEffort":
		d.editJobEffort(field)
	case "translateSkills":
		d.editSkillConsent(field)
	case settings.ClockCodexQuiet, settings.ClockClaudeQuiet:
		d.editQuietHours(field)
	default:
		return false
	}
	return true
}
