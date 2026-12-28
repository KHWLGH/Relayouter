package backend

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/pluginrt"
	"github.com/yetone/magpie/internal/settings"
)

// A desktop pause made in Magpie survives restarts. Only a manual start
// may override it here, without rewriting the upstream list of agents.
func AutoStartAllowed() bool {
	_, err := os.Stat(filepath.Join(settings.Dir(), "gateway-paused.json"))
	return errors.Is(err, os.ErrNotExist)
}

// Serve only owns the listener it starts. Never send a stop or handover
// request to another desktop or a gateway running as a service.
func Serve(ctx context.Context, start bool, ready func(*gateway.Server)) (external bool, err error) {
	if gateway.Running() {
		return true, nil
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
			return false, err
		case <-ticker.C:
			if server.Addr() != "" {
				ready(server)
				return false, <-done
			}
		}
	}
}
