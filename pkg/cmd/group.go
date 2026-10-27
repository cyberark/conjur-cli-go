package cmd

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	api "github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-api-go/conjurapi/response"
	"github.com/cyberark/conjur-cli-go/pkg/clients"
	"github.com/cyberark/conjur-cli-go/pkg/output"
	"github.com/cyberark/conjur-cli-go/pkg/pagination"
	"github.com/spf13/cobra"
)

// groupConfig is a test-overridable seam for the profile
// requireGroupPlatform checks.
var groupConfig = func() (api.Config, error) {
	return clients.LoadAndValidateConjurConfig(0)
}

var errGroupSelfHostedTooOld = errors.New("conjur group is not supported on Self-Hosted older than " +
	contract.V2MinVersion + ": groups require Idira Secrets Manager, SaaS, or Self-Hosted " +
	contract.V2MinVersion + " or later. On older Self-Hosted, define groups in policy with 'conjur policy load'")

// groupClient is the v2 groups surface, satisfied directly by
// *conjurapi.ClientV2 (reached via clients.AuthenticatedConjurV2ClientForCommand).
type groupClient interface {
	CreateGroup(group api.Group) (*api.Group, error)
	ReadGroup(identifier string) (*api.Group, error)
	ReadGroups(filter *api.GroupFilter) (api.GroupsResponse, error)
	UpdateGroup(group api.Group) (*api.Group, error)
	DeleteGroup(identifier string) error
	DeleteGroupAnnotation(identifier, key string) error
	ListGroupMembers(groupID string, filter *api.GroupFilter) (api.GroupMembersResponse, error)
	AddGroupMember(groupID string, member api.GroupMember) (*api.GroupMember, error)
	RemoveGroupMember(groupID string, member api.GroupMember) ([]byte, error)
}

type groupClientFactoryFunc func(*cobra.Command) (groupClient, error)

func groupClientFactory(cmd *cobra.Command) (groupClient, error) {
	v2, err := clients.AuthenticatedConjurV2ClientForCommand(cmd)
	if err != nil {
		return nil, err
	}
	return v2, nil
}

// requireGroupPlatform fails with errGroupSelfHostedTooOld unless the active
// profile can reach the groups API. The capability registry marks that API
// as SaaS or Self-Hosted from V2MinVersion, so "unsupported" here means a
// Self-Hosted profile whose cached server version is older.
//
// conjurapi refuses group calls there as well, but only once a client
// exists, so the user would first be asked to log in. Checking here, before
// the client is built, decides it locally: the request never reaches a
// server that would answer with a 404.
func requireGroupPlatform() error {
	config, err := groupConfig()
	if err != nil {
		return err
	}
	if !capabilityAvailable(config, contract.CapabilityGroupsV2) {
		return errGroupSelfHostedTooOld
	}
	return nil
}

// gateGroupCommands runs requireGroupPlatform ahead of every runnable
// command under cmd. It goes in PreRunE rather than RunE so it fires before
// required-flag validation and prompting: a user on an older Self-Hosted
// who omits an argument gets the platform error, not a usage one.
func gateGroupCommands(cmd *cobra.Command) {
	for _, c := range cmd.Commands() {
		gateGroupCommands(c)
	}
	if cmd.RunE == nil {
		return
	}
	preRunE := cmd.PreRunE
	cmd.PreRunE = func(cmd *cobra.Command, args []string) error {
		if err := requireGroupPlatform(); err != nil {
			return err
		}
		if preRunE != nil {
			return preRunE(cmd, args)
		}
		return nil
	}
}

// groupID is g's full identifier, <branch>/<name>, as group list prints it.
// Groups at the root, such as Conjur_Cloud_Admins, have no branch, so their
// identifier is the name alone, which is what get takes for them.
func groupID(g api.Group) string {
	if g.Branch == "" {
		return g.Name
	}
	return g.Branch + "/" + g.Name
}

// splitGroupID splits a full group identifier such as data/team/devs into
// its branch (data/team) and name (devs), the two parts create needs.
func splitGroupID(id string) (branch, name string, err error) {
	i := strings.LastIndex(id, "/")
	if i <= 0 || i == len(id)-1 {
		return "", "", fmt.Errorf("invalid group-id %q: must be <branch>/<name>, e.g. data/team/devs", id)
	}
	return id[:i], id[i+1:], nil
}

