package cmd

import (
	"errors"
	"fmt"
	"net/http"

	api "github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-api-go/conjurapi/response"
	"github.com/cyberark/conjur-cli-go/pkg/clients"
	"github.com/cyberark/conjur-cli-go/pkg/output"
	"github.com/cyberark/conjur-cli-go/pkg/pagination"
	"github.com/spf13/cobra"
)

// authenticatorConfig is a test-overridable seam for the profile
// requireAuthenticatorV2Platform checks.
var authenticatorConfig = func() (api.Config, error) {
	return clients.LoadAndValidateConjurConfig(0)
}

var errAuthenticatorV2SelfHostedTooOld = errors.New("not supported on Self-Hosted older than " +
	contract.V2MinVersion + ": the authenticators API requires Idira Secrets Manager, SaaS, or Self-Hosted " +
	contract.V2MinVersion + " or later. On older Self-Hosted, define authenticators in policy with " +
	"'conjur policy load'; 'conjur authenticator enable' and 'disable' work there")

// authenticatorClient is the enable/disable surface. Enable and disable route
// through the SDK's SetAuthenticatorEnabled, which owns both the v1/v2 dispatch
// (SaaS -> v2 PATCH, Self-Hosted -> v1) and the combined-identifier parsing, so
// the CLI stays free of protocol branching.
type authenticatorClient interface {
	SetAuthenticatorEnabled(id string, enabled bool) error
}

// authenticatorV2Client is the v2 CRUD surface, satisfied directly by
// *conjurapi.ClientV2 (reached via clients.AuthenticatedConjurV2ClientForCommand).
type authenticatorV2Client interface {
	CreateAuthenticator(authenticator *api.AuthenticatorBase) (*api.AuthenticatorResponse, error)
	GetAuthenticator(authenticatorType, authenticatorName string) (*api.AuthenticatorResponse, error)
	UpdateAuthenticator(authenticatorType, authenticatorName string, patch *api.AuthenticatorPatch) (*api.AuthenticatorResponse, error)
	DeleteAuthenticator(authenticatorType, authenticatorName string) error
	ListAuthenticators(filter *api.AuthenticatorFilter) (*api.AuthenticatorListResponse, error)
}

type authenticatorClientFactoryFunc func(*cobra.Command) (authenticatorClient, error)
type authenticatorV2ClientFactoryFunc func(*cobra.Command) (authenticatorV2Client, error)

func authenticatorClientFactory(cmd *cobra.Command) (authenticatorClient, error) {
	return clients.AuthenticatedConjurClientForCommand(cmd)
}

func authenticatorV2ClientFactory(cmd *cobra.Command) (authenticatorV2Client, error) {
	v2, err := clients.AuthenticatedConjurV2ClientForCommand(cmd)
	if err != nil {
		return nil, err
	}
	return v2, nil
}

// requireAuthenticatorV2Platform fails with errAuthenticatorV2SelfHostedTooOld
// unless the active profile can reach the authenticators v2 API. The
// capability registry marks that API as SaaS or Self-Hosted from
// V2MinVersion, so "unsupported" here means a Self-Hosted profile whose
// cached server version is older.
//
// Checking here, before the client is built, decides it locally: the user
// isn't asked to log in for a request that a server without the API would
// answer with a 404.
func requireAuthenticatorV2Platform(cmd *cobra.Command) error {
	config, err := authenticatorConfig()
	if err != nil {
		return err
	}
	if !capabilityAvailable(config, contract.CapabilityAuthenticatorsV2) {
		return fmt.Errorf("%s is %w", cmd.CommandPath(), errAuthenticatorV2SelfHostedTooOld)
	}
	return nil
}

// gateAuthenticatorV2Command runs requireAuthenticatorV2Platform ahead of cmd.
// It goes in PreRunE rather than RunE so it fires before required-flag
// validation and prompting: a user on an older Self-Hosted who omits an
// argument gets the platform error, not a usage one.
func gateAuthenticatorV2Command(cmd *cobra.Command) {
	preRunE := cmd.PreRunE
	cmd.PreRunE = func(cmd *cobra.Command, args []string) error {
		if err := requireAuthenticatorV2Platform(cmd); err != nil {
			return err
		}
		if preRunE != nil {
			return preRunE(cmd, args)
		}
		return nil
	}
}

// addAuthenticatorFileFlag registers the --file/-f flag carrying the JSON
// configuration payload for create/update, following ADR 3's stdin convention:
// '-' reads from stdin. There is no whitespace-trimming option since a JSON
// body's surrounding whitespace is insignificant to the decoder. Unknown
// fields are rejected, so a typo fails instead of being silently dropped.
func addAuthenticatorFileFlag(cmd *cobra.Command) {
	cmd.Flags().StringP("file", "f", "", "JSON configuration payload for the authenticator. Use '-' to read from stdin.")
}

