package output

import "testing"

func TestHumanizeLabel(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"signing_key_ttl", "Signing Key TTL"},
		{"jwks_uri", "JWKS URI"},
		{"name", "Name"},
		{"created_at", "Created At"},
		{"JWKSUri", "JWKS URI"},
		{"SigningKeyTTL", "Signing Key TTL"},
		{"oidc_discovery_url", "OIDC Discovery URL"},
		{"id", "ID"},
		{"workload_ttl", "Workload TTL"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := humanizeLabel(c.name); got != c.want {
				t.Errorf("humanizeLabel(%q) = %q, want %q", c.name, got, c.want)
			}
		})
	}
}
