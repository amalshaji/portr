package utils

import (
	_ "embed"

	"github.com/valyala/fasttemplate"
)

//go:embed error-templates/local-server-not-online.html
var LocalServerNotOnlineText string

func LocalServerNotOnline(endpoint string) string {
	return localServerError(
		"We're having trouble connecting to the local server.",
		"Please check if the local server is running and is accessible.",
	)
}

// LocalTLSError is shown when an https local target fails the TLS handshake.
func LocalTLSError() string {
	return localServerError(
		"We couldn't establish a trusted HTTPS connection to the local server.",
		"Please check that the local server speaks HTTPS and that its certificate is trusted by your system.",
	)
}

func localServerError(problem, hint string) string {
	t := fasttemplate.New(LocalServerNotOnlineText, "{{", "}}")
	return t.ExecuteString(map[string]any{"problem": problem, "hint": hint})
}

//go:embed error-templates/unregistered-subdomain.html
var UnregisteredSubdomainText string

func UnregisteredSubdomain(subdomain string) string {
	t := fasttemplate.New(UnregisteredSubdomainText, "{{", "}}")
	return t.ExecuteString(map[string]any{"subdomain": subdomain})
}

//go:embed error-templates/connection-lost.html
var ConnectionLostText string

func ConnectionLost() string {
	return ConnectionLostText
}
