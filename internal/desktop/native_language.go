package desktop

import (
	"embed"
	"io/fs"

	mygoi18n "github.com/egoist/mygo/i18n"
	_ "github.com/egoist/mygo/locales/ja"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	_ "github.com/egoist/mygo/locales/zh-Hant"
)

// MyGo ships English and the three imported language packs. Only the
// German and Korean strings need app overrides in the mygo namespace.
// The empty English source lets the original English controls show through.
//
//go:embed locales/*.json
var nativeFiles embed.FS

func init() {
	mygoi18n.Register(nativeCatalog())
}

func nativeCatalog() *mygoi18n.Catalog {
	root, err := fs.Sub(nativeFiles, "locales")
	if err != nil {
		panic(err)
	}
	catalog, err := mygoi18n.NewCatalog(root, "en")
	if err != nil {
		panic(err)
	}
	return catalog
}
