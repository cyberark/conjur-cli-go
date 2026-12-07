package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-cli-go/pkg/clients"
	"github.com/cyberark/conjur-cli-go/pkg/output"
	"github.com/cyberark/conjur-cli-go/pkg/pagination"
	"github.com/spf13/cobra"
)

// safeClient is the subset of *conjurapi.ClientV2 the safe commands use.
type safeClient interface {
	GrantPermission(conjurapi.PermissionTarget, conjurapi.PermissionGrant) (*conjurapi.Permission, error)
	RevokePermission(conjurapi.PermissionTarget, conjurapi.Subject) error
	ListPermissions(conjurapi.PermissionTarget, *conjurapi.PermissionFilter) (*conjurapi.PermissionResponse, error)
	CreateSafe(safe conjurapi.Safe) (*conjurapi.Safe, error)
	GetSafeExtended(safeType, name string) (*conjurapi.Safe, error)
	ListSafes(filter *conjurapi.SafeFilter) (*conjurapi.SafesResponse, error)
	UpdateSafe(safe conjurapi.Safe) (*conjurapi.Safe, error)
	DeleteSafe(safeType, name string) error
}

type safeClientFactoryFunc func(*cobra.Command) (safeClient, error)

// safeID identifies a safe by its type and name.
type safeID struct {
	Type string
	Name string
}

// safeData is the JSON accepted by --data.
type safeData struct {
	Environment string            `json:"environment"`
	Description string            `json:"description"`
	Annotations map[string]string `json:"annotations"`
}

// safeClientFactory returns an authenticated v2 client for cmd.
func safeClientFactory(cmd *cobra.Command) (safeClient, error) {
	client, err := clients.AuthenticatedConjurV2ClientForCommand(cmd)
	if err != nil {
		return nil, err
	}
	return client, nil
}

// parseSafeID parses raw as <type>/<name>. The name may itself contain
// slashes. It returns an error if either part is missing.
func parseSafeID(raw string) (safeID, error) {
	safeType, name, found := strings.Cut(raw, "/")
	if !found || safeType == "" || name == "" {
		return safeID{}, fmt.Errorf(
			"invalid safe id %q (expected <type>/<name>, for example managed/MySafe)", raw,
		)
	}
	return safeID{Type: safeType, Name: name}, nil
}

// String returns the safe id as <type>/<name>.
func (s safeID) String() string {
	return s.Type + "/" + s.Name
}

// permissionTarget returns the safe as a permission target.
func (s safeID) permissionTarget() conjurapi.PermissionTarget {
	return conjurapi.PermissionTarget{Kind: conjurapi.PermissionKindSafe, Identifier: s.String()}
}

// resolveSafeID returns the safe named by the resource-id positional argument,
// prompting for it under --interactive. It returns an error if the argument is
// missing or not <type>/<name>.
func resolveSafeID(cmd *cobra.Command, args []string) (safeID, error) {
	args, err := requirePositionalArgs(cmd, args, "safe-id")
	if err != nil {
		return safeID{}, err
	}
	return parseSafeID(args[0])
}

// addSafeDataFlag registers the --data flag on cmd. required marks it
// (Required) in the description.
func addSafeDataFlag(cmd *cobra.Command, required bool) {
	usage := `The safe's fields as JSON: {"environment": "...", "description": "...", "annotations": {"key": "value"}}`
	if required {
		usage = "(Required) " + usage
	}
	cmd.Flags().String("data", "", usage)
}

