package resources

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// For display and pre-Site links only. New uploads follow artifact.ShareSite.
const magpieShareSite = "https://usemagpie.ai"

func validShareSite(site string) bool {
	return site != "" && core.PublicEndpoint(site) && !strings.ContainsAny(site, "?#\\") && !bundleSourceCredentials(site)
}

func shareSiteLabel(site string) (string, bool) {
	if !validShareSite(site) {
		return "分享服务器地址无效，请检查设置或 MAGPIE_SHARE_SITE。", false
	}
	if strings.EqualFold(strings.TrimRight(site, "/"), magpieShareSite) {
		return "Magpie 默认服务（" + site + "）", true
	}
	return "自定义分享服务（" + site + "）", true
}

// The UI needs the published version and public link, never the owner token.
type publicShare struct {
	address, site string
	version       int
}

func readPublicShare(id string) (publicShare, error) {
	s, err := artifact.Shared(id)
	if err != nil || s == nil {
		return publicShare{site: artifact.ShareSite()}, err
	}
	site := s.Site
	if site == "" {
		// Older links predate Site. Their page host can differ from the
		// upload service, and changing settings doesn't move an existing link.
		if base, ok := strings.CutSuffix(s.URL, "/a/"+s.ID); ok {
			site = base
			if base == "https://magpieusercontent.com" {
				site = magpieShareSite
			}
		}
	}
	return publicShare{s.URL, site, s.Version}, nil
}

func (s publicShare) check(id string) error {
	current, err := readPublicShare(id)
	if err == nil && current != s {
		return core.ErrChanged
	}
	return err
}

func (d *Library) shareArtifact(a *artifact.Artifact) {
	d.Host.Prepare("分享作品", func(ctx context.Context) (*core.Sheet, error) {
		s, err := readPublicShare(a.ID)
		if err != nil {
			return nil, err
		}
		lan, err := artifact.LANStateOf(ctx, a.ID)
		if err != nil {
			return nil, err
		}
		destination, canPublish := shareSiteLabel(s.site)
		return &core.Sheet{Title: "分享作品", Body: func(c *ui.Context) {
			widgets.Heading(c, a.Title)
			widgets.SectionLabel(c, "在线分享")
			widgets.Paragraph(c, destination)
			if s.address == "" {
				if canPublish {
					widgets.LinkRow(c, "发布最新版本", "确认上传后生成链接", func() { d.publishArtifact(a, s) })
				}
				widgets.LinkRow(c, "分享服务器", "设置自托管地址", func() { d.editShareSite(a) })
			} else {
				widgets.LinkRow(c, fmt.Sprintf("复制 v%d 链接", s.version), s.address, func() { d.CopyText(s.address) })
				if v := a.Latest(); v != nil && v.N != s.version && canPublish {
					widgets.LinkRow(c, "更新分享", fmt.Sprintf("发布到 v%d", v.N), func() { d.publishArtifact(a, s) })
				}
				widgets.LinkRow(c, "以所有者身份打开", "在浏览器中查看", func() { d.openOwnerLink(a.ID, s) })
				widgets.LinkRow(c, "管理访问权限", "访问范围、成员与邀请", func() { d.shareAccess(a, s) })
				widgets.LinkRow(c, "撤下分享", "原链接将失效", func() {
					d.confirmShare(a, "撤下分享", "停止通过以下链接访问「"+a.Title+"」\n"+s.address, "撤下", func(ctx context.Context) (string, error) {
						if err := s.check(a.ID); err != nil {
							return "", err
						}
						return "", artifact.Unshare(ctx, a.ID)
					})
				})
			}
			d.lanActions(c, a, lan)
		}}, nil
	})
}

func (d *Library) confirmShare(a *artifact.Artifact, title, body, verb string, change func(context.Context) (string, error)) {
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: title, Submit: verb, Body: func(c *ui.Context) {
		widgets.Paragraph(c, body)
	}, Apply: func(ctx context.Context) (string, error) {
		if err := checkArtifact(a); err != nil {
			return "", err
		}
		return change(ctx)
	}, Success: func(note string) {
		if note == "" {
			d.shareArtifact(a)
			return
		}
		d.Host.PromptSheet(&core.Sheet{Title: "分享结果", Body: func(c *ui.Context) {
			widgets.Paragraph(c, note)
			widgets.Button(c, "查看分享", false, func() { d.shareArtifact(a) })
		}})
	}})
}

