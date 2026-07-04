package main

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static/*
var demoStaticFiles embed.FS

func demoStaticHandler() http.Handler {
	sub, err := fs.Sub(demoStaticFiles, "static")
	if err != nil {
		panic(err)
	}
	return http.FileServer(http.FS(sub))
}
