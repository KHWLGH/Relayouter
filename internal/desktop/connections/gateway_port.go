package connections

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type portChange struct {
	moved      []string
	agentError string
}

func portNumber(raw string) (int, error) {
	p, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || p == 0 || settings.CheckPort(p) != nil {
		return 0, errors.New("请输入 1024 至 65535 之间的端口号")
	}
	return p, nil
}

func freePort(port int, lan bool) (int, error) {
	host := "127.0.0.1"
	if lan {
		host = "0.0.0.0"
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		if proc.PortReserved(err) {
			return 0, fmt.Errorf("端口 %d 被系统保留或被独占，请换一个端口", port)
		}
		return 0, fmt.Errorf("无法使用端口 %d，请换一个端口", port)
	}
	n := ln.Addr().(*net.TCPAddr).Port
	return n, ln.Close()
}

func savePort(was, next int, lan bool) error {
	return settings.Edit(func(s *settings.Settings) error {
		if s.Port != was || s.LAN != lan || os.Getenv("MAGPIE_ADDR") != "" {
			return core.ErrChanged
		}
		s.Port = next
		return nil
	})
}

type gatewayListener interface {
	Addr() string
	Relisten() error
}

// The tray can stop and restart the gateway while a sheet is open. A
// replacement in the same process can own the same port and PID.
func (d *Manager) gatewayEditorCurrent(run *core.LocalGateway) bool {
	current := false
	check := func() { current = d.Running == run && !d.GatewayBusy }
	if d.Win == nil {
		check()
	} else {
		mygo.RunOnMain(check)
	}
	return current
}

// The saved address is always the loopback client address. A shared
// dual-stack listener can report either wildcard, including on Windows.
func gatewayBoundAt(addr, saved string, shared bool) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || net.JoinHostPort("127.0.0.1", port) != saved {
		return false
	}
	if shared {
		return net.ParseIP(host).IsUnspecified()
	}
	return host == "127.0.0.1"
}

// A stopped Server can still return the address of its old socket. Check
// the process answering on loopback again after the editor has been open.
func checkGatewayOwner(server gatewayListener, saved string, shared bool) error {
	if server == nil || !gatewayBoundAt(server.Addr(), saved, shared) {
		return core.ErrChanged
	}
	if served := gateway.ServedAt("http://" + saved); !served.Running || served.Pid != os.Getpid() {
		return errors.New("当前监听端口已不由此窗口管理，请刷新网关状态")
	}
	return nil
}