func (d *Library) publishArtifact(a *artifact.Artifact, s publicShare) {
	v := a.Latest()
	destination, canPublish := shareSiteLabel(s.site)
	body := i18n.F("将「%s」v%d 的标题、简介、页面文件和附件上传到%s。", a.Title, v.N, destination)
	if v.Capabilities.Has("db") {
		body += "此版本还会上传作品的数据库内容。"
	}
	if s.address == "" {
		body += "\n默认情况下，持有链接的人可以访问作品。发布后可在「管理访问权限」中限制访问。"
	} else {
		body += "\n原链接将显示新版本，沿用已有访问权限。"
	}
	d.confirmShare(a, "发布作品", body, "确认上传并发布", func(ctx context.Context) (string, error) {
		if !canPublish {
			return "", errors.New("请先检查分享服务器地址")
		}
		if err := s.check(a.ID); err != nil {
			return "", err
		}
		shared, err := artifact.ShareLatest(ctx, a.ID)
		if err != nil {
			return "", err
		}
		return shared.Note, nil
	})
}

func (d *Library) lanActions(c *ui.Context, a *artifact.Artifact, lan artifact.LANState) {
	widgets.SectionLabel(c, "局域网")
	switch {
	case lan.Cant == "container":
		widgets.Paragraph(c, "容器环境无法提供局域网分享。")
	case lan.Cant != "":
		widgets.Paragraph(c, "未找到可用的局域网地址。")
	case lan.Away:
		widgets.Paragraph(c, "重连原局域网后链接会恢复。")
	case lan.Down:
		widgets.Paragraph(c, "局域网链接暂时不可达，请检查网关和监听端口。")
	}
	for i, address := range lan.URLs {
		widgets.LinkRow(c, fmt.Sprintf("复制地址 %d", i+1), address, func() { d.CopyText(address) })
	}
	if lan.Cant != "" && !lan.On {
		return
	}
	title, note, change := "开启局域网分享", "当前网络内持链接者可访问", artifact.ShareLAN
	if lan.On {
		title, note, change = "停止局域网分享", "现有局域网链接将失效", artifact.UnshareLAN
	}
	widgets.LinkRow(c, title, note, func() {
		d.confirmShare(a, title, "「"+a.Title+"」  "+note, title, func(context.Context) (string, error) {
			live, err := artifact.LANShared(a.ID)
			if err != nil {
				return "", err
			}
			if (live != nil) != lan.On {
				return "", core.ErrChanged
			}
			return "", change(a.ID)
		})
	})
}

func (d *Library) openOwnerLink(id string, s publicShare) {
	d.Host.Prepare("打开分享页面", func(ctx context.Context) (*core.Sheet, error) {
		if err := s.check(id); err != nil {
			return nil, err
		}
		address, err := artifact.OwnerLink(ctx, id)
		if err != nil {
			return nil, err
		}
		u, err := url.Parse(address)
		if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
			return nil, errors.New("分享服务器返回的打开地址无效")
		}
		return &core.Sheet{Title: "打开分享页面", Opened: func() {
			d.Host.PromptSheet(nil)
			if err := mygo.Shell.OpenExternal(address); err != nil {
				d.Tell("无法打开浏览器")
			}
		}}, nil
	})
}

var shareRoles = []widgets.NamedValue{
	{Value: "view", Name: "查看"}, {Value: "comment", Name: "评论"}, {Value: "interact", Name: "交互"},
	{Value: "edit", Name: "编辑"}, {Value: "admin", Name: "管理"},
}

func (d *Library) shareAccess(a *artifact.Artifact, s publicShare) {
	d.Host.Prepare("访问权限", func(ctx context.Context) (*core.Sheet, error) {
		if err := s.check(a.ID); err != nil {
			return nil, err
		}
		state, err := artifact.GetShareAccess(ctx, a.ID)
		if err != nil {
			return nil, err
		}
		for i := range state.Links {
			state.Links[i].Token = ""
		}
		return &core.Sheet{Title: "访问权限", Body: func(c *ui.Context) {
			widgets.LinkRow(c, "返回分享", a.Title, func() { d.shareArtifact(a) })
			scope := "持链接者"
			if state.Access == "invited" {
				scope = "仅受邀者"
			}
			widgets.LinkRow(c, "访问范围", scope+"  "+widgets.NameOf(shareRoles, state.DefaultRole), func() {
				d.editAccess(a, s, state)
			})
			widgets.LinkRow(c, "添加邀请", "邮箱或一次性邀请链接", func() { d.inviteMember(a, s) })
			if len(state.Requests) > 0 {
				widgets.SectionLabel(c, "访问申请")
				for _, r := range state.Requests {
					widgets.LinkRow(c.Key(r.ID), widgets.Fallback(r.Name, r.Visitor), r.Note, func() { d.reviewAccess(a, s, r) })
				}
			}
			if len(state.ACL) > 0 {
				widgets.SectionLabel(c, "已邀请")
				for _, item := range state.ACL {
					name := widgets.Fallback(item.Label, item.Subject)
					widgets.LinkRow(c.Key(item.Subject), name, widgets.NameOf(shareRoles, item.Role)+"  移除", func() {
						form := core.Confirmation("移除成员", "移除「"+name+"」对这份作品的访问权限。", "移除", nil)
						form.Apply = func(ctx context.Context) (string, error) {
							_, err := artifact.SetShareAccess(ctx, a.ID, artifact.ShareAccessPatch{Remove: item.Subject})
							return "", err
						}
						d.accessForm(a, s, form)
					})
				}
			}
			if len(state.Links) > 0 {
				widgets.SectionLabel(c, "有效邀请链接")
				for _, link := range state.Links {
					label := i18n.F("%s  已用 %d/%d", widgets.NameOf(shareRoles, link.Role), link.Uses, link.MaxUses)
					widgets.LinkRow(c.Key(link.ID), label, "撤销邀请链接", func() {
						form := core.Confirmation("撤销邀请链接", label+"\n"+link.ID, "撤销", nil)
						form.Apply = func(ctx context.Context) (string, error) {
							return "", artifact.RevokeShareInviteLink(ctx, a.ID, link.ID)
						}
						d.accessForm(a, s, form)
					})
				}
			}
		}}, nil
	})
}

