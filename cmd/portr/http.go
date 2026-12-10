package main

import (
	"net"
	"strconv"
	"strings"

	config "github.com/amalshaji/portr/internal/clientconfig"
	"github.com/amalshaji/portr/internal/constants"
	"github.com/urfave/cli/v2"
)

func httpCmd() *cli.Command {
	return &cli.Command{
		Name:      "http",
		Usage:     "Expose http/ws port",
		ArgsUsage: "<port | host:port | http(s)://host[:port]>",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "subdomain",
				Aliases: []string{"s"},
				Usage:   "Subdomain to tunnel to",
			},
			&cli.StringFlag{
				Name:  "host-header",
				Usage: "Host header to send to the local server ('rewrite' to use the local address)",
			},
			basicAuthFlag(),
		},
		Action: func(c *cli.Context) error {
			tunnel, err := httpTunnelFromContext(c)
			if err != nil {
				return err
			}

			return startTunnels(c, tunnel)
		},
	}
}

func httpTunnelFromContext(c *cli.Context) (*config.Tunnel, error) {
	scheme, host, port, err := parseHTTPTarget(c.Args().First())
	if err != nil {
		return nil, err
	}

	// A URL target names the site, so vhost-based servers get its name by
	// default; port and host:port targets keep passing the public host.
	hostHeader := c.String("host-header")
	if hostHeader == "" && scheme != "" {
		hostHeader = urlHostHeader(scheme, host, port)
	}

	return &config.Tunnel{
		Host:       host,
		Port:       port,
		Scheme:     scheme,
		Subdomain:  httpSubdomainFromContext(c),
		Type:       constants.Http,
		HostHeader: hostHeader,
		BasicAuth:  c.String("basic-auth"),
	}, nil
}

// urlHostHeader returns the Host a client would send for the URL target,
// which omits the port when it is the scheme's default.
func urlHostHeader(scheme, host string, port int) string {
	hostPort := net.JoinHostPort(host, strconv.Itoa(port))
	if (scheme == "http" && port == 80) || (scheme == "https" && port == 443) {
		// Strip only the port so IPv6 hosts keep their brackets.
		return strings.TrimSuffix(hostPort, ":"+strconv.Itoa(port))
	}
	return hostPort
}

func httpSubdomainFromContext(c *cli.Context) string {
	if subdomain := c.String("subdomain"); subdomain != "" {
		return subdomain
	}

	args := c.Args().Slice()
	for i, arg := range args {
		switch {
		case arg == "-s" || arg == "--subdomain":
			if i+1 < len(args) {
				return args[i+1]
			}
		case strings.HasPrefix(arg, "-s="):
			return strings.TrimPrefix(arg, "-s=")
		case strings.HasPrefix(arg, "--subdomain="):
			return strings.TrimPrefix(arg, "--subdomain=")
		}
	}

	return ""
}
