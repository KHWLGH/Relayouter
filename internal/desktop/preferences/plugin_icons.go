package preferences

import (
	"os"
	"strings"

	"github.com/yetone/magpie/internal/iconproxy"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

// Resolve author-supplied pictures while loading, never from a row's draw
// callback. Only bundled names and verified content-addressed files reach
// the renderer. In release builds MarketIcon can read its HTTPS cache even
// when the proxy is disabled. Unpatched development builds must not use
// Magpie's default proxy merely because someone opened a catalog.
func pluginIcon(candidates ...string) string {
	for _, candidate := range candidates {
		s := strings.TrimSpace(candidate)
		if s == "" || s == "generic" || len(s) > 2*provider.MaxIcon {
			continue
		}
		if provider.MarketPicture(s) {
			switch {
			case strings.HasPrefix(s, "https://"):
				if target := iconproxy.URL(s); target != "" {
					proxy := os.Getenv("RELAYOUTER_ICON_PROXY")
					if proxy == "" || proxy == "off" || !strings.HasPrefix(target, proxy+"?url=") {
						continue
					}
				}
			case strings.HasPrefix(s, "data:image/"):
			default:
				continue
			}
			s = provider.MarketIcon(s)
		}
		if s != "" && len(magpieapi.Icon(s)) != 0 {
			return s
		}
	}
	return ""
}

func installedPluginIcon(spec string) string {
	return pluginIcon(plugin.InstalledIcon(spec), plugin.Icon(spec, ""))
}
