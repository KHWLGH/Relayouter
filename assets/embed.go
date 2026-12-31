package assets

import (
	_ "embed"
)

//go:embed relayouter.png
var Icon []byte

//go:embed relayouter.ico
var WindowsIcon []byte

//go:embed overhead.png
var Overhead []byte

//go:embed inter.ttf
var Inter []byte

//go:embed dmmono.ttf
var Mono []byte

//go:embed Relayouter.tokens.json
var Tokens []byte

//go:embed releases.md
var Releases string
