package output

import "strings"

// initialisms is the set of abbreviations humanizeLabel upper-cases
// instead of title-casing, seeded from golint's/revive's standard
// commonInitialisms list plus abbreviations this API surface needs that
// list omits (TTL, JWT, JWKS, PSAT, OIDC, SPIFFE, CA, IID).
var initialisms = map[string]string{
	"id": "ID", "ids": "IDs", "url": "URL", "urls": "URLs", "uri": "URI", "uris": "URIs",
	"api": "API", "http": "HTTP", "https": "HTTPS", "json": "JSON", "uuid": "UUID",
	"tcp": "TCP", "tls": "TLS", "ui": "UI", "xml": "XML", "cpu": "CPU", "dns": "DNS",
	"ttl": "TTL", "jwt": "JWT", "jwks": "JWKS", "psat": "PSAT", "oidc": "OIDC",
	"spiffe": "SPIFFE", "ca": "CA", "iid": "IID", "gcp": "GCP", "aws": "AWS",
}

// humanizeLabel turns a json tag or Go field name into a display label:
// split on '_' and camel-case boundaries, title-case each word, and
// upper-case any word matching a known initialism.
func humanizeLabel(name string) string {
	words := splitWords(name)
	for i, w := range words {
		if up, ok := initialisms[strings.ToLower(w)]; ok {
			words[i] = up
		} else {
			words[i] = titleCaseWord(w)
		}
	}
	return strings.Join(words, " ")
}

func titleCaseWord(w string) string {
	if w == "" {
		return w
	}
	r := []rune(w)
	if r[0] >= 'a' && r[0] <= 'z' {
		r[0] = r[0] - 'a' + 'A'
	}
	return string(r)
}

// splitWords splits on underscores directly, and on camel-case boundaries
// via a manual rune scan — not a regex, since Go's RE2-based regexp
// package has no lookahead/lookbehind. Two transitions split a word:
// lower→upper ("jwksUri" → "jwks","Uri") and upper→upper-followed-by-lower,
// splitting before the last uppercase letter of a run when it starts a new
// word ("JWKSUri" → "JWKS","Uri").
func splitWords(name string) []string {
	var words []string
	var cur []rune
	runes := []rune(name)
	flush := func() {
		if len(cur) > 0 {
			words = append(words, string(cur))
			cur = nil
		}
	}
	for i, r := range runes {
		if r == '_' {
			flush()
			continue
		}
		if i > 0 {
			prev := runes[i-1]
			lowerToUpper := isLowerRune(prev) && isUpperRune(r)
			upperRunToLower := isUpperRune(prev) && isUpperRune(r) && i+1 < len(runes) && isLowerRune(runes[i+1])
			if lowerToUpper || upperRunToLower {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return words
}

func isLowerRune(r rune) bool { return r >= 'a' && r <= 'z' }
func isUpperRune(r rune) bool { return r >= 'A' && r <= 'Z' }