// The original GUI's port endpoint owns its own server. Move this window's
// listener instead, using the same Magpie settings and agent rewriter.
func movePort(ctx context.Context, run *core.LocalGateway, expected string, next int) (portChange, error) {
	var result portChange
	if os.Getenv("MAGPIE_ADDR") != "" {
		return result, errors.New("网关地址由 MAGPIE_ADDR 指定，请先移除该环境变量并重启")
	}
	if next == 0 || settings.CheckPort(next) != nil {
		return result, errors.New("网关端口范围为 1024 至 65535")
	}
	current, err := settings.LoadChecked()
	if err != nil {
		return result, err
	}
	if settings.SavedAddrOf(current) != expected {
		return result, core.ErrChanged
	}
	if strconv.Itoa(next) == gateway.Port() {
		return result, errors.New("请指定与当前端口不同的端口号")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if run == nil {
		if !datadir.Independent() && gateway.Running() {
			return result, errors.New("当前由其他进程提供网关，请在该进程中更改端口")
		}
	} else if run.Server == nil || !gatewayBoundAt(run.Server.Addr(), expected, current.LAN) {
		return result, core.ErrChanged
	}
	if _, err := freePort(next, current.LAN); err != nil {
		return result, err
	}
	// Capture only agents still wired to this address before changing it.
	// An independent profile cannot establish which Agents belong to
	// another listener on this address. A stopped profile edits its port only.
	var on []*agent.Agent
	if run != nil || !datadir.Independent() {
		on = agent.OnGateway()
	}
	if run != nil {
		if err := checkGatewayOwner(run.Server, expected, current.LAN); err != nil {
			return result, err
		}
	} else if !datadir.Independent() && gateway.ServedAt("http://"+expected).Running {
		return result, core.ErrChanged
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if err := savePort(current.Port, next, current.LAN); err != nil {
		return result, err
	}
	if run != nil {
		// Relisten binds the new port before letting the old one go. Undo
		// just our settings change if another listener won the race.
		err := run.Server.Relisten()
		nextAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(next))
		if err == nil && !gatewayBoundAt(run.Server.Addr(), nextAddr, current.LAN) {
			err = errors.New("网关未切换到新监听地址")
		}
		if err != nil {
			back := savePort(next, current.Port, current.LAN)
			if back == nil {
				back = run.Server.Relisten()
			}
			if back == nil && !gatewayBoundAt(run.Server.Addr(), expected, current.LAN) {
				back = errors.New("网关未恢复原监听地址")
			}
			if back != nil {
				return result, fmt.Errorf("切换端口失败，恢复时遇到错误 %w", back)
			}
			return result, fmt.Errorf("切换端口失败，已恢复原端口。%w", err)
		}
	}
	if gateway.Port() != strconv.Itoa(next) {
		return result, core.ErrChanged
	}
	gateway.ClearHeld()
	result.moved, err = agent.Rewire(on)
	agent.Rescan()
	if err != nil {
		// The listener and any successful rewrites now use the new port.
		// Report partial completion rather than inviting a second move.
		result.agentError = core.ErrorText(err)
	}
	return result, nil
}

func (d *Manager) editGatewayPort(g *GatewayView) {
	run := d.Running
	start := run == nil && d.GatewayFailure != ""
	current := g.Address
	d.Host.Prepare("更改网关端口", func(ctx context.Context) (*core.Sheet, error) {
		// Opening the editor is read-only. Probe a suggestion on loopback
		// and check the requested scope when the user confirms.
		suggestion, _ := freePort(0, false)
		return d.gatewayPortSheet(run, start, current, suggestion), ctx.Err()
	})
}

func (d *Manager) gatewayPortSheet(run *core.LocalGateway, start bool, current string, suggested int) *core.Sheet {
	_, value, _ := net.SplitHostPort(current)
	var result portChange
	title := "保存并同步"
	note := "会同步更新已接入网关的 Agent 配置。手动填写过地址的客户端需要改用新端口。"
	if run == nil && datadir.Independent() {
		title = "保存端口"
		note = "只修改独立目录的网关端口。启动成功后，可在 Agents 中重新接入需要使用它的客户端。"
	}
	if start {
		title = "保存并启动"
	}
	return &core.Sheet{Title: "更改网关端口", Submit: title, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "当前地址", current)
		widgets.Input(c, "网关端口", "1024 – 65535", &value).Label(i18n.T("网关端口"))
		widgets.Row(c, 50).Gap(8).Children(func() {
			if suggested > 0 {
				widgets.Button(c, "使用空闲端口 "+strconv.Itoa(suggested), false, func() { value = strconv.Itoa(suggested) })
			}
			widgets.Button(c, "默认 "+strconv.Itoa(settings.DefaultPort), false, func() { value = strconv.Itoa(settings.DefaultPort) })
		})
		widgets.Paragraph(c, note)
	}, Apply: func(ctx context.Context) (string, error) {
		if !d.gatewayEditorCurrent(run) {
			return "", core.ErrChanged
		}
		port, err := portNumber(value)
		if err != nil {
			return "", err
		}
		result, err = movePort(ctx, run, current, port)
		return strconv.Itoa(port), err
	}, Success: func(port string) {
		d.GatewayFailure = ""
		d.GatewayRetrying = false
		if start {
			d.Host.StartGateway()
		}
		msg := "网关端口已改为 " + port
		if len(result.moved) > 0 {
			msg += "，已同步 " + strings.Join(result.moved, "、")
		}
		if result.agentError == "" {
			d.Tell(msg)
			return
		}
		d.Host.PromptSheet(&core.Sheet{Title: "部分 Agent 需要重新接入", Body: func(c *ui.Context) {
			widgets.Paragraph(c, msg)
			widgets.Paragraph(c, result.agentError)
			widgets.Button(c, "查看 Agents", true, func() { d.Host.PromptSheet(nil); d.OpenAgent("") })
		}})
	}}
}
