package cmd

import (
	"fmt"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-cli-go/pkg/clients"
	"github.com/spf13/cobra"
)

// capabilityConfig is a test-overridable seam for the profile that
// requireCapability checks.
var capabilityConfig = func() (conjurapi.Config, error) {
	return clients.LoadAndValidateConjurConfig(0)
}

// requireCapability fails unless the active profile can reach cap. The error
// names cmd and gives the SDK's reason, the same one the SDK would return at
// request time, followed by hint if it isn't empty: what to do instead, such
// as "On Self-Hosted, define hosts in policy with 'conjur policy load'". Like
// capabilityAvailable, it decides from the profile alone. A Self-Hosted
// profile without a cached server version is let through for a capability
// that depends on the server version, since its availability is unknown; a
// SaaS-only capability is refused on any Self-Hosted profile, cached version
// or not.
func requireCapability(cmd *cobra.Command, cap contract.Capability, hint string) error {
	config, err := capabilityConfig()
	if err != nil {
		return err
	}
	if capabilityAvailable(config, cap) {
		return nil
	}
	cachedVersion := func() (string, error) { return config.ServerVersion, nil }
	reason := contract.CheckCapability(cap, config.IsSaaS(), cachedVersion)
	if hint == "" {
		return fmt.Errorf("%s: %w", cmd.CommandPath(), reason)
	}
	return fmt.Errorf("%s: %w. %s", cmd.CommandPath(), reason, hint)
}

// gateCommand runs check ahead of cmd's PreRunE, so it fires before
// required-flag validation and prompting: a user on a platform without the
// API gets the platform error, not a usage one.
func gateCommand(cmd *cobra.Command, check func(*cobra.Command) error) {
	preRunE := cmd.PreRunE
	cmd.PreRunE = func(cmd *cobra.Command, args []string) error {
		if err := check(cmd); err != nil {
			return err
		}
		if preRunE != nil {
			return preRunE(cmd, args)
		}
		return nil
	}
}

// gateCommandTree gates every leaf command under cmd on cap, with hint as in
// requireCapability.
func gateCommandTree(cmd *cobra.Command, cap contract.Capability, hint string) {
	for _, leaf := range leafCommands(cmd) {
		gateCommand(leaf, func(c *cobra.Command) error { return requireCapability(c, cap, hint) })
	}
}

// hideUnlessAvailable hides cmd where the configured profile can't reach
// cap. The command stays registered, so invoking it gives the platform error
// rather than "unknown command", like other commands the backend doesn't
// support.
func hideUnlessAvailable(cmd *cobra.Command, cap contract.Capability) {
	cmd.Hidden = !capabilityAvailable(clients.LoadConfigOrDefault(), cap)
}

// leafCommands returns the commands under cmd that have no subcommands.
func leafCommands(cmd *cobra.Command) []*cobra.Command {
	if !cmd.HasSubCommands() {
		return []*cobra.Command{cmd}
	}
	var leaves []*cobra.Command
	for _, sub := range cmd.Commands() {
		leaves = append(leaves, leafCommands(sub)...)
	}
	return leaves
}