// parseGroupMember parses a member given as <kind>:<id>, e.g.
// host:data/apps/myapp. A bare id is rejected, since the same id can name a
// user, a host and a group. The kind itself is left to the SDK and the server
// to check. Conjur Cloud lists hosts as "workload", so that is sent as host,
// letting a member copied from "members list" be passed straight back to
// "members remove".
func parseGroupMember(s string) (api.GroupMember, error) {
	kind, id, ok := strings.Cut(s, ":")
	if !ok || kind == "" || id == "" {
		return api.GroupMember{}, fmt.Errorf("invalid member %q: must be <kind>:<id>, e.g. host:data/apps/myapp", s)
	}
	if kind == "workload" {
		kind = "host"
	}
	return api.GroupMember{Kind: kind, ID: id}, nil
}

// groupMemberResult is what members add and remove report. The member is
// shown as the user typed it, since the kind sent for a workload (host) isn't
// the one members list shows.
func groupMemberResult(cmd *cobra.Command, groupID, member, status string) error {
	return output.Describe(cmd, map[string]any{"group": groupID, "member": member, "status": status},
		output.WithDescribeFields(
			output.DescribeField{Label: "Group", Value: groupID},
			output.DescribeField{Label: "Member", Value: member},
			output.DescribeField{Label: "Status", Value: status},
		))
}

// groupFileHelp documents --file's JSON shape for create and update.
const groupFileHelp = `--file JSON shape:
  {
    "annotations": {"<key>": "<value>"}
  }
A group's annotations are its only settable field; anything else is rejected.`

// addGroupFileFlag registers --file/-f for create and update. '-' reads
// from stdin, per ADR 3.
func addGroupFileFlag(cmd *cobra.Command) {
	cmd.Flags().StringP("file", "f", "", `JSON request body, {"annotations": {...}}. Use '-' to read from stdin.`)
}

// readGroupAnnotations reads --file, if passed, and returns its
// annotations. swaReadBodyFlag rejects unknown fields, so a typo or an
// "owner" (which v2 groups don't have) fails instead of being silently
// ignored.
func readGroupAnnotations(cmd *cobra.Command) (map[string]string, error) {
	var body struct {
		Annotations map[string]string `json:"annotations"`
	}
	if _, err := swaReadBodyFlag(cmd, &body); err != nil {
		return nil, err
	}
	return body.Annotations, nil
}

// isConflict reports whether err is the server's 409 Conflict.
func isConflict(err error) bool {
	var conjurErr *response.ConjurError
	return errors.As(err, &conjurErr) && conjurErr.Code == http.StatusConflict
}

func newGroupCreateCmd(clientFactory groupClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <group-id>",
		Short: "Create a group",
		Long: `Create a group.

The group-id is the group's full identifier, <branch>/<name>: data/team/devs
creates the group devs in the branch data/team. Annotations can be set with
--file.

Examples:

- conjur group create data/team/devs
- conjur group create data/team/devs --file group.json
- echo '{"annotations": {"owner-team": "platform"}}' | conjur group create data/team/devs --file -`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "group-id")
			if err != nil {
				return err
			}
			id := args[0]

			branch, name, err := splitGroupID(id)
			if err != nil {
				return err
			}

			annotations, err := readGroupAnnotations(cmd)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, err := client.CreateGroup(api.Group{Branch: branch, Name: name, Annotations: annotations})
			if err != nil {
				if isConflict(err) {
					return fmt.Errorf("group %q already exists", id)
				}
				return err
			}

			return output.Describe(cmd, result)
		},
	}
	addGroupFileFlag(cmd)
	setSWAFileSchemaHelp(cmd, groupFileHelp)
	return cmd
}

func newGroupGetCmd(clientFactory groupClientFactoryFunc) *cobra.Command {
	return &cobra.Command{
		Use:   "get <group-id>",
		Short: "Retrieve information about a group",
		Long: `Retrieve information about a group.

Examples:

- conjur group get data/team/devs`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "group-id")
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, err := client.ReadGroup(args[0])
			if err != nil {
				return err
			}

			return output.Describe(cmd, result)
		},
	}
}

