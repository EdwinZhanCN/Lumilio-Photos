// Package mdns announces the server on the local network with multicast DNS
// (RFC 6762) and DNS-SD (RFC 6763), so that an app finds it without an address.
// It answers on the physical interfaces of this computer only: what containers,
// virtual machines and VPNs add is not the local network.
//
// The instance and host names end in an id made for one run, so no other
// announcer has them, and none is probed for first. The name to show is in the
// TXT record. IPv4 only.
package mdns

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/miekg/dns"
)

const (
	domain = "local."
	// metaQuery asks for the service types there are (RFC 6763, section 9).
	metaQuery = "_services._dns-sd._udp." + domain
	// ttl is short for every record: after a crash, which says no goodbye, the
	// server is gone from the others' lists within it.
	ttl = 120
	// legacyTTL bounds what a plain DNS client keeps (RFC 6762, section 6.7).
	legacyTTL = 10
	// cacheFlush marks a record only this announcer has (section 10.2), and in
	// a question asks for a unicast answer (section 5.4).
	cacheFlush = 1 << 15
	maxLabel   = 63
)

// Service is what is announced.
type Service struct {
	// Type is the service type, as _name._tcp.
	Type string
	// Name is what people call this computer: it is shown, and need not be
	// unique.
	Name string
	// ID is unique to this run; letters and digits.
	ID   string
	Port uint16
}

func (s Service) typeName() string { return s.Type + "." + domain }

func (s Service) instance() string {
	label := strings.Map(func(r rune) rune {
		if r == '-' || r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' {
			return r
		}
		return '-'
	}, s.Name)
	label = strings.Trim(label[:min(len(label), maxLabel-len(s.ID)-1)], "-")
	return strings.TrimPrefix(label+"-"+s.ID, "-") + "." + s.typeName()
}

func (s Service) host() string { return "lumilio-" + s.ID + "." + domain }

func header(name string, t, class uint16) dns.RR_Header {
	return dns.RR_Header{Name: name, Rrtype: t, Class: class, Ttl: ttl}
}

func (s Service) ptr() dns.RR {
	return &dns.PTR{Hdr: header(s.typeName(), dns.TypePTR, dns.ClassINET), Ptr: s.instance()}
}

func (s Service) srv() dns.RR {
	return &dns.SRV{Hdr: header(s.instance(), dns.TypeSRV, dns.ClassINET|cacheFlush), Port: s.Port, Target: s.host()}
}

func (s Service) txt() dns.RR {
	value := "name=" + s.Name
	return &dns.TXT{Hdr: header(s.instance(), dns.TypeTXT, dns.ClassINET|cacheFlush), Txt: []string{value[:min(len(value), 255)]}}
}

func (s Service) a(addrs []netip.Addr) []dns.RR {
	out := make([]dns.RR, 0, len(addrs))
	for _, addr := range addrs {
		out = append(out, &dns.A{Hdr: header(s.host(), dns.TypeA, dns.ClassINET|cacheFlush), A: addr.AsSlice()})
	}
	return out
}

// announcement is every record, as sent unasked; goodbye takes them back.
func (s Service) announcement(addrs []netip.Addr, goodbye bool) *dns.Msg {
	m := response()
	m.Answer = append([]dns.RR{s.ptr(), s.srv(), s.txt()}, s.a(addrs)...)
	if goodbye {
		setTTL(m.Answer, 0)
	}
	return m
}

// nsec says that name has records of these types and no other (RFC 6762,
// section 6.1), so that one who asks for another waits for none.
func nsec(name string, types ...uint16) dns.RR {
	return &dns.NSEC{Hdr: header(name, dns.TypeNSEC, dns.ClassINET|cacheFlush), NextDomain: name, TypeBitMap: types}
}