// parseSafeData reads --data into a safe with id. Without --data the fields
// are left unset. It returns an error if --data is given but empty, as an
// unset shell variable would leave it, or is anything but a single JSON
// object, such as null from a missing jq key, so that a script with an unset
// variable fails instead of sending no fields. It also returns an error if
// the JSON is invalid or has a field other than environment, description and
// annotations.
func parseSafeData(cmd *cobra.Command, id safeID) (conjurapi.Safe, error) {
	safe := conjurapi.Safe{Type: id.Type, Name: id.Name}

	raw, err := cmd.Flags().GetString("data")
	if err != nil {
		return conjurapi.Safe{}, err
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		if cmd.Flags().Changed("data") {
			return conjurapi.Safe{}, errors.New("invalid --data: it is empty; pass a JSON object, for example '{}'")
		}
		return safe, nil
	}
	if !strings.HasPrefix(raw, "{") {
		return conjurapi.Safe{}, errors.New("invalid --data: it is not a JSON object; pass a JSON object, for example '{}'")
	}

	var data safeData
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&data); err != nil {
		return conjurapi.Safe{}, fmt.Errorf("invalid --data: %w", err)
	}
	// Decode reads only the first value, so anything after it would be lost.
	if err := decoder.Decode(&json.RawMessage{}); err != io.EOF {
		return conjurapi.Safe{}, errors.New("invalid --data: it has more after the JSON object; pass a single JSON object")
	}

	if err := rejectNullSafeFields(raw); err != nil {
		return conjurapi.Safe{}, err
	}

	safe.Environment = data.Environment
	safe.Description = data.Description
	safe.Annotations = data.Annotations
	return safe, nil
}

// rejectNullSafeFields returns an error if raw, a JSON object already decoded
// into safeData, has a field or an annotation set to null. Decoding turns null
// into an empty string, which update leaves out of the request, so it would
// report success and change nothing, as an unset jq key would.
func rejectNullSafeFields(raw string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return fmt.Errorf("invalid --data: %w", err)
	}
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		if isJSONNull(fields[name]) {
			return fmt.Errorf("invalid --data: %q is null; give it a value or leave it out", name)
		}
	}

	rawAnnotations, ok := fields["annotations"]
	if !ok {
		return nil
	}
	var annotations map[string]json.RawMessage
	if err := json.Unmarshal(rawAnnotations, &annotations); err != nil {
		return fmt.Errorf("invalid --data: %w", err)
	}
	for _, name := range slices.Sorted(maps.Keys(annotations)) {
		if isJSONNull(annotations[name]) {
			return fmt.Errorf("invalid --data: annotation %q is null; give it a value or leave it out", name)
		}
	}
	return nil
}

// isJSONNull reports whether raw is the JSON value null.
func isJSONNull(raw json.RawMessage) bool {
	return string(bytes.TrimSpace(raw)) == "null"
}

// renderSafes writes safes to cmd's output: a table in plain mode, otherwise
// in the selected format.
func renderSafes(cmd *cobra.Command, safes []conjurapi.Safe) error {
	format, isInteractive, err := output.FromContext(cmd)
	if err != nil {
		return err
	}
	if isInteractive || format.Type != output.FormatPlain {
		return output.Emit(cmd, safes)
	}
	return output.PlainList(cmd, safes)
}

// commandContext returns cmd's context, or context.Background if it has none.
func commandContext(cmd *cobra.Command) context.Context {
	if ctx := cmd.Context(); ctx != nil {
		return ctx
	}
	return context.Background()
}

// newSafeCommand returns the safe command with its CRUD and permissions
// subcommands.
func newSafeCommand(clientFactory safeClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "safe",
		Short: "Manage safes (beta)",
		Long: `Manage safes (beta)

Create, get, list, update and delete safes, and manage the permissions on
them.

These commands are in beta. Their flags and output may change in a later
release. They are available only on Idira Secrets Manager, SaaS.

A safe is identified by <type>/<name>, for example managed/MySafe. The name
may contain slashes.

Examples:

- conjur safe create managed/MySafe --data '{"description": "Team safe"}'
- conjur safe get managed/MySafe
- conjur safe list --type managed
- conjur safe delete managed/MySafe
- conjur safe permissions add managed/MySafe -r group:data/team/devs -p read,execute`,
	}

	cmd.AddCommand(newSafeCreateCmd(clientFactory))
	cmd.AddCommand(newSafeGetCmd(clientFactory))
	cmd.AddCommand(newSafeListCmd(clientFactory))
	cmd.AddCommand(newSafeUpdateCmd(clientFactory))
	cmd.AddCommand(newSafeDeleteCmd(clientFactory))
	cmd.AddCommand(newSafePermissionsCmd(clientFactory))
	gateCommandTree(cmd, contract.CapabilitySafesV2, "")

	return cmd
}

