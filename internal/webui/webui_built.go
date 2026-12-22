//go:build webui

package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var assets embed.FS

const Built = true

func assetFS() fs.FS {
	sub, err := fs.Sub(assets, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
