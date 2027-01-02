package preferences

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/settingsapi"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/modelchoices"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type jobCatalog struct {
	options                  []widgets.NamedValue
	automatic, missing, note string
	icons                    map[string]string
}

// This is only read when opening a picker. The settings search and unrelated
// settings pages never need to enumerate all providers or load model lists.
func readJobModels(s settings.Settings, key string) jobCatalog {
	defer provider.Hold()()
	j := jobCatalog{icons: make(map[string]string)}
	add := func(ref, name, source string) {
		j.options = append(j.options, modelchoices.Option(&s, ref, name, source))
	}
	all := provider.All()
	for _, p := range all {
		j.icons[p.ID] = p.Icon
	}
	var ending *gateway.Ending
	switch key {
	case "vision", "translate", "groupDraft":
		if key == "vision" {
			j.automatic, j.missing = gateway.AutoVision(), gateway.VisionMissing()
		} else {
			auto, err := modelchoices.AutoTextModel(s)
			if err != nil {
				j.note = "读取记忆模型配置失败，无法自动选择。"
			}
			j.automatic = auto
			picked := s.Translate
			if key == "groupDraft" {
				picked = s.GroupDraft
			}
			if picked != "" && picked != "off" {
				if _, _, ok := provider.Resolve(picked); !ok {
					j.missing = picked
				}
			}
		}
		for _, e := range provider.NewestFirst(provider.Served()) {
			if key == "vision" && (!e.Images || e.ImageInput != nil && !*e.ImageInput) {
				continue
			}
			// Hand-entered IDs can also appear in the chat catalog, even
			// after the user marks one as an image, speech or video endpoint.
			if e.Group == "" && (s.ModelKinds[e.ID] != "" || catalog.ImagesAPI(e.Model) ||
				catalog.FilmsID(e.Model) || catalog.ServesOf(e.Model) != "") {
				continue
			}
			if e.Group != "" {
				add(e.ID, cmp.Or(e.Name, e.Group), "路由组")
			} else if e.Provider.Ready() && (key == "vision" || !e.Provider.DecideOnly()) {
				add(e.ID, cmp.Or(e.Name, e.Model), e.Provider.Shown())
			}
		}
	case "imageGen":
		j.automatic, j.missing = gateway.AutoDrawer(), gateway.DrawerMissing()
		j.options = modelchoices.ImageModelOptions(s)
		if gateway.DrawerHidden(s.ImageGen) {
			j.note = "当前模型已从供应商列表隐藏，改选后可能不再列出。"
		}
		ending = gateway.PickEnding(s.ImageGen)
	case "videoGen":
		j.automatic, j.missing = gateway.AutoVideomaker(), gateway.VideomakerMissing()
		disabled := provider.DisabledPattern()
		for _, p := range all {
			if !p.On() || p.DecideOnly() {
				continue
			}
			for _, m := range catalog.NewestFirst(gateway.Videomakers(p)) {
				ref := p.ID + "/" + m.ID
				if ref != s.VideoGen && (p.VideomakerHidden(m.ID) || disabled(p.ID, m.ID) != "") {
					continue
				}
				add(ref, cmp.Or(m.Name, m.ID), p.Shown())
			}
		}
	case "textToSpeech", "speechToText":
		kind, picked := catalog.ServesSpeech, s.TextToSpeech
		if key == "speechToText" {
			kind, picked = catalog.ServesTranscription, s.SpeechToText
		}
		serving := gateway.ServingAll(kind)
		groupOK := gateway.AudioGroupsIn(kind, serving)
		j.automatic = gateway.FirstServingIn(serving)
		j.missing = gateway.AudioMissingIn(kind, picked, serving, groupOK)
		ending = gateway.AudioEnding(kind, picked, serving)
		names := map[string]string{}
		for _, p := range all {
			if !p.On() || p.DecideOnly() {
				continue
			}
			for _, m := range p.AudioModels() {
				names[p.ID+"/"+m.ID] = m.Name
			}
		}
		for _, ref := range serving {
			pid, id, _ := strings.Cut(ref, "/")
			if p, err := provider.Find(pid); err == nil && (ref == picked || !p.APIModelHidden(id)) {
				add(ref, cmp.Or(names[ref], id), p.Shown())
			}
		}
		for _, g := range provider.Groups() {
			if !g.Disabled && !g.Hidden && groupOK(g.Ref()) {
				add(g.Ref(), cmp.Or(g.Name, g.ID), "路由组")
			}
		}
	case "searcher":
		j.automatic = gateway.AutoSearcher()
		if gateway.SearcherUnused() != "" {
			j.missing = s.Searcher
		}
		search := newSearchModelEditor(settings.Settings{ModelNames: s.ModelNames}, gateway.Searchers())
		for _, id := range search.choices {
			j.options = append(j.options, widgets.NamedValue{Value: id, Name: search.labels[id]})
		}
	}
	if ending != nil && ending.Model != "" {
		j.note = ending.Model + " 的服务截止日期为 " + ending.Day + "，建议更换模型。"
	}
	return j
}

func (j jobCatalog) offers(ref string) bool {
	return slices.ContainsFunc(j.options, func(v widgets.NamedValue) bool { return v.Value == ref })
}

func (d *Editor) editJobModel(f Preference) {
	d.Host.Prepare(f.Title, func(ctx context.Context) (*core.Sheet, error) {
		s, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		if f.Key == "videoGen" && s.ImageGen == "off" {
			return nil, errors.New("图像生成已关闭。开启图像生成后才能使用视频生成。")
		}
		old, _ := settingsapi.Value(s, f.Key)
		j := readJobModels(s, f.Key)
		p := newJobPicker(f, j, old.(string))
		if host, ok := d.Host.(interface{ OpenModelMCP(string) }); ok && p.mcp != "" {
			p.assign = func() {
				d.Host.PromptSheet(nil)
				host.OpenModelMCP(p.mcp)
			}
		}
		return &core.Sheet{Title: f.Title, Width: 720, Body: p.view, Dirty: p.dirty, Apply: p.save}, ctx.Err()
	})
}

func (p *jobPicker) save(ctx context.Context) (string, error) {
	if !p.dirty() {
		return "", nil
	}
	s, err := settings.LoadChecked()
	if err != nil {
		return "", err
	}
	if p.field.Key == "videoGen" && s.ImageGen == "off" {
		return "", core.ErrChanged
	}
	if p.choice != "" && p.choice != "off" && !readJobModels(s, p.field.Key).offers(p.choice) {
		return "", errors.New("该模型已不在可用列表中。请检查供应商状态或重新选择。")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	data, _ := json.Marshal(p.choice)
	return "", saveSetting(p.field.Key, p.original, data)
}