func (d *Library) accessForm(a *artifact.Artifact, s publicShare, form *core.Sheet) {
	form.Back = true
	apply := form.Apply
	form.Apply = func(ctx context.Context) (string, error) {
		if err := s.check(a.ID); err != nil {
			return "", err
		}
		return apply(ctx)
	}
	form.Success = func(link string) {
		if link == "" {
			d.shareAccess(a, s)
			return
		}
		d.Host.PromptSheet(&core.Sheet{Title: "一次性邀请链接", Body: func(c *ui.Context) {
			widgets.Paragraph(c, link)
			widgets.Button(c, "复制邀请链接", true, func() { d.CopyText(link) })
			widgets.LinkRow(c, "返回访问权限", a.Title, func() { d.shareAccess(a, s) })
		}})
	}
	d.Host.PromptSheet(form)
}

func (d *Library) editAccess(a *artifact.Artifact, s publicShare, state *artifact.ShareAccessState) {
	scope := widgets.Fallback(state.Access, "anyone")
	role := widgets.Fallback(state.DefaultRole, "interact")
	d.accessForm(a, s, &core.Sheet{Title: "访问范围", Body: func(c *ui.Context) {
		widgets.NamedChoice(c, "允许访问", &scope, []widgets.NamedValue{{Value: "anyone", Name: "持链接者"}, {Value: "invited", Name: "仅受邀者"}})
		widgets.NamedChoice(c, "默认权限", &role, shareRoles)
	}, Apply: func(ctx context.Context) (string, error) {
		_, err := artifact.SetShareAccess(ctx, a.ID, artifact.ShareAccessPatch{Access: scope, DefaultRole: role})
		return "", err
	}})
}

func (d *Library) inviteMember(a *artifact.Artifact, s publicShare) {
	role, method, email := "view", "邮箱", ""
	d.accessForm(a, s, &core.Sheet{Title: "添加邀请", Submit: "邀请", Body: func(c *ui.Context) {
		widgets.Choice(c, "邀请方式", &method, []string{"邮箱", "一次性链接"})
		if method == "邮箱" {
			widgets.Input(c, "收件人邮箱", "name@example.com", &email)
		}
		widgets.NamedChoice(c, "受邀权限", &role, shareRoles)
	}, Apply: func(ctx context.Context) (string, error) {
		if method == "邮箱" {
			if strings.TrimSpace(email) == "" {
				return "", errors.New("请填写收件人邮箱")
			}
			_, err := artifact.SetShareAccess(ctx, a.ID, artifact.ShareAccessPatch{InviteEmail: strings.TrimSpace(email), InviteRole: role})
			return "", err
		}
		link, err := artifact.CreateShareInviteLink(ctx, a.ID, role, 1, 0)
		if err != nil {
			return "", err
		}
		if link.URL == "" {
			return "", errors.New("分享服务器未返回邀请链接")
		}
		return link.URL, nil
	}})
}

func (d *Library) reviewAccess(a *artifact.Artifact, s publicShare, r artifact.ShareAccessReq) {
	role, decision := "view", "approve"
	d.accessForm(a, s, &core.Sheet{Title: "处理访问申请", Submit: "确认", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "申请人", widgets.Fallback(r.Name, r.Visitor))
		widgets.RawParagraph(c, r.Note)
		widgets.NamedChoice(c, "决定", &decision, []widgets.NamedValue{{Value: "approve", Name: "同意"}, {Value: "deny", Name: "拒绝"}})
		if decision == "approve" {
			widgets.NamedChoice(c, "授予权限", &role, shareRoles)
		}
	}, Apply: func(ctx context.Context) (string, error) {
		return "", artifact.DecideShareRequest(ctx, a.ID, r.ID, decision, role)
	}})
}