// reply answers q on an interface with addrs; nil when q asks for nothing of
// the service, or the one who asks has the answer already. legacy is a plain
// DNS client's question, which gets an answer it understands.
func (s Service) reply(q *dns.Msg, addrs []netip.Addr, legacy bool) *dns.Msg {
	if q.Response || q.Opcode != dns.OpcodeQuery {
		return nil
	}
	// A plain client asks one question. More would all go back in the answer,
	// far longer than they came.
	if legacy && len(q.Question) != 1 {
		return nil
	}
	m := response()
	location := append(s.a(addrs), nsec(s.host(), dns.TypeA))
	for _, question := range q.Question {
		if class := question.Qclass &^ cacheFlush; class != dns.ClassINET && class != dns.ClassANY {
			continue
		}
		t := question.Qtype
		asks := func(types ...uint16) bool { return t == dns.TypeANY || slices.Contains(types, t) }
		switch {
		case strings.EqualFold(question.Name, metaQuery) && asks(dns.TypePTR):
			add(&m.Answer, &dns.PTR{Hdr: header(metaQuery, dns.TypePTR, dns.ClassINET), Ptr: s.typeName()})
		case strings.EqualFold(question.Name, s.typeName()) && asks(dns.TypePTR):
			add(&m.Answer, s.ptr())
			add(&m.Extra, s.srv(), s.txt())
			add(&m.Extra, location...)
		case strings.EqualFold(question.Name, s.instance()):
			if asks(dns.TypeSRV) {
				add(&m.Answer, s.srv())
				add(&m.Extra, location...)
			}
			if asks(dns.TypeTXT) {
				add(&m.Answer, s.txt())
			}
			if !asks(dns.TypeSRV, dns.TypeTXT) {
				add(&m.Answer, nsec(s.instance(), dns.TypeTXT, dns.TypeSRV))
			}
		case strings.EqualFold(question.Name, s.host()):
			if asks(dns.TypeA) {
				add(&m.Answer, s.a(addrs)...)
				add(&m.Extra, nsec(s.host(), dns.TypeA))
			} else {
				add(&m.Answer, nsec(s.host(), dns.TypeA))
			}
		}
	}
	m = without(m, func(rr dns.RR) bool { return known(q.Answer, rr) })
	if m != nil && legacy {
		m.Id, m.Question = q.Id, q.Question
		for _, rr := range slices.Concat(m.Answer, m.Extra) {
			rr.Header().Class &^= cacheFlush
		}
		setTTL(m.Answer, legacyTTL)
		setTTL(m.Extra, legacyTTL)
	}
	return m
}

func add(to *[]dns.RR, rrs ...dns.RR) {
	for _, rr := range rrs {
		if !slices.ContainsFunc(*to, func(have dns.RR) bool { return dns.IsDuplicate(have, rr) }) {
			*to = append(*to, rr)
		}
	}
}

// without is m less the records drop names and the extras its answer has; nil
// when no answer is left.
func without(m *dns.Msg, drop func(dns.RR) bool) *dns.Msg {
	m.Answer = slices.DeleteFunc(m.Answer, drop)
	if len(m.Answer) == 0 {
		return nil
	}
	m.Extra = slices.DeleteFunc(m.Extra, func(rr dns.RR) bool {
		return drop(rr) || slices.ContainsFunc(m.Answer, func(have dns.RR) bool { return dns.IsDuplicate(have, rr) })
	})
	return m
}

// known reports whether the one who asks listed rr among what it knows, for at
// least half its time still (RFC 6762, section 7.1).
func known(answers []dns.RR, rr dns.RR) bool {
	plain := dns.Copy(rr)
	plain.Header().Class &^= cacheFlush
	return slices.ContainsFunc(answers, func(have dns.RR) bool {
		return have.Header().Ttl >= ttl/2 && dns.IsDuplicate(have, plain)
	})
}

func response() *dns.Msg {
	m := new(dns.Msg)
	m.Response, m.Authoritative, m.Compress = true, true, true
	return m
}

func setTTL(rrs []dns.RR, seconds uint32) {
	for _, rr := range rrs {
		rr.Header().Ttl = seconds
	}
}

// wantsUnicast reports whether every question of q asks for an answer to the
// one who asks alone.
func wantsUnicast(q *dns.Msg) bool {
	return !slices.ContainsFunc(q.Question, func(question dns.Question) bool { return question.Qclass&cacheFlush == 0 })
}
