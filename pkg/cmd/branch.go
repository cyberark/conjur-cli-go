package cmd

import (
	"errors"
	"fmt"
	"strings"

	api "github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-cli-go/pkg/clients"
	"github.com/cyberark/conjur-cli-go/pkg/output"
	"github.com/cyberark/conjur-cli-go/pkg/pagination"
	"github.com/spf13/cobra"
)

// branchConfig is a test-overridable seam for the profile
// requireBranchPlatform checks.
var branchConfig = func() (api.Config, error) {
	return clients.LoadAndValidateConjurConfig(0)
}

var errBranchSelfHostedTooOld = errors.New("conjur branch is not supported on Self-Hosted older than " +
	contract.V2MinVersion + ": branches require Idira Secrets Manager, SaaS, or Self-Hosted " +
	contract.V2MinVersion + " or later. On older Self-Hosted, define branches in policy with 'conjur policy load'")

// branchClient is the v2 branches surface, satisfied directly by
// *conjurapi.ClientV2 (reached via clients.AuthenticatedConjurV2ClientForCommand).
type branchClient interface {
	CreateBranch(branch api.Branch) (*api.Branch, error)
	ReadBranch(identifier string) (*api.Branch, error)
	ReadBranches(filter *api.BranchFilter) (api.BranchesResponse, error)
	UpdateBranch(branch api.Branch) (*api.Branch, error)
	DeleteBranch(identifier string) error
}

type branchClientFactoryFunc func(*cobra.Command) (branchClient, error)

func branchClientFactory(cmd *cobra.Command) (branchClient, error) {
	v2, err := clients.AuthenticatedConjurV2ClientForCommand(cmd)
	if err != nil {
		return nil, err
	}
	return v2, nil
}

// requireBranchPlatform fails with errBranchSelfHostedTooOld unless the
// active profile can reach the branches API. The capability registry marks
// that API as SaaS or Self-Hosted from V2MinVersion, so "unsupported" here
// means a Self-Hosted profile whose cached server version is older.
//
// conjurapi refuses branch calls there as well, but only once a client
// exists, so the user would first be asked to log in. Checking here, before
// the client is built, decides it locally: the request never reaches a
// server that would answer with a 404.
func requireBranchPlatform() error {
	config, err := branchConfig()
	if err != nil {
		return err
	}
	if !capabilityAvailable(config, contract.CapabilityBranchesV2) {
		return errBranchSelfHostedTooOld
	}
	return nil
}

// gateBranchCommands runs requireBranchPlatform ahead of every runnable
// command under cmd. It goes in PreRunE rather than RunE so it fires before
// required-flag validation and prompting: a user on an older Self-Hosted
// who omits an argument gets the platform error, not a usage one.
func gateBranchCommands(cmd *cobra.Command) {
	for _, c := range cmd.Commands() {
		gateBranchCommands(c)
	}
	if cmd.RunE == nil {
		return
	}
	preRunE := cmd.PreRunE
	cmd.PreRunE = func(cmd *cobra.Command, args []string) error {
		if err := requireBranchPlatform(); err != nil {
			return err
		}
		if preRunE != nil {
			return preRunE(cmd, args)
		}
		return nil
	}
}

// splitBranchID splits a full branch identifier such as data/apps/prod into
// its parent branch (data/apps) and name (prod), the two parts create needs.
func splitBranchID(id string) (branch, name string, err error) {
	i := strings.LastIndex(id, "/")
	if i <= 0 || i == len(id)-1 {
		return "", "", fmt.Errorf("invalid branch-id %q: must be <parent-branch>/<name>, e.g. data/apps/prod", id)
	}
	return id[:i], id[i+1:], nil
}

// branchID returns b's full identifier, the form the other commands take.
// The root branch, data, has no parent.
func branchID(b api.Branch) string {
	if b.Branch == "" {
		return b.Name
	}
	return b.Branch + "/" + b.Name
}

// branchFileHelp documents --file's JSON shape for create and update.
const branchFileHelp = `--file JSON shape:
  {
    "owner": {"kind": "<kind>", "id": "<id>"},
    "annotations": {"<key>": "<value>"}
  }
Both fields are optional. Conjur Cloud doesn't accept an owner on update.`

// addBranchFileFlag registers --file/-f for create and update. '-' reads
// from stdin, per ADR 3.
func addBranchFileFlag(cmd *cobra.Command) {
	cmd.Flags().StringP("file", "f", "", `JSON request body, {"owner": {...}, "annotations": {...}}. Use '-' to read from stdin. Run with --file <path> --help to see the expected JSON shape.`)
}

// branchBody is the part of a branch that --file can set.
type branchBody struct {
	Owner       *api.Owner        `json:"owner"`
	Annotations map[string]string `json:"annotations"`
}

// readBranchBody reads --file, if passed. swaReadBodyFlag rejects unknown
// fields, so a typo fails instead of being silently ignored.
func readBranchBody(cmd *cobra.Command) (branchBody, error) {
	var body branchBody
	if _, err := swaReadBodyFlag(cmd, &body); err != nil {
		return branchBody{}, err
	}
	return body, nil
}

