package cmd

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-cli-go/pkg/clients"
	"github.com/cyberark/conjur-cli-go/pkg/output"
	"github.com/cyberark/conjur-cli-go/pkg/pagination"
	"github.com/spf13/cobra"
)

// permissionClient is the subset of *conjurapi.ClientV2 the permission
// commands need, so tests can inject a fake.
type permissionClient interface {
	GrantPermission(conjurapi.PermissionTarget, conjurapi.PermissionGrant) (*conjurapi.Permission, error)
	RevokePermission(conjurapi.PermissionTarget, conjurapi.Subject) error
	ListPermissions(conjurapi.PermissionTarget, *conjurapi.PermissionFilter) (*conjurapi.PermissionResponse, error)
}

type permissionClientFactoryFunc func(*cobra.Command) (permissionClient, error)

// permissionClientFactory returns an authenticated v2 client for cmd.
func permissionClientFactory(cmd *cobra.Command) (permissionClient, error) {
	client, err := clients.AuthenticatedConjurV2ClientForCommand(cmd)
	if err != nil {
		return nil, err
	}
	return client, nil
}

func newPermissionCommand(clientFactory permissionClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "permission",
		Short: "Manage permissions on a resource (beta)",
		Long: `Manage permissions on a resource (beta)

Grant, revoke and list the permissions a role holds on a branch, group,
safe or workload. A safe's resource id is <type>/<name>, for example
managed/MySafe.

These commands use the beta v2 permissions API. Their flags and output may
change in a later release. They are available only on Idira Secrets Manager,
SaaS.

Supported kinds: ` + strings.Join(conjurapi.SupportedPermissionKindNames(), ", ") + `

Examples:

- conjur permission grant data/team -k branch -r group:data/team/devs -p read,update
- conjur permission revoke data/team -k branch -r group:data/team/devs
- conjur permission list data/team -k branch
- conjur permission list managed/MySafe -k safe`,
	}

	cmd.AddCommand(newPermissionGrantCmd(clientFactory))
	cmd.AddCommand(newPermissionRevokeCmd(clientFactory))
	cmd.AddCommand(newPermissionListCmd(clientFactory))
	gateCommandTree(cmd, contract.CapabilityPermissionsV2, "")

	return cmd
}

