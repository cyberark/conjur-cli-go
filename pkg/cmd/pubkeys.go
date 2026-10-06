package cmd

import (
	"fmt"
	"strings"

	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-cli-go/pkg/clients"

	"github.com/spf13/cobra"
)

type pubKeysClient interface {
	PublicKeys(kind string, identifier string) ([]byte, error)
}

func pubKeysClientFactory(cmd *cobra.Command) (pubKeysClient, error) {
	return clients.AuthenticatedConjurClientForCommand(cmd)
}

type pubKeysClientFactoryFunc func(*cobra.Command) (pubKeysClient, error)

func isPublicKeysEndpointMissing(err error) bool {
	if err == nil {
		return false
	}

	errMsg := err.Error()
	return strings.Contains(errMsg, "404 Not Found") ||
		strings.Contains(errMsg, "No route matches") ||
		strings.Contains(errMsg, "public keys endpoint is not available on this server")
}

func publicKeysEndpointUnavailableError() error {
	return fmt.Errorf("public keys endpoint is not available on this server: the server may not support this feature")
}

func newPubKeysCommand(clientFactory pubKeysClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pubkeys <username>",
		Short: "Display the public keys associated with a user",
		Long: `Display the public keys for a given [username].

Examples:
- conjur pubkeys alice`,
		Deprecated:   "the public keys endpoint has been removed from the server; this command has no effect and will be removed in a future release.",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "username")
			if err != nil {
				return err
			}

			username := args[0]

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			pubKeysData, err := client.PublicKeys("user", username)
			if err != nil {
				if isPublicKeysEndpointMissing(err) {
					return publicKeysEndpointUnavailableError()
				}
				return err
			}

			cmd.Println(string(pubKeysData))

			return nil
		},
	}

	return cmd
}

func init() {
	config := clients.LoadConfigOrDefault()
	if capabilityAvailable(config, contract.CapabilityPublicKeys) {
		pubKeysCmd := newPubKeysCommand(pubKeysClientFactory)
		rootCmd.AddCommand(pubKeysCmd)
	}
}
