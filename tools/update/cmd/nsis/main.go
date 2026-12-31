// Command nsis locates the compiler used by the pinned MyGo release.
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/egoist/mygo/internal/download"
	"github.com/egoist/mygo/internal/nsis"
)

func main() {
	dir := nsis.Dir()
	if dir == "" {
		log.Fatal("cannot find the MyGo cache, install makensis on PATH")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	compiler, err := nsis.Download(ctx, dir, func(url string) download.File {
		return download.File{URL: url}
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(compiler)
}
