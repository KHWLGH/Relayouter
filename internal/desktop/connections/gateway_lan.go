package connections

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

const gatewayLANEnv = "监听地址由 MAGPIE_ADDR 指定，请移除该环境变量并重启后再更改共享范围"

// Keep only what the user confirms. In particular, the settings contain a
// legacy credential which must never reach the sheet or an error message.
type gatewayLANState struct {
	port              int
	shared, tls, mtls bool
	allow, keyID      string
	allowEnv          bool
}

func readGatewayLAN() (gatewayLANState, error) {
	if os.Getenv("MAGPIE_ADDR") != "" {
		return gatewayLANState{}, errors.New(gatewayLANEnv)
	}
	s, err := settings.LoadChecked()
	if err != nil {
		return gatewayLANState{}, err
	}
	allowed, fromEnv := gateway.AllowIPs()
	return gatewayLANState{
		port: s.Port, shared: s.LAN, keyID: s.LANKeyID,
		tls: gateway.TLSOn(), mtls: s.MTLS,
		allow: strings.Join(allowed, "、"), allowEnv: fromEnv,
	}, nil
}

func (s gatewayLANState) savedAddr() string {
	return settings.SavedAddrOf(settings.Settings{Port: s.port})
}

func (s gatewayLANState) listenAddr() string {
	if !s.shared {
		return s.savedAddr()
	}
	_, port, _ := net.SplitHostPort(s.savedAddr())
	return net.JoinHostPort("0.0.0.0", port)
}

type gatewayLANOps struct {
	server    gatewayListener
	configure func(on, rotate bool) error
	connected func() []*agent.Agent
	rekey     func([]*agent.Agent) ([]string, error)
}

func (op gatewayLANOps) bind(want gatewayLANState) error {
	current, err := readGatewayLAN()
	if err != nil {
		return err
	}
	if current.port != want.port || current.shared != want.shared {
		return core.ErrChanged
	}
	if want.shared && (current.allow != want.allow || current.allowEnv != want.allowEnv ||
		current.tls != want.tls || current.mtls != want.mtls) {
		return core.ErrChanged
	}
	if err := op.server.Relisten(); err != nil {
		return err
	}
	if !gatewayBoundAt(op.server.Addr(), want.savedAddr(), want.shared) {
		return errors.New("网关未切换到确认的监听地址")
	}
	return nil
}

// Undo a failed expansion only while our change is still current. Keep
// Magpie's named key and its revocation history, and never rotate it.
func (op gatewayLANOps) restoreLocal(before gatewayLANState, rewired []*agent.Agent) error {
	current, err := readGatewayLAN()
	if err != nil {
		return err
	}
	if current.port != before.port {
		return core.ErrChanged
	}
	if current.shared {
		if err := op.configure(false, false); err != nil {
			return err
		}
	}
	err = op.bind(before)
	if len(rewired) > 0 {
		_, syncErr := op.rekey(rewired)
		err = errors.Join(err, syncErr)
	}
	return err
}

// The first return value describes a committed change needing attention.
// When narrowing fails Magpie drops the wildcard socket and retries on
// loopback. Restoring LAN in that case would expose the gateway again.
func (op gatewayLANOps) apply(ctx context.Context, before gatewayLANState) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if os.Getenv("MAGPIE_ADDR") != "" || op.server == nil || !gatewayBoundAt(op.server.Addr(), before.savedAddr(), before.shared) {
		return "", core.ErrChanged
	}
	on := op.connected()
	if err := checkGatewayOwner(op.server, before.savedAddr(), before.shared); err != nil {
		return "", err
	}
	current, err := readGatewayLAN()
	if err != nil {
		return "", err
	}
	if current != before {
		return "", core.ErrChanged
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	next := before
	next.shared = !before.shared
	if err := op.configure(next.shared, false); err != nil {
		return "", err
	}
	err = op.bind(next)
	if err != nil && !next.shared {
		// Only sync the agents if the narrower setting actually stuck.
		// Another window may have changed the address during Relisten.
		now, loadErr := readGatewayLAN()
		if loadErr != nil || now.shared || now.port != next.port {
			return "", errors.Join(err, loadErr, core.ErrChanged)
		}
	}
	var rewired []*agent.Agent
	if err == nil || !next.shared {
		rewired = on
		_, syncErr := op.rekey(on)
		err = errors.Join(err, syncErr)
	}
	if err == nil {
		return "", nil
	}
	if !next.shared {
		return core.ErrorText(err), nil
	}
	if back := op.restoreLocal(before, rewired); back != nil {
		return "", fmt.Errorf("开启共享失败，恢复本机接入时遇到错误。%w", back)
	}
	return "", fmt.Errorf("开启共享失败，已恢复仅本机监听。%w", err)
}

