package openweb_test

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/risinghq/botkit/internal/openweb"
	"github.com/risinghq/botkit/messaging"
)

func TestOnlyPublicAddressesAreOpened(t *testing.T) {
	t.Parallel()

	for address, public := range map[string]bool{
		"93.184.215.14:443":       true,
		"[2606:2800:21f::1]:80":   true,
		"93.184.215.14:22":        false,
		"127.0.0.1:80":            false,
		"[::1]:80":                false,
		"0.0.0.0:80":              false,
		"10.0.0.1:80":             false,
		"192.168.1.1:80":          false,
		"[::ffff:192.168.1.1]:80": false,
		"[64:ff9b::c0a8:101]:80":  false,
		"[2002:c0a8:101::1]:80":   false,
		"100.100.100.100:80":      false,
		"169.254.169.254:80":      false,
		"[fe80::1]:80":            false,
		"[fd7a:115c:a1e0::1]:443": false,
		"224.0.0.1:80":            false,
		"255.255.255.255:80":      false,
	} {
		if got := openweb.IsPublic(netip.MustParseAddrPort(address)); got != public {
			t.Errorf("IsPublic(%s) = %t, want %t", address, got, public)
		}
	}
}

func TestLinksAreFoundAsPeopleWriteThem(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]string{
		"see https://a.example/x, and (http://b.example/y).": "https://a.example/x http://b.example/y",
		"see https://a.example/a_(b)":                        "https://a.example/a_(b)",
		"capture wikipedia.org please":                       "https://wikipedia.org",
		"look (BBC.co.uk/news).":                             "https://BBC.co.uk/news",
		"ana@gmail.com sent notes.txt, ok...yes":             "",
		"co.uk":                                              "",
		"https://a.example and wikipedia.org":                "https://a.example",
		"a.com b.com c.com":                                  "https://a.com https://b.com",
	} {
		if got := strings.Join(openweb.Links(messaging.Message{Text: text}, 2), " "); got != want {
			t.Errorf("the links of %q are %q, want %q", text, got, want)
		}
	}
}
