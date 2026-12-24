// Package openweb decides what the bot may open for the people of a chat: pages
// that they link, on machines that anyone can reach.
package openweb

import (
	"errors"
	"net"
	"net/netip"
	"regexp"
	"strings"
	"syscall"

	"golang.org/x/net/publicsuffix"

	"github.com/risinghq/botkit/messaging"
)

var errNotPublic = errors.New("the address is not public")

// Dialer connects only to the addresses that allowed accepts, such as IsPublic. It
// sees each one after its name is resolved, for a redirect too, so no name can
// lead to a machine near the bot. Use no proxy with it, because the proxy would
// open the connection instead.
func Dialer(allowed func(netip.AddrPort) bool) *net.Dialer {
	return &net.Dialer{Control: func(_, address string, _ syscall.RawConn) error {
		target, err := netip.ParseAddrPort(address)
		if err != nil || !allowed(target) {
			return errNotPublic
		}

		return nil
	}}
}

// IsPublic refuses the machines that only the host of the bot can reach: its own
// services, its network, a VPN, and the metadata service of a cloud.
func IsPublic(target netip.AddrPort) bool {
	const web, secureWeb = 80, 443

	address := target.Addr().Unmap()
	if target.Port() != web && target.Port() != secureWeb || !address.IsGlobalUnicast() || address.IsPrivate() {
		return false
	}

	for _, reserved := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4",
		// These IPv6 addresses hold an IPv4 address, which can be a private one.
		"64:ff9b::/32", "2001::/32", "2002::/16",
	} {
		if netip.MustParsePrefix(reserved).Contains(address) {
			return false
		}
	}

	return true
}

var (
	link = regexp.MustCompile(`https?://[^\s<>"]+`)
	// site is a link as people write it, such as example.com/news.
	site = regexp.MustCompile(`(?i)^((?:[a-z0-9-]+\.)+[a-z]{2,})(?:/\S*)?$`)
)

// Links finds up to most links in msg and in the message it replies to. Ask it,
// and not the AI, for what to open: a page could make the AI open an address that
// carries what the chat said.
func Links(msg messaging.Message, most int) []string {
	text := msg.Text
	if msg.Quoted != nil {
		text += "\n" + msg.Quoted.Text
	}

	links := link.FindAllString(text, most)
	for position := range links {
		links[position] = trimmed(links[position])
	}

	if len(links) > 0 {
		return links
	}

	for word := range strings.FieldsSeq(text) {
		word = trimmed(strings.TrimLeft(word, "(<*_"))

		if named := site.FindStringSubmatch(word); len(named) > 1 && isRegistered(named[1]) && len(links) < most {
			links = append(links, "https://"+word)
		}
	}

	return links
}

// trimmed is found without the punctuation of the sentence around it.
func trimmed(found string) string {
	found = strings.TrimRight(found, ".,;:!?'*_]>")
	if !strings.Contains(found, "(") {
		found = strings.TrimRight(found, ").,")
	}

	return found
}

// isRegistered tells example.com from a file such as notes.txt.
func isRegistered(host string) bool {
	suffix, known := publicsuffix.PublicSuffix(strings.ToLower(host))

	return known && !strings.EqualFold(suffix, host)
}
