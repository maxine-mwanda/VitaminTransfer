package api

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// staticHandler serves the built Hugo site and falls back to its 404.html with a real 404 status.
func staticHandler(dir string) http.Handler {
	fs := http.Dir(dir)
	files := http.FileServer(fs)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := path.Clean("/" + r.URL.Path)
		full := filepath.Join(dir, filepath.FromSlash(p))
		st, err := os.Stat(full)
		if err == nil && st.IsDir() {
			_, err = os.Stat(filepath.Join(full, "index.html"))
		}
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			if b, e := os.ReadFile(filepath.Join(dir, "404.html")); e == nil {
				_, _ = w.Write(b)
			} else {
				_, _ = w.Write([]byte("Page not found"))
			}
			return
		}
		switch {
		case strings.HasPrefix(p, "/css/"), strings.HasPrefix(p, "/js/"):
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		case strings.HasPrefix(p, "/img/"):
			w.Header().Set("Cache-Control", "public, max-age=604800")
		default:
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}
