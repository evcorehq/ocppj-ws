//go:build !functional && !integration

package ocppjws

import (
	"net/url"
	"testing"
)

const (
	testIdentity = "CP001"
	testOCPP16   = "ocpp1.6"
	testOCPP15   = "ocpp1.5"
	testOCPP21   = "ocpp2.1"
)

// TestIdentityFromPath checks the station identity read from the connection
// URL (OCPP-J 1.6 section 3.1.1): the last path segment, percent-decoded.
func TestIdentityFromPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		path string
		want string
	}{
		{
			name: "spec example 1",
			path: "/ocpp/" + testIdentity,
			want: testIdentity,
		},
		{name: "spec example 2", path: "/ocppj/RDAM%20123", want: "RDAM 123"},
		{
			name: "spec opening request",
			path: "/webServices/ocpp/CP3211",
			want: "CP3211",
		},
		{
			name: "endpoint at the root",
			path: "/" + testIdentity,
			want: testIdentity,
		},
		{name: "encoded slash", path: "/ocpp/CP%2F001", want: "CP/001"},
		{name: "UTF-8", path: "/ocpp/%C3%BCnicode", want: "ünicode"},
		{name: "plus stays", path: "/ocpp/CP+001", want: "CP+001"},
		{name: "trailing slash", path: "/ocpp/", want: ""},
		{name: "root", path: "/", want: ""},
		{name: "empty path", path: "", want: ""},
		{name: "not UTF-8", path: "/ocpp/CP%FF", want: ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := identityFromPath(parseURL(t, test.path))
			if got != test.want {
				t.Errorf("identityFromPath(%q) = %q, want %q",
					test.path, got, test.want)
			}
		})
	}
}

// TestNegotiate checks that the station's order of preference picks the
// subprotocol (RFC 6455 section 4.1; OCPP-J 1.6 section 3.1.3 shows it;
// section 3.2).
func TestNegotiate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		want      string
		offered   []string
		supported []string
	}{
		{
			name:      "spec example, station prefers 1.6",
			offered:   []string{testOCPP16, testOCPP15},
			supported: []string{testOCPP15, testOCPP16},
			want:      testOCPP16,
		},
		{
			name:      "second offer",
			offered:   []string{testOCPP21, testOCPP16},
			supported: []string{testOCPP16},
			want:      testOCPP16,
		},
		{
			name:      "no common name",
			offered:   []string{testOCPP15},
			supported: []string{testOCPP16},
			want:      "",
		},
		{
			name:      "case matters",
			offered:   []string{"OCPP1.6"},
			supported: []string{testOCPP16},
			want:      "",
		},
		{
			name:      "no offer",
			offered:   nil,
			supported: []string{testOCPP16},
			want:      "",
		},
		{
			name:      "no support",
			offered:   []string{testOCPP16},
			supported: nil,
			want:      "",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := Negotiate(test.offered, test.supported)
			if got != test.want {
				t.Errorf("Negotiate(%q, %q) = %q, want %q",
					test.offered, test.supported, got, test.want)
			}
		})
	}
}

func parseURL(t *testing.T, raw string) *url.URL {
	t.Helper()

	location, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", raw, err)
	}

	return location
}
