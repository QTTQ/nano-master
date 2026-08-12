package main

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static/*
var staticFS embed.FS

// staticHandler 返回嵌入的静态文件 HTTP 处理器
func staticHandler() http.Handler {
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic("静态文件嵌入失败: " + err.Error())
	}
	return http.FileServer(http.FS(sub))
}