func newGroupListCmd(clientFactory groupClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List groups",
		Long: `List groups. Prints the full group-id of each group; pass --inspect
to print every field.

Examples:

- conjur group list
- conjur group list --inspect
- conjur group list --limit 20 --offset 40`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			fetchPage := func(offset, limit int) ([]api.Group, error) {
				resp, err := client.ReadGroups(&api.GroupFilter{Offset: offset, Limit: limit})
				if err != nil {
					return nil, err
				}
				return resp.Groups, nil
			}

			items, truncated, pageSize, err := pagination.FetchAll(cmd, resolveSWACmdContext(cmd), fetchPage)
			if err != nil {
				return err
			}

			if err := swaListEmit(cmd, items, groupID); err != nil {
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

// renderGroupMembers prints a group's members as a plain table unless another
// --output was asked for: the list is new, so it has no pretty JSON default
// to keep.
func renderGroupMembers(cmd *cobra.Command, items any) error {
	format, isInteractive, err := output.FromContext(cmd)
	if err != nil {
		return err
	}
	if isInteractive || format.Type != output.FormatPlain {
		return output.Emit(cmd, items)
	}
	return output.PlainList(cmd, items)
}

func newGroupUpdateCmd(clientFactory groupClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <group-id>",
		Short: "Update a group's annotations",
		Long: `Update a group's annotations.

The annotations in --file are added to the group, replacing the value of any
key it already has; its other annotations are kept. To remove an annotation,
use "conjur group annotation delete".

Examples:

- conjur group update data/team/devs --file group.json
- echo '{"annotations": {"owner-team": "platform"}}' | conjur group update data/team/devs --file -`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "group-id")
			if err != nil {
				return err
			}
			id := args[0]

			annotations, err := readGroupAnnotations(cmd)
			if err != nil {
				return err
			}
			if len(annotations) == 0 {
				return errors.New(`nothing to update: pass --file with at least one annotation, e.g. {"annotations": {"key": "value"}}`)
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			// UpdateGroup takes the full identifier in Name when Branch is empty.
			result, err := client.UpdateGroup(api.Group{Name: id, Annotations: annotations})
			if err != nil {
				return err
			}

			return output.Describe(cmd, result)
		},
	}
	addGroupFileFlag(cmd)
	setSWAFileSchemaHelp(cmd, groupFileHelp)
	return cmd
}

func newGroupDeleteCmd(clientFactory groupClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <group-id>",
		Short: "Delete a group",
		Long: `Delete a group.

Asks for confirmation first; pass --force to skip it, which is required when
no terminal is available.

Examples:

- conjur group delete data/team/devs
- conjur group delete data/team/devs --force`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "group-id")
			if err != nil {
				return err
			}
			id := args[0]

			if err := confirmDelete(cmd, fmt.Sprintf("group '%s'", id)); err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			if err := client.DeleteGroup(id); err != nil {
				return err
			}

			return output.Describe(cmd, map[string]any{"group": id, "status": "deleted"},
				output.WithDescribeFields(
					output.DescribeField{Label: "Group", Value: id},
					output.DescribeField{Label: "Status", Value: "deleted"},
				))
		},
	}
	addForceFlag(cmd)
	return cmd
}

func newGroupMembersListCmd(clientFactory groupClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list <group-id>",
		Short: "List a group's members",
		Long: `List a group's members.

Examples:

- conjur group members list data/team/devs`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "group-id")
			if err != nil {
				return err
			}
			id := args[0]

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			fetchPage := func(offset, limit int) ([]api.GroupMember, error) {
				resp, err := client.ListGroupMembers(id, &api.GroupFilter{Offset: offset, Limit: limit})
				if err != nil {
					return nil, err
				}
				return resp.Members, nil
			}

			items, truncated, pageSize, err := pagination.FetchAll(cmd, resolveSWACmdContext(cmd), fetchPage)
			if err != nil {
				return err
			}

			if err := renderGroupMembers(cmd, items); err != nil {
				return err
			}

			pagination.WarnIfTruncated(cmd, truncated, pageSize)
			return nil
		},
	}
	pagination.AddListFlags(cmd)
	return cmd
}

const groupMemberHelp = `The member is given as <kind>:<id>, where kind is user, host or group,
e.g. host:data/apps/myapp. Conjur Cloud lists hosts as workload, and
workload:<id> is accepted as host:<id>.`

