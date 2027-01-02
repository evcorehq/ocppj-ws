//go:build !functional && !integration

package ocppws

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

const fuzzPathPrefix = "/ocpp/"

// FuzzIdentityFromPath checks the parser of the station identity, the last
// segment of the URL path (OCPP-J 1.6 section 3.1.1). An identity without a
// path separator round-trips through the escaped path of a URL, unless it is
// not valid UTF-8: then the parser finds no identity.
func FuzzIdentityFromPath(f *testing.F) {
	for _, seed := range []string{
		testIdentity, "", "CP 001", "CP%2F001", "ünïcode", "a/b", "%", "%zz",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, identity string) {
		location := new(url.URL)
		location.Path = fuzzPathPrefix + identity

		got := identityFromPath(location)

		if strings.ContainsRune(identity, pathSeparator) {
			return
		}

		want := identity
		if !utf8.ValidString(identity) {
			want = ""
		}

		if got != want {
			t.Errorf("identityFromPath(%q) = %q, want %q",
				location.EscapedPath(), got, want)
		}
	})
}

// FuzzSubprotocols checks the parser of the Sec-WebSocket-Protocol header
// that the station sends (RFC 6455 section 4.1; OCPP-J 1.6 section 3.2):
// every name it returns is trimmed, not empty and holds no comma, and
// joining the names and parsing them again gives the same names.
func FuzzSubprotocols(f *testing.F) {
	for _, seed := range []string{
		testOCPP16, "ocpp2.0.1, ocpp1.6", "", " , ,", "ocpp1.6,,ocpp2.1",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, value string) {
		offered := subprotocols(protocolHeader(value))
		if name, ok := uncleanName(offered); ok {
			t.Fatalf("subprotocols(%q) holds %q", value, name)
		}

		again := protocolHeader(strings.Join(offered, headerValueSeparator))
		if got := subprotocols(again); !slices.Equal(got, offered) {
			t.Errorf("subprotocols round trip = %q, want %q", got, offered)
		}
	})
}

func protocolHeader(value string) http.Header {
	header := http.Header{}
	header.Set("Sec-WebSocket-Protocol", value)

	return header
}

// uncleanName returns the first name that is empty, not trimmed or holds a
// comma, and true; or false when every name is clean.
func uncleanName(names []string) (string, bool) {
	for _, name := range names {
		if name == "" || name != strings.TrimSpace(name) ||
			strings.Contains(name, headerValueSeparator) {
			return name, true
		}
	}

	return "", false
}

// FuzzCompressionOffers checks the parser of the Sec-WebSocket-Extensions
// header that the station sends. Joining the parts of a value gives the value,
// and an offer with the same parameter twice is never taken (RFC 7692, section
// 7.1).
func FuzzCompressionOffers(f *testing.F) {
	const next = "; "

	for _, seed := range []string{
		deflateName, "", ",;", deflateName + next + clientWindowBits + "=8",
		deflateName + next + clientWindowBits + `="1\"0", x-foo; a="b,c`,
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, value string) {
		parts := splitOutsideQuotes(value, offerSeparator)
		if got := strings.Join(parts, headerValueSeparator); got != value {
			t.Errorf("parts of %q join to %q", value, got)
		}

		twice := value + next + clientNoTakeover + next + clientNoTakeover
		if !strings.ContainsRune(value, quote) && isDeflateOffer(twice) {
			t.Errorf("the offer %q is taken", twice)
		}
	})
}
