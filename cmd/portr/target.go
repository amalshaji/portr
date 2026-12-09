package main

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// parseLocalTarget reads the positional target of the one-off http and tcp
// commands. It accepts a bare port ("8000") or a host:port pair
// ("192.168.1.50:8000", "[::1]:8000"), with the port required to be in the
// 1-65535 range. An empty host means the tunnel's default, which
// Tunnel.SetDefaults resolves to localhost.
func parseLocalTarget(arg string) (string, int, error) {
	host, portStr, err := net.SplitHostPort(arg)
	switch {
	case err != nil:
		// No host part: treat the whole argument as a bare port.
		host, portStr = "", arg
	case host == "":
		return "", 0, errInvalidTarget
	}

	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "", 0, errInvalidTarget
	}
	return host, port, nil
}

var errInvalidTarget = errors.New("please specify a port (1-65535) or a host:port target (use [addr]:port for IPv6)")

// parseHTTPTarget reads the positional target of the http command. Besides
// the forms parseLocalTarget accepts, it takes an http:// or https:// URL
// with an optional port, defaulting to 80 or 443. The returned scheme is
// empty for the port and host:port forms.
func parseHTTPTarget(arg string) (string, string, int, error) {
	if !strings.Contains(arg, "://") {
		host, port, err := parseLocalTarget(arg)
		if err != nil {
			return "", "", 0, errInvalidHTTPTarget
		}
		return "", host, port, nil
	}

	u, err := url.Parse(arg)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", "", 0, errInvalidHTTPTarget
	}

	port := 80
	if u.Scheme == "https" {
		port = 443
	}
	if u.Port() != "" {
		port, err = strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return "", "", 0, errInvalidHTTPTarget
		}
	}
	return u.Scheme, u.Hostname(), port, nil
}

var errInvalidHTTPTarget = errors.New("please specify a port (1-65535), a host:port target (use [addr]:port for IPv6), or an http(s)://host[:port] URL")
