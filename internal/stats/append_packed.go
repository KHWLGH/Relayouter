//go:build packedassets

package stats

import "github.com/yetone/magpie/internal/usage"

func init() {
	clearKey = usage.RelayouterClearKey
	logPosition = usage.RelayouterLogPosition
	gatewayTail = usage.RelayouterGatewayTail
}
