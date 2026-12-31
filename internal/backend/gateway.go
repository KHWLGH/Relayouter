package backend

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/pluginrt"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/datadir"
)

// Only used when migrating legacy desktop startup preferences.
func AutoStartAllowed() bool {
	_, err := os.Stat(filepath.Join(settings.Dir(), "gateway-paused.json"))
	return errors.Is(err, os.ErrNotExist)
}

// Winsock reports WSAEADDRINUSE (10048) for an occupied port and
// WSAEACCES (10013) for an exclusive listener or a reserved range.
func PortConflict(err error) bool {
	return errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, syscall.Errno(10048)) || proc.PortReserved(err)
}

func GatewayError(err error) error {
	if !PortConflict(err) {
		return err
	}
	port := gateway.Port()
	if owner := gateway.LastHeld(); owner != nil && owner.Port == port {
		if owner.Reserved {
			return fmt.Errorf("Windows 已保留端口 %s，请更换网关端口", port)
		}
		name := owner.Name
		if name == "" && owner.Tailscale {
			name = "Tailscale"
		}
		if owner.PID > 0 {
			name += " (PID " + strconv.Itoa(owner.PID) + ")"
		}
		if name != "" {
			return fmt.Errorf("端口 %s 正由 %s 使用", port, name)
		}
	}
	return fmt.Errorf("无法监听端口 %s，端口已被占用或由系统保留", port)
}

func existingGateway(start bool) (bool, error) {
	if datadir.Independent() {
		if !start {
			return false, nil
		}
		return false, fmt.Errorf("端口 %s 已由另一个网关使用，请更换端口或停止该网关", gateway.Port())
	}
	gateway.ClearHeld()
	return true, nil
}

// Serve only owns the listener it starts. Never send a stop or handover
// request to another desktop or a gateway running as a service.
func Serve(ctx context.Context, start bool, ready func(*gateway.Server)) (external bool, err error) {
	if gateway.Running() {
		return existingGateway(start)
	}
	if !start || ctx.Err() != nil {
		return false, nil
	}
	if _, err := pluginrt.Refresh(); err != nil {
		return false, err
	}
	server := gateway.New()
	if ctx.Err() != nil {
		return false, nil
	}
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe(ctx) }()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			// Another Magpie can finish starting between the health check
			// and Listen. Follow it just as on a normal external startup.
			if ctx.Err() == nil && PortConflict(err) && gateway.Running() {
				return existingGateway(start)
			}
			return false, err
		case <-ticker.C:
			if server.Addr() != "" {
				ready(server)
				return false, <-done
			}
		}
	}
}