func newPermissionGrantCmd(clientFactory permissionClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "grant <resource-id>",
		Short: "Grant a role privileges on a resource (beta)",
		Long: `Grant a role privileges on a resource (beta)

This command requires a [resource-id], the resource kind [-k|--kind], the role
receiving the permission [-r|--role] as kind:id, and one or more privileges
[-p|--privilege].

The role id is the role's full path, for example group:data/team/devs.

Granting is not idempotent: if the role already has a permission on the
resource, the grant fails with a conflict and the existing privileges are left
unchanged. To change them, revoke the permission and grant it again.

Examples:

- conjur permission grant data/team -k branch -r group:data/team/devs -p read
- conjur permission grant data/team -k branch -r group:data/team/devs -p read,update,create
- conjur permission grant data/team/devs -k group -r group:data/team/ops -p read
- conjur permission grant data/team/app -k workload -r group:data/team/devs -p read -p update
- conjur permission grant managed/MySafe -k safe -r group:data/team/devs -p read,execute`,
		SilenceUsage: true,
		PreRunE:      requireFlagsAfterPrompt("role", "privilege", "kind"),
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "resource-id")
			if err != nil {
				return err
			}

			kind, err := cmd.Flags().GetString("kind")
			if err != nil {
				return err
			}
			role, err := cmd.Flags().GetString("role")
			if err != nil {
				return err
			}
			requested, err := cmd.Flags().GetStringSlice("privilege")
			if err != nil {
				return err
			}

			if args[0] == "" {
				return errors.New("Must specify a resource identifier")
			}
			target := conjurapi.PermissionTarget{Kind: conjurapi.PermissionKind(kind), Identifier: args[0]}

			// A bare id is rejected rather than defaulted: safes accept more than
			// one grantee kind, so guessing could pick the wrong role.
			role = strings.TrimSpace(role)
			if role == "" {
				return errors.New("Must specify --role")
			}
			// Cut at the first colon only: a role id may itself contain colons.
			roleKind, roleID, found := strings.Cut(role, ":")
			roleKind, roleID = strings.TrimSpace(roleKind), strings.TrimSpace(roleID)
			if !found || roleKind == "" || roleID == "" {
				return fmt.Errorf("invalid --role %q (expected kind:id, for example group:data/team/devs)", role)
			}

			privileges := make([]string, 0, len(requested))
			for _, p := range requested {
				p = strings.TrimSpace(p)
				if p == "" {
					continue
				}
				if !slices.Contains(privileges, p) {
					privileges = append(privileges, p)
				}
			}
			if len(privileges) == 0 {
				return errors.New("Must specify at least one --privilege")
			}

			grant := conjurapi.PermissionGrant{
				Subject:    conjurapi.Subject{Id: roleID, Kind: roleKind},
				Privileges: privileges,
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			perm, err := client.GrantPermission(target, grant)
			if err != nil {
				return err
			}
			if perm == nil {
				return errors.New("the service returned no permission for the grant")
			}

			// The service answers with the subject and privileges only, so the
			// resource is added, as revoke shows it; Permission's href is never
			// sent, so the fields are named explicitly.
			result := map[string]any{
				"resource":   map[string]string{"kind": string(target.Kind), "id": target.Identifier},
				"subject":    perm.Subject,
				"privileges": perm.Privileges,
			}
			return output.Describe(cmd, result,
				output.WithDescribeFields(
					output.DescribeField{Label: "Resource", Value: string(target.Kind) + ":" + target.Identifier},
					output.DescribeField{Label: "Role", Value: perm.Subject.Kind + ":" + perm.Subject.Id},
					output.DescribeField{Label: "Privileges", Value: strings.Join(perm.Privileges, ", ")},
				))
		},
	}

	cmd.Flags().StringP("role", "r", "", "(Required) The role the permission belongs to, as kind:id with the "+
		"role's full path (for example group:data/team/devs). Allowed kinds depend on the resource kind")
	cmd.Flags().StringSliceP("privilege", "p", nil, "(Required) Privilege to grant, repeatable or comma-separated. "+
		"Valid values depend on the resource kind")
	cmd.Flags().StringP("kind", "k", "", "(Required) The kind of resource to manage permissions on, one of: "+
		strings.Join(conjurapi.SupportedPermissionKindNames(), " | "))
	return cmd
}

