//go:build !webui

package webui

import (
	"embed"
	"io/fs"
)

//go:embed placeholder/index.html
var assets embed.FS

const Built = false

func assetFS() fs.FS {
	sub, err := fs.Sub(assets, "placeholder")
	if err != nil {
		panic(err)
	}
	return sub
}
