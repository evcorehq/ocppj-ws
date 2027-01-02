package ocppws

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// The compression extension and the parameters that the Handler takes
// (RFC 7692, section 7.1).
const (
	extensionsHeader = "Sec-WebSocket-Extensions"
	deflateName      = "permessage-deflate"

	clientNoTakeover = "client_no_context_takeover"
	serverNoTakeover = "server_no_context_takeover"
	clientWindowBits = "client_max_window_bits"

	parameterSeparator = ';'
	offerSeparator     = ','
	separatorLength    = 1
	quote              = '"'
)

// escapes finds each character with a backslash before it.
var escapes = regexp.MustCompile(`\\(.)`)

// windowBits returns the values of client_max_window_bits (RFC 7692, section
// 7.1.2.2): a number from 8 to 15, without a leading zero.
func windowBits() []string {
	return []string{"8", "9", "10", "11", "12", "13", "14", "15"}
}

// withCheckedOffer returns a copy of the handshake with one plain offer of
// permessage-deflate when the station has a valid offer, and with no offer when
// it has none. A server must decline an offer with an unknown parameter, with a
// wrong value or with the same parameter twice (RFC 7692, section 7.1).
// websocket.Accept takes some of them, and declines some valid forms. Its
// answer to the plain offer also fits each offer that isDeflateOffer takes.
func withCheckedOffer(request *http.Request) *http.Request {
	offers := request.Header.Values(extensionsHeader)
	checked := request.Clone(request.Context())
	checked.Header.Del(extensionsHeader)

	if slices.ContainsFunc(offers, hasDeflateOffer) {
		checked.Header.Set(extensionsHeader, deflateName)
	}

	return checked
}

// hasDeflateOffer reports whether the Handler can take an offer in the value of
// a Sec-WebSocket-Extensions header.
func hasDeflateOffer(value string) bool {
	return slices.ContainsFunc(
		splitOutsideQuotes(value, offerSeparator), isDeflateOffer,
	)
}

// isDeflateOffer reports whether the offer is one of permessage-deflate that
// the Handler can take. It declines server_max_window_bits: a server that takes
// it must repeat it in its answer (RFC 7692, section 7.1.2.1), and
// websocket.Accept does not.
func isDeflateOffer(offer string) bool {
	rest, named := strings.CutPrefix(strings.TrimSpace(offer), deflateName)
	rest = strings.TrimSpace(rest)

	if !named || rest == "" {
		return named
	}

	parameters, separated := strings.CutPrefix(rest, string(parameterSeparator))

	return separated && areParameters(
		splitOutsideQuotes(parameters, parameterSeparator),
	)
}

// areParameters reports whether the Handler can take the parameters. Each one
// has another name.
func areParameters(parameters []string) bool {
	seen := make(map[string]bool, len(parameters))

	for _, parameter := range parameters {
		name, value, hasValue := strings.Cut(parameter, "=")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)

		if seen[name] || !isParameter(name, value, hasValue) {
			return false
		}

		seen[name] = true
	}

	return true
}

// isParameter reports whether the Handler can take the parameter.
func isParameter(name, value string, hasValue bool) bool {
	switch name {
	case clientNoTakeover, serverNoTakeover:
		return !hasValue
	case clientWindowBits:
		return !hasValue || slices.Contains(windowBits(), unquote(value))
	default:
		return false
	}
}

// unquote returns the text in a quoted string, or value when it has no quotes.
// In a quoted string, a backslash stands before the character that it means
// (RFC 9110, section 5.6.4).
func unquote(value string) string {
	text, opened := strings.CutPrefix(value, string(quote))
	text, closed := strings.CutSuffix(text, string(quote))

	if opened && closed {
		return escapes.ReplaceAllString(text, "$1")
	}

	return value
}

// splitOutsideQuotes splits the value of a header at each separator that is not
// in a quoted string (RFC 9110, section 5.6.4).
func splitOutsideQuotes(value string, separator byte) []string {
	var (
		parts           []string
		start           int
		quoted, escaped bool
	)

	for index := range len(value) {
		char := value[index]

		switch {
		case escaped:
			escaped = false
		case quoted && char == '\\':
			escaped = true
		case char == quote:
			quoted = !quoted
		case char == separator && !quoted:
			parts = append(parts, value[start:index])
			start = index + separatorLength
		default:
		}
	}

	return append(parts, value[start:])
}