// newSafeCreateCmd returns the safe create command.
func newSafeCreateCmd(clientFactory safeClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <safe-id>",
		Short: "Create a safe (beta)",
		Long: `Create a safe (beta)

This command requires a [safe-id] as <type>/<name>. The type is checked by the
server, for example managed or dynamic.

--data optionally sets the safe's environment, description and annotations as
JSON. Any other field is rejected.

Examples:

- conjur safe create managed/MySafe
- conjur safe create managed/team/MySafe --data '{"environment": "prod", "description": "Team safe"}'
- conjur safe create dynamic/MySafe --data '{"annotations": {"owner": "ops"}}' --output json`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := resolveSafeID(cmd, args)
			if err != nil {
				return err
			}

			safe, err := parseSafeData(cmd, id)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			created, err := client.CreateSafe(safe)
			if err != nil {
				return err
			}

			return output.Describe(cmd, created)
		},
	}
	addSafeDataFlag(cmd, false)
	return cmd
}

// newSafeGetCmd returns the safe get command.
func newSafeGetCmd(clientFactory safeClientFactoryFunc) *cobra.Command {
	return &cobra.Command{
		Use:   "get <safe-id>",
		Short: "Get a safe (beta)",
		Long: `Get a safe (beta)

This command requires a [safe-id] as <type>/<name>. It prints the safe,
including the number of secrets it holds.

Examples:

- conjur safe get managed/MySafe
- conjur safe get managed/team/MySafe --output json`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := resolveSafeID(cmd, args)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			safe, err := client.GetSafeExtended(id.Type, id.Name)
			if err != nil {
				return err
			}

			return output.Describe(cmd, safe)
		},
	}
}

// newSafeListCmd returns the safe list command.
func newSafeListCmd(clientFactory safeClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List safes (beta)",
		Long: `List safes (beta)

Lists the safes, optionally only those of one type [--type]. Results above the
server's per-request limit are fetched automatically in multiple requests.

Examples:

- conjur safe list
- conjur safe list --type managed
- conjur safe list --limit -1 --output json`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			safeType, err := cmd.Flags().GetString("type")
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			fetchPage := func(offset, limit int) ([]conjurapi.Safe, error) {
				resp, err := client.ListSafes(&conjurapi.SafeFilter{Limit: limit, Offset: offset, SafeType: safeType})
				if err != nil {
					return nil, err
				}
				if resp == nil {
					return nil, nil
				}
				return resp.Safes, nil
			}

			safes, truncated, pageSize, err := pagination.FetchAll(cmd, commandContext(cmd), fetchPage)
			if err != nil {
				return err
			}
			if safes == nil {
				safes = []conjurapi.Safe{}
			}

			if err := renderSafes(cmd, safes); err != nil {
				return err
			}
			pagination.WarnIfTruncated(cmd, truncated, pageSize)
			return nil
		},
	}
	cmd.Flags().String("type", "", "Lists only safes of this type: static, dynamic or managed")
	pagination.AddListFlags(cmd)
	return cmd
}

// newSafeUpdateCmd returns the safe update command.
func newSafeUpdateCmd(clientFactory safeClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <safe-id>",
		Short: "Update a safe's fields (beta)",
		Long: `Update a safe's fields (beta)

This command requires a [safe-id] as <type>/<name> and the fields to change
as JSON [--data].

Only the fields in --data change: a field you leave out keeps its value, and
the annotations in --data are merged into the safe's existing ones. Update
cannot clear a field or remove an annotation. --data must be a single JSON
object, so an empty value or null is refused. The type and name cannot be
changed.

Examples:

- conjur safe update managed/MySafe --data '{"environment": "prod", "description": "Team safe"}'
- conjur safe update managed/MySafe --data '{"annotations": {"owner": "ops"}}'`,
		SilenceUsage: true,
		PreRunE:      requireFlagsAfterPrompt("data"),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := resolveSafeID(cmd, args)
			if err != nil {
				return err
			}

			safe, err := parseSafeData(cmd, id)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			updated, err := client.UpdateSafe(safe)
			if err != nil {
				return err
			}

			return output.Describe(cmd, updated)
		},
	}
	addSafeDataFlag(cmd, true)
	return cmd
}

