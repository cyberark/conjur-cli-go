package cmd

import (
	"context"
	"errors"

	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-api-go/conjurapi/swa"
	"github.com/cyberark/conjur-cli-go/pkg/clients"
	"github.com/spf13/cobra"
)

// resolveSWACmdContext returns cmd's context, falling back to
// context.Background() when cobra hasn't set one (e.g. in unit tests that
// call RunE directly rather than through Execute).
func resolveSWACmdContext(cmd *cobra.Command) context.Context {
	if ctx := cmd.Context(); ctx != nil {
		return ctx
	}
	return context.Background()
}

// isSWACommand reports whether cmd is the "swa" root command or nested
// under it, so required-flag prompting can default to on for the whole
// swa command tree without requiring --interactive (see
// interactivePromptingEnabled in required.go).
func isSWACommand(cmd *cobra.Command) bool {
	for c := cmd; c != nil; c = c.Parent() {
		if c.Name() == "swa" {
			return true
		}
	}
	return false
}

// newSWACommand assembles the "swa" (Secure Workload Access) command tree.
func newSWACommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "swa",
		Short: "Manage Secure Workload Access (SWA) resources (Conjur Cloud only)",
	}

	cmd.AddCommand(newSWATrustDomainCommand(trustDomainsClientFactory))
	cmd.AddCommand(newSWAServerGroupCommand(serverGroupsClientFactory))
	cmd.AddCommand(newSWANodeGroupCommand(nodeGroupsClientFactory))
	cmd.AddCommand(newSWAServerCommand(serversClientFactory))

	wrapSWAErrors(cmd, swa.UserMessage)

	return cmd
}

// wrapSWAErrors rewrites every subcommand's RunE, recursively, so a
// returned SWA API/validation error surfaces as its user-facing message
// (swa.UserMessage) rather than the error's raw Op/status/request-ID-laden
// Error() string. Scoped to the swa command tree only — it never touches
// any other command's RunE or fang's shared error handler.
func wrapSWAErrors(cmd *cobra.Command, userMessage func(error) string) {
	for _, c := range cmd.Commands() {
		wrapSWAErrors(c, userMessage)
	}
	if cmd.RunE == nil {
		return
	}
	runE := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		err := runE(cmd, args)
		if err == nil {
			return nil
		}
		if msg := userMessage(err); msg != err.Error() {
			return errors.New(msg)
		}
		return err
	}
}

func init() {
	// SWA is cloud-only. Where the capability is unsupported, "swa" is a no-op: it's never
	// added to rootCmd at all, rather than added and Hidden — there's
	// nothing to discover or invoke, since ClientV2.SWA() would only ever
	// return an error anyway.
	config := clients.LoadConfigOrDefault()
	if !capabilityAvailable(config, contract.CapabilitySWAManagement) {
		return
	}
	rootCmd.AddCommand(newSWACommand())
}
