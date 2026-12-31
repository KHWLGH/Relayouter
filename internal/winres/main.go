// Command winres prepares the icon and version resource for build.ps1.
package main

import (
	"bytes"
	"log"
	"os"
	"runtime"
	"strings"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
	"github.com/yetone/magpie/relayouter/assets"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: winres version output.syso")
	}
	label, path := os.Args[1], os.Args[2]
	icon, err := winres.LoadICO(bytes.NewReader(assets.WindowsIcon))
	if err != nil {
		log.Fatal(err)
	}
	var resources winres.ResourceSet
	if err := resources.SetIcon(winres.ID(1), icon); err != nil {
		log.Fatal(err)
	}
	// Retain the existing name-based MyGo login item and instance lock.
	var info version.Info
	info.Flags.Prerelease = strings.Contains(label, "-")
	info.SetProductVersion(label)
	info.SetFileVersion(strings.Replace(label, "-preview.", ".", 1))
	info.Set(version.LangNeutral, version.ProductName, "Relayouter")
	info.Set(version.LangNeutral, version.FileDescription, "Relayouter")
	info.Set(version.LangNeutral, version.OriginalFilename, "Relayouter.exe")
	resources.SetVersionInfo(info)
	var object bytes.Buffer
	if err := resources.WriteObject(&object, winres.Arch(runtime.GOARCH)); err != nil {
		log.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		log.Fatal(err)
	}
	_, err = object.WriteTo(f)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
		log.Fatal(err)
	}
}
