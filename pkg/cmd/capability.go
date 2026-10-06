package cmd

import (
	"errors"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
)

var errServerVersionNotCached = errors.New("server version not cached")

// capabilityAvailable reports whether the backend may support cap, so
// commands for unsupported capabilities can be hidden. It never contacts the
// server: a self-hosted version is read only from the config (the version
// cached in .conjurrc), and when it isn't there the command stays visible -
// the API still refuses an unsupported call at request time.
func capabilityAvailable(config conjurapi.Config, cap contract.Capability) bool {
	cachedVersion := func() (string, error) {
		if config.ServerVersion == "" {
			return "", errServerVersionNotCached
		}
		return config.ServerVersion, nil
	}
	return contract.Status(cap, config.IsSaaS(), cachedVersion) != contract.StatusUnsupported
}