func newEnableCmd(clientFactory authenticatorClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "enable",
		Short: "Enable an authenticator",
		Long: `Enable an authenticator

Examples:

- conjur authenticator enable -i authn-iam/prod
- conjur authenticator enable --id authn-jwt/myVendor`,

		PreRunE: requireFlagsAfterPrompt("id"),
		RunE: func(cmd *cobra.Command, args []string) error {
			ID, err := cmd.Flags().GetString("id")
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			err = client.SetAuthenticatorEnabled(ID, true)
			if err != nil {
				return err
			}

			return output.Plain(cmd, map[string]any{"authenticator": ID, "status": "enabled"}, func() error {
				cmd.Printf("Authenticator %s is enabled\n", ID)
				return nil
			})
		},
	}

	cmd.Flags().StringP("id", "i", "", "(Required) Provide authenticator identifier")

	return cmd
}

func newDisableCmd(clientFactory authenticatorClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "disable",
		Short: "Disable an authenticator",
		Long: `Disable an authenticator

Examples:

- conjur authenticator disable -i authn-iam/prod
- conjur authenticator disable --id authn-jwt/myVendor`,

		PreRunE: requireFlagsAfterPrompt("id"),
		RunE: func(cmd *cobra.Command, args []string) error {
			ID, err := cmd.Flags().GetString("id")
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			err = client.SetAuthenticatorEnabled(ID, false)
			if err != nil {
				return err
			}

			return output.Plain(cmd, map[string]any{"authenticator": ID, "status": "disabled"}, func() error {
				cmd.Printf("Authenticator %s is disabled\n", ID)
				return nil
			})
		},
	}

	cmd.Flags().StringP("id", "i", "", "(Required) Provide authenticator identifier")

	return cmd
}

func newCreateAuthenticatorCmd(clientFactory authenticatorV2ClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <authenticator-id>",
		Short: "Create an authenticator",
		Long: `Create an authenticator.

The identifier is the combined type-and-name form, e.g. authn-jwt/myVendor.
The type-specific configuration is supplied as a JSON payload via --file.
The type and name come from the identifier; any in --file are ignored.

Examples:

- conjur authenticator create authn-jwt/myVendor --file config.json
- conjur authenticator create authn-jwt/myVendor --file -`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "authenticator-id")
			if err != nil {
				return err
			}
			id := args[0]

			authenticatorType, name, err := api.ParseAuthenticatorID(id)
			if err != nil {
				return err
			}

			var base api.AuthenticatorBase
			if _, err := swaReadBodyFlag(cmd, &base); err != nil {
				return err
			}
			// Type and name always come from the positional identifier.
			base.Type = authenticatorType
			base.Name = name

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, err := client.CreateAuthenticator(&base)
			if err != nil {
				var conjurErr *response.ConjurError
				if errors.As(err, &conjurErr) && conjurErr.Code == http.StatusConflict {
					return fmt.Errorf("authenticator %q already exists", id)
				}
				return err
			}

			return output.Describe(cmd, result)
		},
	}
	addAuthenticatorFileFlag(cmd)
	return cmd
}

func newGetAuthenticatorCmd(clientFactory authenticatorV2ClientFactoryFunc) *cobra.Command {
	return &cobra.Command{
		Use:   "get <authenticator-id>",
		Short: "Retrieve information about an authenticator",
		Long: `Retrieve information about an authenticator.

Examples:

- conjur authenticator get authn-jwt/myVendor`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "authenticator-id")
			if err != nil {
				return err
			}

			authenticatorType, name, err := api.ParseAuthenticatorID(args[0])
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, err := client.GetAuthenticator(authenticatorType, name)
			if err != nil {
				return err
			}

			return output.Describe(cmd, result)
		},
	}
}

func newListAuthenticatorsCmd(clientFactory authenticatorV2ClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List all the authenticators",
		Long: `List all the authenticators. Prints the authenticator-id of each
authenticator; pass --inspect to print every field.

Examples:

- conjur authenticator list
- conjur authenticator list --inspect`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			fetchPage := func(offset, limit int) ([]api.AuthenticatorResponse, error) {
				resp, err := client.ListAuthenticators(&api.AuthenticatorFilter{Offset: offset, Limit: limit})
				if err != nil {
					return nil, err
				}
				return resp.Authenticators, nil
			}

			items, truncated, pageSize, err := pagination.FetchAll(cmd, resolveSWACmdContext(cmd), fetchPage)
			if err != nil {
				return err
			}

			if err := swaListEmit(cmd, items, authenticatorID); err != nil {
				return err
			}

			pagination.WarnIfTruncated(cmd, truncated, pageSize)
			return nil
		},
	}
	pagination.AddListFlags(cmd)
	addSWAInspectFlag(cmd)
	return cmd
}