func newPermissionRevokeCmd(clientFactory permissionClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "revoke <resource-id>",
		Short: "Revoke a role's permission on a resource (beta)",
		Long: `Revoke a role's permission on a resource (beta)

This command requires a [resource-id], the resource kind [-k|--kind] and the
role whose permission is removed [-r|--role] as kind:id. All of the role's
privileges on the resource are revoked.

Revoking a permission the role does not hold succeeds.

The role id is the role's full path, for example group:data/team/devs.

Examples:

- conjur permission revoke data/team -k branch -r group:data/team/devs
- conjur permission revoke data/team/devs -k group -r group:data/team/ops
- conjur permission revoke data/team/app -k workload -r group:data/team/devs
- conjur permission revoke managed/MySafe -k safe -r group:data/team/devs`,
		SilenceUsage: true,
		PreRunE:      requireFlagsAfterPrompt("role", "kind"),
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "resource-id")
			if err != nil {
				return err
			}

			kind, err := cmd.Flags().GetString("kind")
			if err != nil {
				return err
			}
			role, err := cmd.Flags().GetString("role")
			if err != nil {
				return err
			}

			if args[0] == "" {
				return errors.New("Must specify a resource identifier")
			}
			target := conjurapi.PermissionTarget{Kind: conjurapi.PermissionKind(kind), Identifier: args[0]}

			// A bare id is rejected rather than defaulted: safes accept more than
			// one grantee kind, so guessing could pick the wrong role.
			role = strings.TrimSpace(role)
			if role == "" {
				return errors.New("Must specify --role")
			}
			// Cut at the first colon only: a role id may itself contain colons.
			roleKind, roleID, found := strings.Cut(role, ":")
			roleKind, roleID = strings.TrimSpace(roleKind), strings.TrimSpace(roleID)
			if !found || roleKind == "" || roleID == "" {
				return fmt.Errorf("invalid --role %q (expected kind:id, for example group:data/team/devs)", role)
			}
			subject := conjurapi.Subject{Id: roleID, Kind: roleKind}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			if err := client.RevokePermission(target, subject); err != nil {
				return err
			}

			result := map[string]any{
				"resource": map[string]string{"kind": string(target.Kind), "id": target.Identifier},
				"subject":  subject,
				"status":   "revoked",
			}
			return output.Describe(cmd, result,
				output.WithDescribeFields(
					output.DescribeField{Label: "Resource", Value: string(target.Kind) + ":" + target.Identifier},
					output.DescribeField{Label: "Role", Value: subject.Kind + ":" + subject.Id},
					output.DescribeField{Label: "Status", Value: "revoked"},
				))
		},
	}

	cmd.Flags().StringP("role", "r", "", "(Required) The role the permission belongs to, as kind:id with the "+
		"role's full path (for example group:data/team/devs). Allowed kinds depend on the resource kind")
	cmd.Flags().StringP("kind", "k", "", "(Required) The kind of resource to manage permissions on, one of: "+
		strings.Join(conjurapi.SupportedPermissionKindNames(), " | "))
	return cmd
}

func newPermissionListCmd(clientFactory permissionClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list <resource-id>",
		Short: "List the permissions on a resource (beta)",
		Long: `List the permissions on a resource (beta)

This command requires a [resource-id] and the resource kind [-k|--kind]. It
lists every role holding a permission on the resource, with its privileges.

Results above the server's per-request limit are fetched automatically in
multiple requests.

Examples:

- conjur permission list data/team -k branch
- conjur permission list data/team/devs -k group --output json
- conjur permission list data/team/app -k workload --limit -1
- conjur permission list managed/MySafe -k safe --output json`,
		SilenceUsage: true,
		PreRunE:      requireFlagsAfterPrompt("kind"),
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "resource-id")
			if err != nil {
				return err
			}

			kind, err := cmd.Flags().GetString("kind")
			if err != nil {
				return err
			}

			if args[0] == "" {
				return errors.New("Must specify a resource identifier")
			}
			target := conjurapi.PermissionTarget{Kind: conjurapi.PermissionKind(kind), Identifier: args[0]}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			fetchPage := func(offset, limit int) ([]conjurapi.Permission, error) {
				resp, err := client.ListPermissions(target, &conjurapi.PermissionFilter{Limit: limit, Offset: offset})
				if err != nil {
					return nil, err
				}
				if resp == nil {
					return nil, nil
				}
				return resp.Permission, nil
			}

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}

			perms, truncated, pageSize, err := pagination.FetchAll(cmd, ctx, fetchPage)
			if err != nil {
				return err
			}
			if err := renderPermissions(cmd, perms); err != nil {
				return err
			}

			pagination.WarnIfTruncated(cmd, truncated, pageSize)
			return nil
		},
	}

	cmd.Flags().StringP("kind", "k", "", "(Required) The kind of resource to manage permissions on, one of: "+
		strings.Join(conjurapi.SupportedPermissionKindNames(), " | "))
	pagination.AddListFlagsKeepingOutputShorthand(cmd)

	return cmd
}

func init() {
	cmd := newPermissionCommand(permissionClientFactory)
	hideUnlessAvailable(cmd, contract.CapabilityPermissionsV2)
	rootCmd.AddCommand(cmd)
}
