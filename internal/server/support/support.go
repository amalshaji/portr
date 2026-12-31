// Package support says how the people of a hosted server can be reached about
// things that do not belong in a public issue, such as payments.
package support

import (
	"os"
	"strings"
)

// Email is empty until the server has a support address.
func Email() string {
	return strings.TrimSpace(os.Getenv("PORTR_SUPPORT_EMAIL"))
}

// Contact starts a sentence that sends someone to support.
func Contact() string {
	if email := Email(); email != "" {
		return "Write to " + email
	}
	return "Contact support"
}
