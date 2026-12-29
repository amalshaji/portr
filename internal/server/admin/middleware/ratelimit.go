package middleware

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/amalshaji/portr/internal/server/admin/ratelimit"
	"github.com/gofiber/fiber/v2"
)

// RequestLimit limits how often one person, and one network, can do something.
type RequestLimit struct {
	header     string
	perPerson  *ratelimit.Limiter
	perNetwork *ratelimit.Limiter
}

func NewRequestLimit(header string, perPerson, perNetwork ratelimit.Rule) *RequestLimit {
	return &RequestLimit{
		header:     header,
		perPerson:  ratelimit.New(perPerson),
		perNetwork: ratelimit.New(perNetwork),
	}
}

// AllowNetwork counts the request against the network it comes from.
func (l *RequestLimit) AllowNetwork(c *fiber.Ctx) (time.Duration, bool) {
	return l.perNetwork.Take(ClientNetwork(c, l.header))
}

// AllowPerson counts the request against a team member.
func (l *RequestLimit) AllowPerson(teamUserID uint) (time.Duration, bool) {
	return l.perPerson.Take(strconv.FormatUint(uint64(teamUserID), 10))
}

// TooManyRequests sets the status and Retry-After header, and returns the
// message to show.
func TooManyRequests(c *fiber.Ctx, wait time.Duration) string {
	seconds := max(int(math.Ceil(wait.Seconds())), 1)
	c.Set(fiber.HeaderRetryAfter, strconv.Itoa(seconds))
	c.Status(fiber.StatusTooManyRequests)

	amount, unit := seconds, "second"
	if seconds > 60 {
		amount, unit = int(math.Ceil(float64(seconds)/60)), "minute"
	}
	if amount != 1 {
		unit += "s"
	}
	return fmt.Sprintf("Too many attempts. Try again in %d %s.", amount, unit)
}
