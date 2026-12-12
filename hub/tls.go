package main

import (
	"crypto/tls"
	"errors"
	"net"
	"strconv"
	"strings"

	"golang.org/x/crypto/acme/autocert"
	"golang.org/x/net/idna"
)

// Only an explicit, single DNS name may request certificates. TLS-ALPN-01
// requires the public 443 endpoint itself; proxies terminate TLS separately.
func automaticTLS(domain, cache, listen string, accept bool) (*tls.Config, error) {
	_, port, err := net.SplitHostPort(listen)
	if err != nil || port != "443" || !accept || cache == "" {
		return nil, errors.New("自动证书需要监听 443、指定 -cert-dir 并同意 -accept-tos")
	}
	name, err := idna.Lookup.ToASCII(domain)
	if err != nil || name != domain || !strings.Contains(name, ".") || strings.HasPrefix(name, ".") || strings.Contains(name, "..") || strings.HasSuffix(name, ".") || net.ParseIP(name) != nil || strings.ContainsAny(name, "*:/ ") {
		return nil, errors.New("需要一个有效的 ASCII 域名")
	}
	manager := &autocert.Manager{Prompt: autocert.AcceptTOS, Cache: autocert.DirCache(cache), HostPolicy: autocert.HostWhitelist(name)}
	cfg := manager.TLSConfig()
	cfg.MinVersion = tls.VersionTLS12
	return cfg, nil
}

// Render routes HTTPS and WSS from its TLS edge to a private HTTP listener.
// This mode is opt-in; PORT alone must never relax the normal TLS requirement.
func renderAddress(on, service, port string) (string, error) {
	n, err := strconv.ParseUint(port, 10, 16)
	if on != "true" || service != "web" || err != nil || n == 0 || strconv.FormatUint(n, 10) != port {
		return "", errors.New("-render 仅用于设置了有效 PORT 的 Render Web Service")
	}
	return net.JoinHostPort("0.0.0.0", port), nil
}
