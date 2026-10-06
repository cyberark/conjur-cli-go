package cmd

import (
	"testing"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/stretchr/testify/assert"
)

func TestCapabilityAvailable(t *testing.T) {
	saas := conjurapi.Config{Environment: conjurapi.EnvironmentSaaS}
	selfHosted := func(version string) conjurapi.Config {
		return conjurapi.Config{Environment: conjurapi.EnvironmentSH, ServerVersion: version}
	}

	tests := []struct {
		name   string
		config conjurapi.Config
		cap    contract.Capability
		want   bool
	}{
		{"SaaS-only on SaaS", saas, contract.CapabilitySWAManagement, true},
		{"SaaS-only on self-hosted", selfHosted("1.30.0"), contract.CapabilitySWAManagement, false},
		{"self-hosted-only on SaaS", saas, contract.CapabilityPolicyFetch, false},
		{"versioned, new enough", selfHosted("1.22.0"), contract.CapabilityPolicyFetch, true},
		{"versioned, too old", selfHosted("1.20.0"), contract.CapabilityPolicyFetch, false},
		{"versioned, removed", selfHosted("1.27.0"), contract.CapabilityPublicKeys, false},
		{"LDAP on SaaS", saas, contract.CapabilityLdapMappings, false},
		{"LDAP, too old", selfHosted("1.27.0"), contract.CapabilityLdapMappings, false},
		{"LDAP, new enough", selfHosted("1.28.0"), contract.CapabilityLdapMappings, true},
		{"versioned, version not cached", selfHosted(""), contract.CapabilityPolicyFetch, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, capabilityAvailable(tt.config, tt.cap))
		})
	}
}
