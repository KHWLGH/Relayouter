// MyGo shares its archive and delta implementation through internal/update.
module github.com/egoist/mygo/relayouter-update

go 1.27.3

require (
	github.com/egoist/mygo v0.11.1
	github.com/yetone/magpie/relayouter v0.0.0
	golang.org/x/mod v0.43.0
)

replace github.com/yetone/magpie/relayouter => ../..
