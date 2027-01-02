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

// Generated from the shipping dependency graph by build.ps1. Keep a copy
// for package tests and MyGo's in-memory UI previews.
//
//go:embed licenses.gz
var Licenses []byte
