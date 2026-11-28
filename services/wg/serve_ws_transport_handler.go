//go:build !windows
// +build !windows

package wg

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func newWSTransportGinHandler(
	handle func(http.ResponseWriter, *http.Request) error,
	report func(error),
) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := handle(c.Writer, c.Request); err != nil && report != nil {
			report(err)
		}
	}
}
