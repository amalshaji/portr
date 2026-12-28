package services

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/miekg/dns"
)

var errNoNameServer = errors.New("no DNS server is configured")

// cnameLookup returns the name that a CNAME record points to, or nothing when
// there is no such record. net.LookupCNAME cannot do this: it follows the
// record and answers with a name further on.
type cnameLookup struct {
	// servers returns the addresses of the DNS servers to ask.
	servers func() ([]string, error)
}

func systemNameServers() ([]string, error) {
	config, err := dns.ClientConfigFromFile("/etc/resolv.conf")
	if err != nil {
		return nil, err
	}
	servers := make([]string, 0, len(config.Servers))
	for _, server := range config.Servers {
		servers = append(servers, net.JoinHostPort(server, config.Port))
	}
	return servers, nil
}

func (l cnameLookup) lookup(ctx context.Context, name string) (string, error) {
	servers, err := l.servers()
	if err != nil {
		return "", err
	}
	question := new(dns.Msg).SetQuestion(dns.Fqdn(name), dns.TypeCNAME)
	err = errNoNameServer
	for _, server := range servers {
		var answer *dns.Msg
		answer, _, err = new(dns.Client).ExchangeContext(ctx, question, server)
		if err != nil {
			continue
		}
		if answer.Rcode != dns.RcodeSuccess && answer.Rcode != dns.RcodeNameError {
			err = fmt.Errorf("%s answered %s", server, dns.RcodeToString[answer.Rcode])
			continue
		}
		for _, record := range answer.Answer {
			if cname, ok := record.(*dns.CNAME); ok && strings.EqualFold(cname.Hdr.Name, dns.Fqdn(name)) {
				return cname.Target, nil
			}
		}
		return "", nil
	}
	return "", err
}
