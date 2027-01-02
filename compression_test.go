//go:build !functional && !integration

package ocppws

import "testing"

// Test_isDeflateOffer checks the offers that a server must decline (RFC 7692,
// section 7.1) and the ways to write a valid one (RFC 6455, section 9.1).
func Test_isDeflateOffer(t *testing.T) {
	t.Parallel()

	for offer, want := range map[string]bool{
		``:                         false,
		`permessage-deflate`:       true,
		` permessage-deflate `:     true,
		`permessage-deflate-frame`: false,
		`permessage-deflate;`:      false,
		`permessage-deflate=1`:     false,
		`permessage-deflate; foo`:  false,
		`permessage-deflate;client_max_window_bits=10`:      true,
		`permessage-deflate; client_max_window_bits`:        true,
		`permessage-deflate; client_max_window_bits= 10`:    true,
		`permessage-deflate; client_max_window_bits =	10`:   true,
		`permessage-deflate; client_max_window_bits="10"`:   true,
		`permessage-deflate; client_max_window_bits="1\0"`:  true,
		`permessage-deflate; client_max_window_bits="\1\0"`: true,
		`permessage-deflate; client_max_window_bits="1\\0"`: false,
		`permessage-deflate; client_max_window_bits="10`:    false,
		`permessage-deflate; client_max_window_bits=1\0`:    false,
		`permessage-deflate; client_max_window_bits=`:       false,
		`permessage-deflate; client_max_window_bits=7`:      false,
		`permessage-deflate; client_max_window_bits=16`:     false,
		`permessage-deflate; client_max_window_bits=010`:    false,
		`permessage-deflate; server_max_window_bits=15`:     false,
		`permessage-deflate; server_no_context_takeover`:    true,
		`permessage-deflate; server_no_context_takeover=""`: false,
		`permessage-deflate; client_no_context_takeover; ` +
			`client_no_context_takeover`: false,
		`permessage-deflate; client_max_window_bits; ` +
			`client_max_window_bits=10`: false,
	} {
		t.Run(offer, func(t *testing.T) {
			t.Parallel()

			if got := isDeflateOffer(offer); got != want {
				t.Errorf("isDeflateOffer(%q) = %t, want %t", offer, got, want)
			}
		})
	}
}
