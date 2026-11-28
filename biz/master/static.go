package master

import (
	"io/fs"
	"net/http"
	"strings"

	"github.com/gin-contrib/static"
	"github.com/gin-gonic/gin"
)

type embedFileSystem struct {
	http.FileSystem
}

func (e embedFileSystem) Exists(prefix string, path string) bool {
	file, err := e.Open(path)
	if err != nil {
		return false
	}
	_ = file.Close()
	return true
}
func EmbedFolder(fsEmbed fs.FS, targetPath string) static.ServeFileSystem {
	fsys, err := fs.Sub(fsEmbed, targetPath)
	if err != nil {
		panic(err)
	}
	return embedFileSystem{
		FileSystem: http.FS(fsys),
	}
}

func HandleStaticFile(f fs.FS, router *gin.Engine) {
	root := EmbedFolder(f, "out")
	staticServer := static.Serve("/", root)
	router.Use(func(c *gin.Context) {
		if c.Request.Method == http.MethodGet && c.FullPath() == "" && !isAPIPath(c.Request.URL.Path) {
			staticServer(c)
		}
	})
	router.NoRoute(func(c *gin.Context) {
		path := c.Request.URL.Path
		if c.Request.Method != http.MethodGet || isAPIPath(path) ||
			strings.HasPrefix(path, "/assets/") || strings.ContainsRune(path, '.') {
			c.String(http.StatusNotFound, "404 page not found")
			return
		}
		c.Request.URL.Path = "/"
		staticServer(c)
	})
}

func isAPIPath(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/")
}