func newBranchCreateCmd(clientFactory branchClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <branch-id>",
		Short: "Create a branch",
		Long: `Create a branch.

The branch-id is the branch's full identifier, <parent-branch>/<name>:
data/apps/prod creates the branch prod in the branch data/apps. An owner and
annotations can be set with --file.

Examples:

- conjur branch create data/apps/prod
- conjur branch create data/apps/prod --file branch.json
- echo '{"annotations": {"team": "platform"}}' | conjur branch create data/apps/prod --file -`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "branch-id")
			if err != nil {
				return err
			}
			id := args[0]

			parent, name, err := splitBranchID(id)
			if err != nil {
				return err
			}

			body, err := readBranchBody(cmd)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, err := client.CreateBranch(api.Branch{Branch: parent, Name: name, Owner: body.Owner, Annotations: body.Annotations})
			if err != nil {
				if isConflict(err) {
					return fmt.Errorf("branch %q already exists", id)
				}
				return err
			}

			return output.Describe(cmd, result)
		},
	}
	addBranchFileFlag(cmd)
	setSWAFileSchemaHelp(cmd, branchFileHelp)
	return cmd
}

func newBranchGetCmd(clientFactory branchClientFactoryFunc) *cobra.Command {
	return &cobra.Command{
		Use:   "get <branch-id>",
		Short: "Retrieve information about a branch",
		Long: `Retrieve information about a branch.

Examples:

- conjur branch get data/apps/prod`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "branch-id")
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, err := client.ReadBranch(args[0])
			if err != nil {
				return err
			}

			return output.Describe(cmd, result)
		},
	}
}

func newBranchListCmd(clientFactory branchClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List branches",
		Long: `List branches. Prints the full branch-id of each branch; pass --inspect
to print every field.

Examples:

- conjur branch list
- conjur branch list --inspect
- conjur branch list --limit 20 --offset 40`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			fetchPage := func(offset, limit int) ([]api.Branch, error) {
				resp, err := client.ReadBranches(&api.BranchFilter{Offset: offset, Limit: limit})
				if err != nil {
					return nil, err
				}
				return resp.Branches, nil
			}

			items, truncated, pageSize, err := pagination.FetchAll(cmd, resolveSWACmdContext(cmd), fetchPage)
			if err != nil {
				return err
			}

			if err := swaListEmit(cmd, items, branchID); err != nil {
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

func newBranchUpdateCmd(clientFactory branchClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <branch-id>",
		Short: "Update a branch's owner or annotations",
		Long: `Update a branch's owner or annotations.

The annotations in --file are added to the branch, replacing the value of any
key it already has; its other annotations are kept. An owner in --file
replaces the branch's owner. On Conjur Cloud only annotations can be updated.

Examples:

- conjur branch update data/apps/prod --file branch.json
- echo '{"annotations": {"team": "platform"}}' | conjur branch update data/apps/prod --file -`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "branch-id")
			if err != nil {
				return err
			}
			id := args[0]

			body, err := readBranchBody(cmd)
			if err != nil {
				return err
			}
			if body.Owner == nil && len(body.Annotations) == 0 {
				return errors.New(`nothing to update: pass --file with an owner or at least one annotation, e.g. {"annotations": {"key": "value"}}`)
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			// UpdateBranch takes the full identifier in Name when Branch is empty.
			result, err := client.UpdateBranch(api.Branch{Name: id, Owner: body.Owner, Annotations: body.Annotations})
			if err != nil {
				return err
			}

			return output.Describe(cmd, result)
		},
	}
	addBranchFileFlag(cmd)
	setSWAFileSchemaHelp(cmd, branchFileHelp)
	return cmd
}

func newBranchDeleteCmd(clientFactory branchClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <branch-id>",
		Short: "Delete a branch and everything in it",
		Long: `Delete a branch and everything in it.

This also deletes every branch, secret, workload and group under the branch.

Asks for confirmation first; pass --force to skip it, which is required when
no terminal is available.

Examples:

- conjur branch delete data/apps/prod
- conjur branch delete data/apps/prod --force`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "branch-id")
			if err != nil {
				return err
			}
			id := args[0]

			if err := confirmDelete(cmd, fmt.Sprintf("branch '%s' and everything in it", id)); err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			if err := client.DeleteBranch(id); err != nil {
				return err
			}

			return output.Describe(cmd, map[string]any{"branch": id, "status": "deleted"},
				output.WithDescribeFields(
					output.DescribeField{Label: "Branch", Value: id},
					output.DescribeField{Label: "Status", Value: "deleted"},
				))
		},
	}
	addForceFlag(cmd)
	return cmd
}

func newBranchCommand(clientFactory branchClientFactoryFunc) *cobra.Command {
	branchCmd := &cobra.Command{
		Use:   "branch",
		Short: "Manage branches",
	}

	branchCmd.AddCommand(newBranchCreateCmd(clientFactory))
	branchCmd.AddCommand(newBranchGetCmd(clientFactory))
	branchCmd.AddCommand(newBranchListCmd(clientFactory))
	branchCmd.AddCommand(newBranchUpdateCmd(clientFactory))
	branchCmd.AddCommand(newBranchDeleteCmd(clientFactory))

	gateBranchCommands(branchCmd)

	return branchCmd
}

func init() {
	cmd := newBranchCommand(branchClientFactory)
	// Registered on an older Self-Hosted too, so invoking it gives the
	// platform error rather than "unknown command", but hidden there so help
	// doesn't offer a command that can't work.
	cmd.Hidden = !capabilityAvailable(clients.LoadConfigOrDefault(), contract.CapabilityBranchesV2)
	rootCmd.AddCommand(cmd)
}
