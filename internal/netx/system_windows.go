package netx

import (
	"net/url"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// systemProxy 读取 Windows “设置 → 网络 → 代理” 里的手动代理。
func systemProxy() *url.URL {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	if on, _, err := k.GetIntegerValue("ProxyEnable"); err != nil || on == 0 {
		return nil
	}
	s, _, err := k.GetStringValue("ProxyServer")
	if err != nil || s == "" {
		return nil
	}
	if strings.Contains(s, "=") {
		m := map[string]string{}
		for _, part := range strings.Split(s, ";") {
			if a, b, ok := strings.Cut(part, "="); ok {
				m[a] = b
			}
		}
		switch {
		case m["https"] != "":
			s = m["https"]
		case m["http"] != "":
			s = m["http"]
		case m["socks"] != "":
			s = "socks5://" + m["socks"]
		default:
			return nil
		}
	}
	u, err := parseProxy(s)
	if err != nil {
		return nil
	}
	return u
}
