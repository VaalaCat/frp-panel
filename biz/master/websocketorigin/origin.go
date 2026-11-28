package websocketorigin

import (
	"net/http"
	"net/url"
	"strings"
)

// AllowsSameHostOrMissing preserves non-browser clients without an Origin header
// while rejecting browser requests whose Origin host differs from the request host.
func AllowsSameHostOrMissing(request *http.Request) bool {
	origin := request.Header.Get("Origin")
	if origin == "" {
		return true
	}

	parsedOrigin, err := url.Parse(origin)
	if err != nil || parsedOrigin.Host == "" {
		return false
	}
	return strings.EqualFold(parsedOrigin.Host, request.Host)
}
