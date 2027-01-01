package mdns

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/miekg/dns"
)

var (
	attic = Service{Type: "_lumilio._tcp", Name: "attic nas", ID: "0a1b2c3d", Port: 6680}
	home  = []netip.Addr{netip.MustParseAddr("192.168.1.5")}
)

func ask(name string, t uint16) *dns.Msg {
	m := new(dns.Msg)
	m.Id = 7
	m.Question = []dns.Question{{Name: name, Qtype: t, Qclass: dns.ClassINET}}
	return m
}

// lines are the records as text, one a line with single spaces.
func lines(rrs []dns.RR) string {
	var out []string
	for _, rr := range rrs {
		out = append(out, strings.Join(strings.Fields(rr.String()), " "))
	}
	return strings.Join(out, "\n")
}

const (
	instance = "attic-nas-0a1b2c3d._lumilio._tcp.local."
	ptrLine  = "_lumilio._tcp.local. 120 IN PTR " + instance
	// Class 32769 is IN with the cache-flush bit.
	srvLine = instance + " 120 CLASS32769 SRV 0 0 6680 lumilio-0a1b2c3d.local."
	txtLine = instance + ` 120 CLASS32769 TXT "name=attic nas"`
	aLine   = "lumilio-0a1b2c3d.local. 120 CLASS32769 A 192.168.1.5"
	// Nothing but an IPv4 address: no one waits for an IPv6 one.
	onlyA = "lumilio-0a1b2c3d.local. 120 CLASS32769 NSEC lumilio-0a1b2c3d.local. A"
)

func TestReply(t *testing.T) {
	for name, c := range map[string]struct {
		q             *dns.Msg
		answer, extra string
	}{
		"browse":             {ask("_lumilio._tcp.local.", dns.TypePTR), ptrLine, srvLine + "\n" + txtLine + "\n" + aLine + "\n" + onlyA},
		"browse in capitals": {ask("_LUMILIO._TCP.local.", dns.TypePTR), ptrLine, srvLine + "\n" + txtLine + "\n" + aLine + "\n" + onlyA},
		"types":              {ask("_services._dns-sd._udp.local.", dns.TypePTR), "_services._dns-sd._udp.local. 120 IN PTR _lumilio._tcp.local.", ""},
		"resolve":            {ask(instance, dns.TypeSRV), srvLine, aLine + "\n" + onlyA},
		"everything":         {ask(instance, dns.TypeANY), srvLine + "\n" + txtLine, aLine + "\n" + onlyA},
		"text":               {ask(instance, dns.TypeTXT), txtLine, ""},
		"address":            {ask("lumilio-0a1b2c3d.local.", dns.TypeA), aLine, onlyA},
		"IPv6 address":       {ask("lumilio-0a1b2c3d.local.", dns.TypeAAAA), onlyA, ""},
		"no such record":     {ask(instance, dns.TypeA), instance + " 120 CLASS32769 NSEC " + instance + " TXT SRV", ""},
	} {
		m := attic.reply(c.q, home, false)
		if m == nil {
			t.Errorf("%s: no answer", name)
			continue
		}
		if lines(m.Answer) != c.answer || lines(m.Extra) != c.extra || m.Id != 0 || len(m.Question) != 0 || !m.Response || !m.Authoritative {
			t.Errorf("%s:\n%s\nextra\n%s", name, lines(m.Answer), lines(m.Extra))
		}
	}
}

func TestReplyToNothingOfOurs(t *testing.T) {
	another := ask("_lumilio._tcp.local.", dns.TypePTR)
	another.Response = true
	heard := ask("_lumilio._tcp.local.", dns.TypePTR)
	heard.Answer = []dns.RR{attic.ptr()}
	knowsTypes := ask(metaQuery, dns.TypePTR)
	knowsTypes.Answer = attic.reply(ask(metaQuery, dns.TypePTR), home, false).Answer
	for name, q := range map[string]*dns.Msg{
		"another service": ask("_http._tcp.local.", dns.TypePTR), "no such type": ask("_lumilio._tcp.local.", dns.TypeSRV),
		"an answer": another, "known already": heard, "a known type": knowsTypes, "no question": {},
	} {
		if m := attic.reply(q, home, false); m != nil {
			t.Errorf("%s: answered %v", name, m)
		}
	}
	// What the one who asks is about to forget is said again.
	heard.Answer[0].Header().Ttl = ttl/2 - 1
	if attic.reply(heard, home, false) == nil {
		t.Error("an answer about to expire was taken for known")
	}
}

// A plain DNS client gets its question and its id back, and records it reads.
func TestReplyToALegacyClient(t *testing.T) {
	m := attic.reply(ask(instance, dns.TypeSRV), home, true)
	if m == nil || m.Id != 7 || len(m.Question) != 1 {
		t.Fatalf("answer = %v", m)
	}
	if got, want := lines(m.Answer), instance+" 10 IN SRV 0 0 6680 lumilio-0a1b2c3d.local."; got != want {
		t.Errorf("answer = %s", got)
	}
	if got, want := lines(m.Extra), "lumilio-0a1b2c3d.local. 10 IN A 192.168.1.5\nlumilio-0a1b2c3d.local. 10 IN NSEC lumilio-0a1b2c3d.local. A"; got != want {
		t.Errorf("extra = %s", got)
	}
	// Its questions go back in the answer: it may ask one.
	many := ask(instance, dns.TypeSRV)
	many.Question = append(many.Question, many.Question[0])
	if m := attic.reply(many, home, true); m != nil {
		t.Errorf("two questions got %v", m)
	}
}

func TestInstanceNames(t *testing.T) {
	for name, want := range map[string]string{
		"nas": "nas-0a1b2c3d", "家里.nas": "nas-0a1b2c3d", "": "0a1b2c3d", "---": "0a1b2c3d",
		strings.Repeat("n", 80): strings.Repeat("n", 54) + "-0a1b2c3d",
	} {
		s := attic
		s.Name = name
		if got := strings.TrimSuffix(s.instance(), "._lumilio._tcp.local."); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
		if _, err := s.announcement(home, false).Pack(); err != nil {
			t.Errorf("%q does not pack: %v", name, err)
		}
	}
}