// newSafeDeleteCmd returns the safe delete command.
func newSafeDeleteCmd(clientFactory safeClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <safe-id>",
		Short: "Delete a safe (beta)",
		Long: `Delete a safe (beta)

This command requires a [safe-id] as <type>/<name>.

Asks for confirmation first; pass --force to skip it, which is required when
no terminal is available. If the safe still holds secrets, or the service does
not report how many it holds, delete refuses; --force also skips that check
and deletes the safe together with its secrets.

The secrets check is made in a separate request before the delete, so it is
not a guarantee: a secret added in between is deleted with the safe.

Examples:

- conjur safe delete managed/MySafe
- conjur safe delete managed/MySafe --force`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := resolveSafeID(cmd, args)
			if err != nil {
				return err
			}

			force, err := cmd.Flags().GetBool("force")
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			if !force {
				safe, err := client.GetSafeExtended(id.Type, id.Name)
				if err != nil {
					return err
				}
				// Deleting a safe deletes its secrets, so without a count the
				// safe is kept, as if it held some.
				if safe == nil || safe.SecretsCount == nil {
					return fmt.Errorf(
						"cannot tell whether safe %q holds secrets: the service did not report a count; pass --force to delete the safe with any secrets it holds",
						id.String(),
					)
				}
				if *safe.SecretsCount > 0 {
					return fmt.Errorf(
						"safe %q holds %d secret(s); delete them first, or pass --force to delete the safe with its secrets",
						id.String(), *safe.SecretsCount,
					)
				}
			}

			// Asked after the secrets check, so a deletion that will be refused
			// is not confirmed first. --force skips the confirmation as well.
			if err := confirmDelete(cmd, fmt.Sprintf("safe '%s'", id.String())); err != nil {
				return err
			}

			if err := client.DeleteSafe(id.Type, id.Name); err != nil {
				return err
			}

			result := map[string]any{"type": id.Type, "name": id.Name, "status": "deleted"}
			return output.Describe(cmd, result,
				output.WithDescribeFields(
					output.DescribeField{Label: "Safe", Value: id.String()},
					output.DescribeField{Label: "Status", Value: "deleted"},
				))
		},
	}
	cmd.Flags().Bool("force", false, "Delete without asking for confirmation, even if the safe still holds secrets. Required when no terminal is available.")
	return cmd
}

// newSafePermissionsCmd returns the safe permissions command with its add,
// remove and list subcommands.
func newSafePermissionsCmd(clientFactory safeClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "permissions",
		Short: "Manage the permissions on a safe (beta)",
		Long: `Manage the permissions on a safe (beta)

Add, remove and list the permissions roles hold on a safe. These are the same
permissions as 'conjur permission' with -k safe.

Examples:

- conjur safe permissions add managed/MySafe -r group:data/team/devs -p read,execute
- conjur safe permissions remove managed/MySafe -r group:data/team/devs
- conjur safe permissions list managed/MySafe`,
	}

	cmd.AddCommand(newSafePermissionsAddCmd(clientFactory))
	cmd.AddCommand(newSafePermissionsRemoveCmd(clientFactory))
	cmd.AddCommand(newSafePermissionsListCmd(clientFactory))
	gateCommandTree(cmd, contract.CapabilityPermissionsV2, "")

	return cmd
}

