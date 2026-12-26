package httpapi

import (
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/gin-gonic/gin"

	"invoice-studio/api/internal/webui"
)

// mountWeb serves the single-page app. Unknown non-API paths fall back to
// index.html so client-side routes work on reload.
func mountWeb(r *gin.Engine, webDir string) {
	files := webui.FS()
	if webDir != "" {
		files = os.DirFS(webDir)
	}
	fileServer := http.FileServer(http.FS(files))

	r.NoRoute(func(c *gin.Context) {
		p := c.Request.URL.Path
		if strings.HasPrefix(p, "/api/") {
			c.JSON(http.StatusNotFound, gin.H{"title": "Not Found", "status": 404, "detail": "no such endpoint"})
			return
		}
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			c.Status(http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(p), "/")
		if name != "" {
			if st, err := fs.Stat(files, name); err == nil && !st.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					c.Header("Cache-Control", "public, max-age=31536000, immutable")
				}
				fileServer.ServeHTTP(c.Writer, c.Request)
				return
			}
		}
		index, err := fs.ReadFile(files, "index.html")
		if err != nil {
			c.String(http.StatusOK, "Invoice Studio API is running. The web app is not built yet: run `pnpm --filter web build`, or use the Vite dev server.")
			return
		}
		c.Header("Cache-Control", "no-cache")
		c.Data(http.StatusOK, "text/html; charset=utf-8", index)
	})
}
