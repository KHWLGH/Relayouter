package core

import (
	"context"

	"github.com/yetone/magpie/internal/gateway"
)

type LocalGateway struct {
	Server *gateway.Server
	Stop   context.CancelFunc
	Done   chan struct{}
}