// newSafePermissionsAddCmd returns the safe permissions add command.
func newSafePermissionsAddCmd(clientFactory safeClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add <safe-id>",
		Short: "Grant a role privileges on a safe (beta)",
		Long: `Grant a role privileges on a safe (beta)

This command requires a [safe-id] as <type>/<name>, the role receiving the
permission [-r|--role] as kind:id, and one or more privileges [-p|--privilege].

Give the role's full path, for example group:data/team/devs.

Adding is not idempotent: if the role already has a permission on the safe,
it fails with a conflict and the existing privileges are left unchanged.

Examples:

- conjur safe permissions add managed/MySafe -r group:data/team/devs -p read
- conjur safe permissions add managed/MySafe -r group:data/team/devs -p read,execute
- conjur safe permissions add managed/MySafe -r user:alice -p execute --output json`,
		SilenceUsage: true,
		PreRunE:      requireFlagsAfterPrompt("role", "privilege"),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := resolveSafeID(cmd, args)
			if err != nil {
				return err
			}
			target := id.permissionTarget()

			role, err := cmd.Flags().GetString("role")
			if err != nil {
				return err
			}
			requested, err := cmd.Flags().GetStringSlice("privilege")
			if err != nil {
				return err
			}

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
			// safe is added, as permissions remove shows it; Permission's href is
			// never sent, so the fields are named explicitly.
			result := map[string]any{
				"resource":   map[string]string{"kind": string(target.Kind), "id": target.Identifier},
				"subject":    perm.Subject,
				"privileges": perm.Privileges,
			}
			return output.Describe(cmd, result,
				output.WithDescribeFields(
					output.DescribeField{Label: "Safe", Value: target.Identifier},
					output.DescribeField{Label: "Role", Value: perm.Subject.Kind + ":" + perm.Subject.Id},
					output.DescribeField{Label: "Privileges", Value: strings.Join(perm.Privileges, ", ")},
				))
		},
	}

	cmd.Flags().StringP("role", "r", "", "(Required) The role the permission belongs to, as kind:id with the "+
		"role's full path (for example group:data/team/devs)")
	cmd.Flags().StringSliceP("privilege", "p", nil, "(Required) Privilege to grant, repeatable or comma-separated")
	return cmd
}

// newSafePermissionsRemoveCmd returns the safe permissions remove command.
func newSafePermissionsRemoveCmd(clientFactory safeClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <safe-id>",
		Short: "Revoke a role's permission on a safe (beta)",
		Long: `Revoke a role's permission on a safe (beta)

This command requires a [safe-id] as <type>/<name> and the role whose
permission is removed [-r|--role] as kind:id. All of the role's privileges on
the safe are revoked.

Removing a permission the role does not hold succeeds.

Examples:

- conjur safe permissions remove managed/MySafe -r group:data/team/devs
- conjur safe permissions remove managed/MySafe -r user:alice`,
		SilenceUsage: true,
		PreRunE:      requireFlagsAfterPrompt("role"),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := resolveSafeID(cmd, args)
			if err != nil {
				return err
			}
			target := id.permissionTarget()

			role, err := cmd.Flags().GetString("role")
			if err != nil {
				return err
			}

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
					output.DescribeField{Label: "Safe", Value: target.Identifier},
					output.DescribeField{Label: "Role", Value: subject.Kind + ":" + subject.Id},
					output.DescribeField{Label: "Status", Value: "revoked"},
				))
		},
	}
	cmd.Flags().StringP("role", "r", "", "(Required) The role the permission belongs to, as kind:id with the "+
		"role's full path (for example group:data/team/devs)")
	return cmd
}

// newSafePermissionsListCmd returns the safe permissions list command.
func newSafePermissionsListCmd(clientFactory safeClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list <safe-id>",
		Short: "List the permissions on a safe (beta)",
		Long: `List the permissions on a safe (beta)

This command requires a [safe-id] as <type>/<name>. It lists every role holding
a permission on the safe, with its privileges. Results above the server's
per-request limit are fetched automatically in multiple requests.

Examples:

- conjur safe permissions list managed/MySafe
- conjur safe permissions list managed/MySafe --output json`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := resolveSafeID(cmd, args)
			if err != nil {
				return err
			}
			target := id.permissionTarget()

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

			perms, truncated, pageSize, err := pagination.FetchAll(cmd, commandContext(cmd), fetchPage)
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
	// -o stays --output, as in conjur permission list.
	pagination.AddListFlagsKeepingOutputShorthand(cmd)
	return cmd
}

func init() {
	cmd := newSafeCommand(safeClientFactory)
	hideUnlessAvailable(cmd, contract.CapabilitySafesV2)
	rootCmd.AddCommand(cmd)
}
