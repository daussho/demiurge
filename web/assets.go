package web

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed all:dist
var assets embed.FS

func Handler() http.Handler {
	dist, _ := fs.Sub(assets, "dist/app")
	if _, err := fs.Stat(dist, "index.html"); err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "UI bundle is missing; build the Vite app before building Demiurge", http.StatusServiceUnavailable)
		})
	}
	return http.FileServer(http.FS(dist))
}
