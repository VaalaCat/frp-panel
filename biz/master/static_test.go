package master

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestHandleStaticFile(t *testing.T) {
	const indexHTML = "<!doctype html><title>SPA</title>"
	files := fstest.MapFS{
		"out/index.html":    {Data: []byte(indexHTML)},
		"out/assets/app.js": {Data: []byte("window.app = true")},
	}
	router := gin.New()
	HandleStaticFile(files, router)
	router.GET("/api/v2/test", func(c *gin.Context) { c.String(http.StatusOK, "api") })
	router.GET("/api/v2/agent/test/pty", func(c *gin.Context) { c.String(http.StatusServiceUnavailable, "agent offline") })
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/", indexHTML, 200},
		{"GET", "/settings/appearance", indexHTML, 200},
		{"GET", "/settings/appearance/", indexHTML, 200},
		{"GET", "/agent?id=example", indexHTML, 200},
		{"GET", "/assets/app.js", "window.app = true", 200},
		{"GET", "/api/v2/test", "api", 200},
		{"GET", "/api/v2/agent/test/pty", "agent offline", 503},
		{"GET", "/api", "404 page not found", 404},
		{"GET", "/api/v2/missing", "404 page not found", 404},
		{"GET", "/missing.js", "404 page not found", 404},
		{"GET", "/missing.css", "404 page not found", 404},
		{"GET", "/assets/missing", "404 page not found", 404},
		{"POST", "/", "404 page not found", 404},
		{"POST", "/index.html", "404 page not found", 404},
		{"POST", "/assets/app.js", "404 page not found", 404},
		{"POST", "/settings/appearance", "404 page not found", 404},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			require.Equal(t, tc.status, rec.Code)
			require.Equal(t, tc.body, rec.Body.String())
		})
	}
}
