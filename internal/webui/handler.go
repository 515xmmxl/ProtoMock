package webui

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// Handler 提供内嵌管理台静态资源，并对前端路由回退到 index.html。
func Handler() http.Handler {
	files := assetFS()
	fileServer := http.FileServer(http.FS(files))
	index, _ := fs.ReadFile(files, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if clean == "" || clean == "." {
			clean = "index.html"
		}
		if _, err := fs.Stat(files, clean); err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.WriteHeader(http.StatusOK)
			if r.Method == http.MethodGet {
				_, _ = w.Write(index)
			}
			return
		}
		if clean == "index.html" || strings.HasSuffix(clean, ".html") {
			w.Header().Set("Cache-Control", "no-cache")
		} else if strings.HasPrefix(clean, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		fileServer.ServeHTTP(w, r)
	})
}
