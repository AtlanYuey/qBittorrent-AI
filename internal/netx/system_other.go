//go:build !windows

package netx

import (
	"net/http"
	"net/url"
)

func systemProxy() *url.URL {
	r, _ := http.NewRequest("GET", "https://example.com", nil)
	u, _ := http.ProxyFromEnvironment(r)
	return u
}
