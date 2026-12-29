//go:build e2e

package desktop

import (
	"os"

	_ "github.com/egoist/mygo/plugins/automation"
)

func init() {
	// The plugin already owns the socket. Index workers run this same
	// executable and must not try to listen at the parent's address.
	backgroundAutomation = os.Getenv("MYGO_AUTOMATION") != ""
	os.Unsetenv("MYGO_AUTOMATION")
}
