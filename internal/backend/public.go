package backend

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// PublicHandler accepts the authority advertised by a TLS-terminating proxy.
// Proxies may either preserve the public Host or rewrite it to loopback.
func (n *Notebook) PublicHandler(token, address string) (http.Handler, error) {
	return n.PublicHandlerWithWeb(token, address, nil)
}

// PublicHandlerWithWeb enables the optional browser client on the notebook origin.
func (n *Notebook) PublicHandlerWithWeb(token, address string, web http.Handler) (http.Handler, error) {
	if address == "" {
		return n.handler(token, "", web), nil
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(u.Host, "*%") {
		return nil, errors.New("public URL must be an HTTPS URL without credentials, query, fragment or wildcard")
	}
	return n.handler(token, httpsAuthority(u.Host), web), nil
}

func httpsAuthority(host string) string {
	if _, port, err := net.SplitHostPort(host); err == nil && port == "443" {
		return strings.TrimSuffix(host, ":443")
	}
	return host
}

func trustedHost(host, publicHost string) bool {
	if strings.EqualFold(httpsAuthority(host), publicHost) {
		return true
	}
	name, _, err := net.SplitHostPort(host)
	if err != nil {
		name = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	}
	return strings.EqualFold(name, "localhost") || net.ParseIP(name).IsLoopback()
}
