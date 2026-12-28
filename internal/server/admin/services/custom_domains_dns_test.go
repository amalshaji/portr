package services

import (
	"context"
	"net"
	"strings"
	"testing"

	"github.com/amalshaji/portr/internal/server/admin/models"
	"golang.org/x/net/dns/dnsmessage"
)

// TestCustomDomains_RealLookup sends the lookups to a DNS server in the test.
func TestCustomDomains_RealLookup(t *testing.T) {
	d := newCustomDomainTest(t, true)
	domains := map[string]*models.CustomDomain{}
	for _, name := range []string{"direct", "onward", "noaddress", "address", "missing", "broken"} {
		domains[name] = d.add(0, name+".customer.com")
	}
	target := func(name string) string { return d.Target(domains[name]) + "." }

	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	go func() {
		buffer := make([]byte, 1500)
		for {
			n, from, err := conn.ReadFrom(buffer)
			if err != nil {
				return
			}
			var message dnsmessage.Message
			if message.Unpack(buffer[:n]) != nil || len(message.Questions) != 1 {
				continue
			}
			question := message.Questions[0]
			message.Response, message.RecursionAvailable, message.Additionals = true, true, nil
			answer := func(name string, body dnsmessage.ResourceBody, recordType dnsmessage.Type) {
				message.Answers = append(message.Answers, dnsmessage.Resource{
					Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(name), Type: recordType, Class: question.Class},
					Body:   body,
				})
			}
			cname := func(name, to string) {
				answer(name, &dnsmessage.CNAMEResource{CNAME: dnsmessage.MustNewName(to)}, dnsmessage.TypeCNAME)
			}
			address := func(name string) {
				if question.Type == dnsmessage.TypeA {
					answer(name, &dnsmessage.AResource{A: [4]byte{127, 0, 0, 1}}, dnsmessage.TypeA)
				}
			}
			asked := question.Name.String()
			switch name, _, _ := strings.Cut(asked, "."); name {
			case "direct":
				cname(asked, target(name))
				address(target(name))
			case "onward":
				cname(asked, target(name))
				cname(target(name), "region.portr.space.")
				address("region.portr.space.")
			case "noaddress":
				cname(asked, target(name))
			case "address":
				address(asked)
			case "broken":
				message.RCode = dnsmessage.RCodeServerFailure
			default:
				message.RCode = dnsmessage.RCodeNameError
			}
			if reply, err := message.Pack(); err == nil {
				_, _ = conn.WriteTo(reply, from)
			}
		}
	}()

	d.lookupCNAME = (&net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp", conn.LocalAddr().String())
	}}).LookupCNAME
	for name, want := range map[string]error{
		"direct":    nil,
		"onward":    nil,
		"noaddress": nil,
		"address":   ErrCNAMEMissing,
		"missing":   ErrCNAMEMissing,
		"broken":    ErrDNSUnavailable,
	} {
		t.Run(name, func(t *testing.T) {
			d.t = t
			d.verify(0, domains[name], want)
		})
	}
}