func newGroupMembersAddCmd(clientFactory groupClientFactoryFunc) *cobra.Command {
	return &cobra.Command{
		Use:   "add <group-id> <member>",
		Short: "Add a member to a group",
		Long: `Add a member to a group.

` + groupMemberHelp + `

Examples:

- conjur group members add data/team/devs host:data/apps/myapp
- conjur group members add data/team/devs user:alice@data
- conjur group members add data/team/devs group:data/team/leads`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "group-id", "member")
			if err != nil {
				return err
			}
			id := args[0]

			member, err := parseGroupMember(args[1])
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			if _, err := client.AddGroupMember(id, member); err != nil {
				if isConflict(err) {
					// Not starting with args[1]: the error styling capitalizes
					// the first word, which would mangle the member.
					return fmt.Errorf("group %q already has %s as a member", id, args[1])
				}
				return err
			}

			return groupMemberResult(cmd, id, args[1], "added")
		},
	}
}

func newGroupMembersRemoveCmd(clientFactory groupClientFactoryFunc) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <group-id> <member>",
		Short: "Remove a member from a group",
		Long: `Remove a member from a group.

` + groupMemberHelp + `

Examples:

- conjur group members remove data/team/devs host:data/apps/myapp`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "group-id", "member")
			if err != nil {
				return err
			}
			id := args[0]

			member, err := parseGroupMember(args[1])
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			if _, err := client.RemoveGroupMember(id, member); err != nil {
				return err
			}

			return groupMemberResult(cmd, id, args[1], "removed")
		},
	}
}

func newGroupAnnotationDeleteCmd(clientFactory groupClientFactoryFunc) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <group-id> <key>",
		Short: "Remove an annotation from a group",
		Long: `Remove an annotation from a group.

"conjur group update" can only add or change annotations; this removes one.

Examples:

- conjur group annotation delete data/team/devs owner-team`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "group-id", "key")
			if err != nil {
				return err
			}
			id, key := args[0], args[1]

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			if err := client.DeleteGroupAnnotation(id, key); err != nil {
				return err
			}

			return output.Describe(cmd, map[string]any{"group": id, "annotation": key, "status": "deleted"},
				output.WithDescribeFields(
					output.DescribeField{Label: "Group", Value: id},
					output.DescribeField{Label: "Annotation", Value: key},
					output.DescribeField{Label: "Status", Value: "deleted"},
				))
		},
	}
}

func newGroupCommand(clientFactory groupClientFactoryFunc) *cobra.Command {
	groupCmd := &cobra.Command{
		Use:   "group",
		Short: "Manage groups",
	}

	membersCmd := &cobra.Command{
		Use:   "members",
		Short: "Manage a group's members",
	}
	membersCmd.AddCommand(newGroupMembersListCmd(clientFactory))
	membersCmd.AddCommand(newGroupMembersAddCmd(clientFactory))
	membersCmd.AddCommand(newGroupMembersRemoveCmd(clientFactory))

	annotationCmd := &cobra.Command{
		Use:   "annotation",
		Short: "Manage a group's annotations",
	}
	annotationCmd.AddCommand(newGroupAnnotationDeleteCmd(clientFactory))

	groupCmd.AddCommand(newGroupCreateCmd(clientFactory))
	groupCmd.AddCommand(newGroupGetCmd(clientFactory))
	groupCmd.AddCommand(newGroupListCmd(clientFactory))
	groupCmd.AddCommand(newGroupUpdateCmd(clientFactory))
	groupCmd.AddCommand(newGroupDeleteCmd(clientFactory))
	groupCmd.AddCommand(membersCmd)
	groupCmd.AddCommand(annotationCmd)

	gateGroupCommands(groupCmd)

	return groupCmd
}

func init() {
	cmd := newGroupCommand(groupClientFactory)
	// Registered on an older Self-Hosted too, so invoking it gives the
	// platform error rather than "unknown command", but hidden there so help
	// doesn't offer a command that can't work.
	cmd.Hidden = !capabilityAvailable(clients.LoadConfigOrDefault(), contract.CapabilityGroupsV2)
	rootCmd.AddCommand(cmd)
}
