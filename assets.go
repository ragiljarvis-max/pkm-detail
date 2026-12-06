package main

import (
	"embed"
	"io/fs"
)

//go:embed all:web
var webFS embed.FS

func webSub() fs.FS {
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		return webFS
	}
	return sub
}
