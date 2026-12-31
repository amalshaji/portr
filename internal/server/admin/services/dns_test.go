package services

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
)

// startDNSServer answers a few names under customer.com and returns its address.
func startDNSServer(t *testing.T) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &dns.Server{PacketConn: conn, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, question *dns.Msg) {
		answer := new(dns.Msg).SetReply(question)
		asked := question.Question[0].Name
		add := func(record string) {
			parsed, err := dns.NewRR(record)
			if err != nil {
				t.Error(err)
				return
			}
			answer.Answer = append(answer.Answer, parsed)
		}
		switch name, _, _ := strings.Cut(asked, "."); name {
		case "direct":
			add(asked + " 60 IN CNAME target.portr.space.")
		case "chain":
			add("other.customer.com. 60 IN CNAME target.portr.space.")
			add(asked + " 60 IN CNAME other.customer.com.")
		case "address":
			add(asked + " 60 IN A 127.0.0.1")
		case "empty":
		case "broken":
			answer.Rcode = dns.RcodeServerFailure
		default:
			answer.Rcode = dns.RcodeNameError
		}
		_ = w.WriteMsg(answer)
	})}
	started := make(chan struct{})
	server.NotifyStartedFunc = func() { close(started) }
	go func() { _ = server.ActivateAndServe() }()
	<-started
	t.Cleanup(func() { _ = server.Shutdown() })
	return conn.LocalAddr().String()
}

func TestCNAMELookup(t *testing.T) {
	address := startDNSServer(t)
	lookup := func(name string, servers ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return cnameLookup{servers: func() ([]string, error) { return servers, nil }}.lookup(ctx, name)
	}
	for name, want := range map[string]string{
		"direct":  "target.portr.space.",
		"chain":   "other.customer.com.",
		"address": "",
		"empty":   "",
		"missing": "",
	} {
		if got, err := lookup(name+".customer.com", address); err != nil || got != want {
			t.Errorf("%s: %q, %v, want %q", name, got, err, want)
		}
	}
	if _, err := lookup("broken.customer.com", address); err == nil {
		t.Error("a failing server counted as an answer")
	}
	if _, err := lookup("direct.customer.com"); err == nil {
		t.Error("no server counted as an answer")
	}
	// The second server is asked when the first does not answer.
	if got, err := lookup("direct.customer.com", "127.0.0.1:1", address); err != nil || got == "" {
		t.Errorf("second server: %q, %v", got, err)
	}
}