// authenticatorID is a's combined type-and-name identifier, e.g. jwt/myVendor,
// as authenticator list prints it. The other commands accept it back.
func authenticatorID(a api.AuthenticatorResponse) string {
	if a.Name == "" {
		return a.Type
	}
	return a.Type + "/" + a.Name
}

func newUpdateAuthenticatorCmd(clientFactory authenticatorV2ClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <authenticator-id>",
		Short: "Update an authenticator",
		Long: `Update an authenticator.

The changes are supplied as a JSON payload via --file, with any of "enabled",
"annotations" and "data"; only the fields present in the payload are updated.

On Self-Hosted or Conjur OSS only "enabled" can be changed, so the payload
must be {"enabled": true} or {"enabled": false}. The rest of an
authenticator's configuration is set through its policy and variables.

Examples:

- conjur authenticator update authn-jwt/myVendor --file config.json
- conjur authenticator update authn-jwt/myVendor --file -
- echo '{"enabled": false}' | conjur authenticator update authn-jwt/myVendor --file -`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "authenticator-id")
			if err != nil {
				return err
			}

			authenticatorType, name, err := api.ParseAuthenticatorID(args[0])
			if err != nil {
				return err
			}

			var patch api.AuthenticatorPatch
			if _, err := swaReadBodyFlag(cmd, &patch); err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, err := client.UpdateAuthenticator(authenticatorType, name, &patch)
			if err != nil {
				return err
			}

			return output.Describe(cmd, result)
		},
	}
	addAuthenticatorFileFlag(cmd)
	return cmd
}

func newDeleteAuthenticatorCmd(clientFactory authenticatorV2ClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <authenticator-id>",
		Short: "Delete an authenticator",
		Long: `Delete an authenticator.

Asks for confirmation first; pass --force to skip it, which is required when
no terminal is available.

Examples:

- conjur authenticator delete authn-jwt/myVendor
- conjur authenticator delete authn-jwt/myVendor --force`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "authenticator-id")
			if err != nil {
				return err
			}
			id := args[0]

			authenticatorType, name, err := api.ParseAuthenticatorID(id)
			if err != nil {
				return err
			}

			if err := confirmDelete(cmd, fmt.Sprintf("authenticator '%s'", id)); err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			if err := client.DeleteAuthenticator(authenticatorType, name); err != nil {
				return err
			}

			return output.Describe(cmd, map[string]any{"authenticator": id, "status": "deleted"},
				output.WithDescribeFields(
					output.DescribeField{Label: "Authenticator", Value: id},
					output.DescribeField{Label: "Status", Value: "deleted"},
				))
		},
	}
	addForceFlag(cmd)
	return cmd
}

func newAuthenticatorCommand(
	clientFactory authenticatorClientFactoryFunc,
	v2ClientFactory authenticatorV2ClientFactoryFunc,
) *cobra.Command {
	authenticatorCmd := &cobra.Command{
		Use:   "authenticator",
		Short: "Manage Idira Secrets Manager authenticators",
	}

	authenticatorCmd.AddCommand(newEnableCmd(clientFactory))
	authenticatorCmd.AddCommand(newDisableCmd(clientFactory))
	for _, cmd := range []*cobra.Command{
		newCreateAuthenticatorCmd(v2ClientFactory),
		newGetAuthenticatorCmd(v2ClientFactory),
		newListAuthenticatorsCmd(v2ClientFactory),
		newUpdateAuthenticatorCmd(v2ClientFactory),
		newDeleteAuthenticatorCmd(v2ClientFactory),
	} {
		gateAuthenticatorV2Command(cmd)
		authenticatorCmd.AddCommand(cmd)
	}
	return authenticatorCmd
}

func init() {
	authenticatorCmd := newAuthenticatorCommand(authenticatorClientFactory, authenticatorV2ClientFactory)

	// The v2 commands are registered on an older Self-Hosted too, so invoking
	// one gives the platform error rather than "unknown command", but hidden
	// there so help doesn't offer a command that can't work. enable and
	// disable use v1 on Self-Hosted, so they and the parent command stay
	// visible.
	v2Hidden := !capabilityAvailable(clients.LoadConfigOrDefault(), contract.CapabilityAuthenticatorsV2)
	for _, cmd := range authenticatorCmd.Commands() {
		if name := cmd.Name(); name != "enable" && name != "disable" {
			cmd.Hidden = v2Hidden
		}
	}

	rootCmd.AddCommand(authenticatorCmd)
}