func (d *Manager) EditGatewayLAN() {
	run := d.Running
	switch {
	case d.GatewayBusy || d.Saving:
		d.Tell("网关正在处理其他操作，请稍后再试")
		return
	case os.Getenv("MAGPIE_ADDR") != "":
		d.Tell(gatewayLANEnv)
		return
	case run == nil || run.Server == nil:
		d.Tell("请先在此窗口启动内置网关，再更改局域网共享")
		return
	}
	d.Host.Prepare("局域网共享", func(ctx context.Context) (*core.Sheet, error) {
		before, err := readGatewayLAN()
		if err != nil {
			return nil, err
		}
		if err := checkGatewayOwner(run.Server, before.savedAddr(), before.shared); err != nil {
			return nil, err
		}
		op := gatewayLANOps{server: run.Server, configure: access.ConfigureLAN, connected: agent.OnGateway, rekey: agent.Rekey}
		return d.gatewayLANSheet(run, before, op), ctx.Err()
	})
}

func (d *Manager) gatewayLANSheet(run *core.LocalGateway, before gatewayLANState, op gatewayLANOps) *core.Sheet {
	next := before
	next.shared = !before.shared
	verb := "开启共享"
	if before.shared {
		verb = "关闭共享"
	}
	sheet := &core.Sheet{Title: "局域网共享", Submit: verb, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "当前监听", before.listenAddr())
		widgets.KeyValue(c, "切换后监听", next.listenAddr())
		widgets.Rule(c)
		if next.shared {
			source := "允许来源"
			if before.allowEnv {
				source = "MAGPIE_ALLOW_IPS"
			}
			widgets.KeyValue(c, source, widgets.Fallback(before.allow, "所有来源"))
			transport := "HTTP"
			if before.tls {
				transport = "HTTPS"
			}
			if before.mtls {
				transport = "HTTPS · 需客户端证书"
			}
			widgets.KeyValue(c, "远程连接", transport)
			widgets.Paragraph(c, "网关将在所有网络接口上监听，包括本机的公网接口。其他设备须使用已启用的网关密钥，首次开启时 Magpie 会创建默认密钥。")
		} else {
			widgets.Paragraph(c, "其他设备将无法再通过局域网直连。已有网关密钥仍可在本机使用。")
		}
		widgets.Paragraph(c, "Magpie 会同步已接入且通过网络访问的 Agent。本机客户端继续使用 "+before.savedAddr()+"。")
	}, Apply: func(ctx context.Context) (string, error) {
		if !d.gatewayEditorCurrent(run) {
			return "", core.ErrChanged
		}
		warning, err := op.apply(ctx, before)
		agent.Rescan()
		return warning, err
	}, Success: func(warning string) {
		if warning != "" {
			d.Host.PromptSheet(&core.Sheet{Title: "共享已关闭，请检查本机接入", Body: func(c *ui.Context) {
				widgets.Paragraph(c, warning)
				widgets.LinkRow(c, "网关状态", "查看监听地址", func() { d.Host.PromptSheet(nil); d.Host.Visit("Gateway", "") })
				widgets.LinkRow(c, "Agents", "检查接入配置", func() { d.Host.PromptSheet(nil); d.Host.Visit("Agents", "") })
			}})
			return
		}
		if next.shared {
			d.Tell("局域网共享已开启，可在网关状态查看接入地址")
		} else {
			d.Tell("局域网共享已关闭，网关仅监听本机")
		}
	}}
	sheet.Dismiss = func() {
		// Even a rolled-back first activation can leave a named key.
		if sheet.Issue != "" {
			d.Host.InvalidateRelated()
			d.Host.FetchSection(true)
		}
	}
	return sheet
}
