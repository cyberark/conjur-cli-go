package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	api "github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-cli-go/pkg/clients"
	"github.com/cyberark/conjur-cli-go/pkg/output"
	"github.com/cyberark/conjur-cli-go/pkg/pagination"
	"github.com/spf13/cobra"
)

// workloadClient is the subset of conjurapi.ClientV2 the workload commands
// use.
type workloadClient interface {
	CreateWorkload(workload api.Workload) ([]byte, error)
	GetWorkload(identifier string) (*api.Workload, error)
	ListWorkloads(filter *api.WorkloadFilter) (*api.WorkloadListResponse, error)
	UpdateWorkload(identifier string, update api.WorkloadFields) (*api.Workload, error)
	DeleteWorkload(identifier string) ([]byte, error)
	ListAuthnDescriptors(identifier string) (*api.AuthnDescriptorListResponse, error)
	AddAuthnDescriptor(identifier string, descriptor api.AuthnDescriptor) (*api.AuthnDescriptor, error)
	DeleteAuthnDescriptor(identifier string, descriptor api.AuthnDescriptor) error
}

type workloadClientFactoryFunc func(*cobra.Command) (workloadClient, error)

// workloadConfig is a test-overridable seam for the profile
// requireWorkloadPlatform checks.
var workloadConfig = func() (api.Config, error) {
	return clients.LoadAndValidateConjurConfig(0)
}

var errWorkloadSelfHosted = errors.New("conjur workload is not supported on Self-Hosted: " +
	"workloads require Idira Secrets Manager, SaaS. On Self-Hosted, define hosts in policy with 'conjur policy load'")

// apiKeyDescriptorType is the one authn descriptor type with no service ID.
const apiKeyDescriptorType = "api_key"

func workloadClientFactory(cmd *cobra.Command) (workloadClient, error) {
	client, err := clients.AuthenticatedConjurV2ClientForCommand(cmd)
	if err != nil {
		return nil, err
	}
	return client, nil
}

// requireWorkloadPlatform fails unless the active profile can reach the
// workload API: with errWorkloadSelfHosted on a Self-Hosted profile, since
// the capability registry marks that API SaaS-only, and otherwise with the
// SDK's own reason, such as an API this SDK release doesn't enable yet.
//
// conjurapi refuses workload calls on Self-Hosted as well, but only once a
// client exists, so a Self-Hosted user would first be asked to log in.
// Checking here, before the client is built, decides it locally: the
// request never reaches a server that would answer with a 404.
func requireWorkloadPlatform() error {
	config, err := workloadConfig()
	if err != nil {
		return err
	}
	if capabilityAvailable(config, contract.CapabilityWorkloadV2) {
		return nil
	}
	if !config.IsSaaS() {
		return errWorkloadSelfHosted
	}
	noVersion := func() (string, error) { return config.ServerVersion, nil }
	return fmt.Errorf("conjur workload: %w", contract.CheckCapability(contract.CapabilityWorkloadV2, true, noVersion))
}

// gateWorkloadCommands runs requireWorkloadPlatform ahead of every runnable
// command under cmd. It goes in PreRunE rather than RunE so it fires before
// required-flag validation and prompting: a Self-Hosted user who omits
// --data gets the platform error, not a "required flag" one.
func gateWorkloadCommands(cmd *cobra.Command) {
	for _, c := range cmd.Commands() {
		gateWorkloadCommands(c)
	}
	if cmd.RunE == nil {
		return
	}
	preRunE := cmd.PreRunE
	cmd.PreRunE = func(cmd *cobra.Command, args []string) error {
		if err := requireWorkloadPlatform(); err != nil {
			return err
		}
		if preRunE != nil {
			return preRunE(cmd, args)
		}
		return nil
	}
}

// splitWorkloadID splits a fully-qualified workload ID, <branch>/<name>, at
// its last "/". The branch may itself be nested (data/apps/team); the name
// may not contain "/".
//
// The ID is the same string on every verb: the server addresses a workload
// as <branch>/<name>, so what create takes is exactly what get, update and
// delete take afterwards. An unqualified name is rejected rather than
// defaulted onto a branch, since a workload's branch decides who can manage
// it and guessing wrong would create it somewhere the user didn't intend.
func splitWorkloadID(id string) (branch, name string, err error) {
	for _, segment := range strings.Split(id, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return "", "", fmt.Errorf("invalid workload-id %q: segments must not be empty, \".\", or \"..\"", id)
		}
	}
	i := strings.LastIndex(id, "/")
	if i < 0 {
		return "", "", fmt.Errorf("invalid workload-id %q: it has no branch. Pass the fully-qualified ID <branch>/<name>, e.g. data/%s", id, id)
	}
	return id[:i], id[i+1:], nil
}

// workloadIDArg resolves and validates the single positional workload-id
// every single-target workload verb takes.
func workloadIDArg(cmd *cobra.Command, args []string) (string, error) {
	args, err := requirePositionalArgs(cmd, args, "workload-id")
	if err != nil {
		return "", err
	}
	if _, _, err := splitWorkloadID(args[0]); err != nil {
		return "", err
	}
	return args[0], nil
}

// decodeWorkloadData parses a --data payload into v, rejecting fields v
// doesn't have so a misspelled key fails instead of being silently dropped.
func decodeWorkloadData(data string, v any) error {
	decoder := json.NewDecoder(strings.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(v); err != nil {
		return fmt.Errorf("failed to parse --data JSON: %w", err)
	}
	// More() is false before a stray ] or }, so require a clean EOF instead.
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("failed to parse --data JSON: unexpected data after the top-level object")
	}
	return nil
}

// redactAuthnDescriptors returns a copy of descriptors safe to render. The
// server returns an api_key descriptor's API key in its data when the
// descriptor is added, and the reflection-built report would print it, so that
// data is dropped; the key is retrieved explicitly with
// 'conjur host rotate-api-key'.
func redactAuthnDescriptors(descriptors []api.AuthnDescriptor) []api.AuthnDescriptor {
	if descriptors == nil {
		return nil
	}
	redacted := slices.Clone(descriptors)
	for i := range redacted {
		if redacted[i].Type == apiKeyDescriptorType {
			redacted[i].Data = nil
		}
	}
	return redacted
}

// workloadListEmit renders a list result. An omitted --output and an
// explicit --output plain both give the plain table, since a new command
// has no pre-existing default to preserve (ADR 0001); every other format
// goes through Emit. An empty result renders as an empty list, not null,
// and the plain table says so instead of printing nothing. noun names the
// items in that message, e.g. "workloads".
func workloadListEmit[T any](cmd *cobra.Command, items []T, noun string) error {
	if items == nil {
		items = []T{}
	}
	format, isInteractive, err := output.FromContext(cmd)
	if err != nil {
		return err
	}
	if isInteractive || format.Type != output.FormatPlain {
		return output.Emit(cmd, items)
	}
	if len(items) == 0 {
		cmd.Printf("No %s found.\n", noun)
		return nil
	}
	return output.PlainList(cmd, items)
}

func newWorkloadCommand(clientFactory workloadClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "workload",
		Short: "Manage workloads (Idira Secrets Manager, SaaS only)",
		Long: `Manage workloads in Idira Secrets Manager, SaaS.

A workload is identified by its fully-qualified ID, <branch>/<name>, for
example data/apps/my-app. Every command that targets one workload takes that
ID as its first argument.

These commands are not available on Self-Hosted. Workloads can still be
defined in policy with 'conjur policy load'.

Examples:
- conjur workload create data/apps/my-app
- conjur workload authn-descriptor add data/apps/my-app --type api_key
- conjur workload get data/apps/my-app
- conjur workload list
- conjur workload authn-descriptor list data/apps/my-app`,
	}

	cmd.AddCommand(newCreateWorkloadCmd(clientFactory))
	cmd.AddCommand(newGetWorkloadCmd(clientFactory))
	cmd.AddCommand(newListWorkloadsCmd(clientFactory))
	cmd.AddCommand(newUpdateWorkloadCmd(clientFactory))
	cmd.AddCommand(newDeleteWorkloadCmd(clientFactory))

	authnDescriptorCmd := newAuthnDescriptorCmd()
	cmd.AddCommand(authnDescriptorCmd)
	authnDescriptorCmd.AddCommand(newAddAuthnDescriptorCmd(clientFactory))
	authnDescriptorCmd.AddCommand(newRemoveAuthnDescriptorCmd(clientFactory))
	authnDescriptorCmd.AddCommand(newListAuthnDescriptorsCmd(clientFactory))

	gateWorkloadCommands(cmd)

	return cmd
}

func newCreateWorkloadCmd(clientFactory workloadClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <workload-id>",
		Short: "Create a workload",
		Long: `Create a workload.

The workload's branch and name come from <workload-id>, split at its last
"/": data/apps/my-app creates my-app in branch data/apps. --data optionally
carries the rest of the workload as a JSON object: "type" (defaults to
"other"), "subtype" (only for the kubernetes type: gke, openshift, eks or
aks) and "annotations". If --data also sets "name" or "branch", they must
match <workload-id>.

A new workload has no authn descriptors, so it can't authenticate until one
is added with 'conjur workload authn-descriptor add'. An api_key
descriptor's API key is never shown. To get one, run
'conjur host rotate-api-key --id <workload-id>'.

Examples:
- conjur workload create data/apps/my-app
- conjur workload create data/apps/my-app --data '{"type": "kubernetes", "subtype": "eks", "annotations": {"team": "platform"}}'`,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := workloadIDArg(cmd, args)
			if err != nil {
				return err
			}
			branch, name, _ := splitWorkloadID(id)

			var workload api.Workload
			if cmd.Flags().Changed("data") {
				data, err := cmd.Flags().GetString("data")
				if err != nil {
					return err
				}
				var attributes map[string]json.RawMessage
				if json.Unmarshal([]byte(data), &attributes) == nil {
					if _, ok := attributes["authn_descriptors"]; ok {
						return errors.New(`invalid --data: "authn_descriptors" can't be set on create; add them afterwards with 'conjur workload authn-descriptor add'`)
					}
				}
				if err := decodeWorkloadData(data, &workload); err != nil {
					return err
				}
			}

			if workload.Name != "" && workload.Name != name {
				return fmt.Errorf("conflicting name: --data sets \"name\" to %q, but workload-id %q names %q", workload.Name, id, name)
			}
			if workload.Branch != "" && workload.Branch != branch {
				return fmt.Errorf("conflicting branch: --data sets \"branch\" to %q, but workload-id %q is in branch %q", workload.Branch, id, branch)
			}
			workload.Name, workload.Branch = name, branch

			// api.Workload doubles as the read-back type, so it also carries
			// attributes only the server sets; the unknown-field check alone
			// would let them through.
			for key, value := range map[string]string{
				"created_at":      workload.CreatedAt,
				"identity_source": workload.IdentitySource,
			} {
				if value != "" {
					return fmt.Errorf("invalid --data: %q is set by the server", key)
				}
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			body, err := client.CreateWorkload(workload)
			if err != nil {
				return err
			}

			// The create response is the workload as the server has it.
			var created api.Workload
			if err := json.Unmarshal(body, &created); err != nil {
				return fmt.Errorf("workload %q was created, but the response couldn't be read: %w", id, err)
			}

			return output.Describe(cmd, created)
		},
	}

	cmd.Flags().String("data", "", `The workload's type, subtype and annotations as a JSON object, e.g. {"type": "kubernetes", "subtype": "eks"}`)

	return cmd
}

func newGetWorkloadCmd(clientFactory workloadClientFactoryFunc) *cobra.Command {
	return &cobra.Command{
		Use:   "get <workload-id>",
		Short: "Get a workload",
		Long: `Get a workload, including the attributes the server fills in.

Examples:
- conjur workload get data/apps/my-app
- conjur workload get data/apps/my-app --output json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := workloadIDArg(cmd, args)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			workload, err := client.GetWorkload(id)
			if err != nil {
				return err
			}

			return output.Describe(cmd, *workload)
		},
	}
}

func newListWorkloadsCmd(clientFactory workloadClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List workloads",
		Long: `List workloads.

Results above the server's per-request limit are fetched automatically in
multiple requests.

Examples:
- conjur workload list
- conjur workload list --limit -1 --output json
- conjur workload list --limit 50 --offset 100`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := cobra.NoArgs(cmd, args); err != nil {
				cmd.Help()
				return err
			}

			// The SDK leaves a non-positive offset off the request, so a
			// negative one would restart at 0 and repeat rows across pages.
			offset, err := cmd.Flags().GetInt("offset")
			if err != nil {
				return err
			}
			if offset < 0 {
				return errors.New("invalid --offset: it must be 0 or a positive integer")
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}

			// The server may cap a page below the size asked for. A short page
			// reads to pagination.Fetch as the end of the data, so keep asking
			// until the page is full or the server's total is reached, rather
			// than silently stopping at the cap. A response without a total
			// (count 0) is trusted only once it comes back empty.
			fetchPage := func(offset, limit int) ([]api.Workload, error) {
				var items []api.Workload
				for len(items) < limit {
					page, err := client.ListWorkloads(&api.WorkloadFilter{
						Offset: offset + len(items),
						Limit:  limit - len(items),
					})
					if err != nil {
						return nil, err
					}
					items = append(items, page.Workloads...)
					if len(page.Workloads) == 0 || (page.Count > 0 && offset+len(items) >= page.Count) {
						break
					}
				}
				return items, nil
			}

			workloads, truncated, pageSize, err := pagination.FetchAll(cmd, ctx, fetchPage)
			if err != nil {
				return err
			}

			if err := workloadListEmit(cmd, workloads, "workloads"); err != nil {
				return err
			}

			pagination.WarnIfTruncated(cmd, truncated, pageSize)
			return nil
		},
	}

	pagination.AddListFlags(cmd)

	return cmd
}

func newUpdateWorkloadCmd(clientFactory workloadClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <workload-id>",
		Short: "Update a workload",
		Long: `Update a workload's annotations.

--data is a JSON object with "annotations", which merge into the existing
ones: a key left out keeps its value, so this can't remove an annotation.
A workload's name, branch and type can't be changed, and neither can its
authn descriptors here: use 'workload authn-descriptor add' and 'remove'.

Examples:
- conjur workload update data/apps/my-app --data '{"annotations": {"team": "platform"}}'`,
		PreRunE: requireFlagsAfterPrompt("data"),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := workloadIDArg(cmd, args)
			if err != nil {
				return err
			}

			data, err := cmd.Flags().GetString("data")
			if err != nil {
				return err
			}

			// Decoded into a map first to tell which attributes were set at
			// all, so the fixed ones get a clear message.
			var attributes map[string]json.RawMessage
			if err := json.Unmarshal([]byte(data), &attributes); err != nil {
				return fmt.Errorf("failed to parse --data JSON: %w", err)
			}
			for _, fixed := range []string{"name", "branch", "type"} {
				if _, ok := attributes[fixed]; ok {
					return fmt.Errorf("invalid --data: %q can't be changed; a workload's name, branch and type are fixed", fixed)
				}
			}
			if _, ok := attributes["authn_descriptors"]; ok {
				return errors.New(`invalid --data: "authn_descriptors" can't be changed here; use 'conjur workload authn-descriptor add' and 'remove'`)
			}
			if len(attributes) == 0 {
				return errors.New(`nothing to update: --data must set "annotations"`)
			}

			var update api.WorkloadFields
			if err := decodeWorkloadData(data, &update); err != nil {
				return err
			}

			// Every WorkloadFields attribute is omitempty, so a null or empty
			// value - or a key matched case-insensitively by encoding/json -
			// would decode fine and then be left off the request, turning the
			// update into a silent no-op. Re-encode and require every key the
			// user set to survive under its own name.
			sent, err := json.Marshal(update)
			if err != nil {
				return err
			}
			var sentAttributes map[string]json.RawMessage
			if err := json.Unmarshal(sent, &sentAttributes); err != nil {
				return err
			}
			for key := range attributes {
				if _, ok := sentAttributes[key]; !ok {
					return fmt.Errorf(`invalid --data: %q would not change anything: attribute names are lowercase, and values can't be null or empty`, key)
				}
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			workload, err := client.UpdateWorkload(id, update)
			if err != nil {
				return err
			}

			return output.Describe(cmd, *workload)
		},
	}

	cmd.Flags().String("data", "", `(Required) The annotations to set, as a JSON object, e.g. {"annotations": {"team": "platform"}}`)

	return cmd
}

func newDeleteWorkloadCmd(clientFactory workloadClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <workload-id>",
		Short: "Delete a workload",
		Long: `Delete a workload.

Deleting a workload also deletes its authn descriptors, so its API key
stops working, and everything the workload owns, such as a policy it owns
and the secrets in it. It can't be undone.

Asks for confirmation first; pass --force to skip it, which is required when
no terminal is available.

Examples:
- conjur workload delete data/apps/my-app
- conjur workload delete data/apps/my-app --force`,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := workloadIDArg(cmd, args)
			if err != nil {
				return err
			}

			if err := confirmDelete(cmd, fmt.Sprintf("workload '%s'", id)); err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			if _, err := client.DeleteWorkload(id); err != nil {
				return err
			}

			return output.Describe(cmd, map[string]any{"id": id, "status": "deleted"},
				output.WithDescribeFields(
					output.DescribeField{Label: "ID", Value: id},
					output.DescribeField{Label: "Status", Value: "deleted"},
				))
		},
	}
	addForceFlag(cmd)
	return cmd
}

// checkAuthnDescriptorType rejects an authenticator's name used as a
// descriptor type. Descriptor types leave out the "authn-" prefix that
// authenticators carry (authn-jwt is the jwt type), and the server answers
// the prefixed spelling only with a bare "unsupported type", so the CLI
// says which type was meant.
func checkAuthnDescriptorType(descriptorType string) error {
	rest, found := strings.CutPrefix(descriptorType, "authn-")
	if !found {
		return nil
	}
	err := fmt.Errorf(`unsupported authn descriptor type %q: descriptor types don't take the "authn-" prefix, e.g. jwt, gcp, azure or api_key`, descriptorType)
	switch rest {
	case "jwt", "gcp", "azure":
		return fmt.Errorf("%w; use %q", err, rest)
	}
	return err
}

func newAuthnDescriptorCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "authn-descriptor",
		Short: "Manage a workload's authn descriptors",
		Long: `Manage the authn descriptors of a workload. A descriptor names an
authenticator the workload may use, by type and service ID.

Examples:
- conjur workload authn-descriptor list data/apps/my-app
- conjur workload authn-descriptor add data/apps/my-app --type gcp --service-id default
- conjur workload authn-descriptor remove data/apps/my-app --type gcp --service-id default`,
	}
}

// addAuthnDescriptorFlags registers --type and --service-id, which together
// address one descriptor on a workload.
func addAuthnDescriptorFlags(cmd *cobra.Command) {
	cmd.Flags().String("type", "", "(Required) The authn descriptor type: api_key, jwt, gcp or azure")
	cmd.Flags().String("service-id", "", "(Required unless --type is api_key) The authenticator's service ID")
}

// requireAuthnDescriptorFlags is the PreRunE for add and remove: --type is
// always required, --service-id for every type but api_key, which has none
// and so mustn't be given one.
func requireAuthnDescriptorFlags(cmd *cobra.Command, args []string) error {
	if err := requireFlagsAfterPrompt("type")(cmd, args); err != nil {
		return err
	}
	descriptorType, err := cmd.Flags().GetString("type")
	if err != nil {
		return err
	}
	if descriptorType == apiKeyDescriptorType {
		if cmd.Flags().Changed("service-id") {
			return fmt.Errorf("invalid --service-id: --type %s has no service ID", apiKeyDescriptorType)
		}
		return nil
	}
	return requireFlagsAfterPrompt("service-id")(cmd, args)
}

// authnDescriptorFromFlags reads the descriptor --type and --service-id
// address.
func authnDescriptorFromFlags(cmd *cobra.Command) (api.AuthnDescriptor, error) {
	descriptorType, err := cmd.Flags().GetString("type")
	if err != nil {
		return api.AuthnDescriptor{}, err
	}
	serviceID, err := cmd.Flags().GetString("service-id")
	if err != nil {
		return api.AuthnDescriptor{}, err
	}
	if err := checkAuthnDescriptorType(descriptorType); err != nil {
		return api.AuthnDescriptor{}, err
	}
	return api.AuthnDescriptor{Type: descriptorType, ServiceID: serviceID}, nil
}

// authnDescriptorDataFromFlag reads add's --data: a JSON object, or nil when
// the flag isn't set. api_key takes no data; the server fills in its key.
func authnDescriptorDataFromFlag(cmd *cobra.Command, descriptorType string) (map[string]any, error) {
	if !cmd.Flags().Changed("data") {
		return nil, nil
	}
	if descriptorType == apiKeyDescriptorType {
		return nil, fmt.Errorf("invalid --data: --type %s takes no data", apiKeyDescriptorType)
	}
	raw, err := cmd.Flags().GetString("data")
	if err != nil {
		return nil, err
	}
	var data map[string]any
	if err := decodeWorkloadData(raw, &data); err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New(`invalid --data: it must be a JSON object with at least one field, e.g. {"sub": "system:serviceaccount:apps:my-app"}`)
	}
	return data, nil
}

// describeAuthnDescriptor names a descriptor in messages: "gcp/default",
// or just the type for api_key.
func describeAuthnDescriptor(descriptor api.AuthnDescriptor) string {
	if descriptor.ServiceID == "" {
		return descriptor.Type
	}
	return descriptor.Type + "/" + descriptor.ServiceID
}

// hasAuthnDescriptor reports whether descriptors has one with descriptor's
// type and service ID.
func hasAuthnDescriptor(descriptors []api.AuthnDescriptor, descriptor api.AuthnDescriptor) bool {
	return slices.ContainsFunc(descriptors, func(d api.AuthnDescriptor) bool {
		return d.Type == descriptor.Type && d.ServiceID == descriptor.ServiceID
	})
}

func newAddAuthnDescriptorCmd(clientFactory workloadClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add <workload-id>",
		Short: "Add an authn descriptor to a workload",
		Long: `Add an authn descriptor to a workload.

--data sets the descriptor's data as a JSON object, e.g. the claims a jwt
descriptor requires. An api_key descriptor takes none.

An api_key descriptor's API key is never shown. To get one, run
'conjur host rotate-api-key --id <workload-id>'.

Examples:
- conjur workload authn-descriptor add data/apps/my-app --type gcp --service-id default
- conjur workload authn-descriptor add data/apps/my-app --type jwt --service-id k8s-cluster --data '{"sub": "system:serviceaccount:apps:my-app"}'
- conjur workload authn-descriptor add data/apps/my-app --type api_key`,
		PreRunE: requireAuthnDescriptorFlags,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := workloadIDArg(cmd, args)
			if err != nil {
				return err
			}
			descriptor, err := authnDescriptorFromFlags(cmd)
			if err != nil {
				return err
			}
			if descriptor.Data, err = authnDescriptorDataFromFlag(cmd, descriptor.Type); err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			current, err := client.ListAuthnDescriptors(id)
			if err != nil {
				return err
			}

			if hasAuthnDescriptor(current.AuthnDescriptors, descriptor) {
				return fmt.Errorf("workload %q already has authn descriptor %s", id, describeAuthnDescriptor(descriptor))
			}

			// Only the new descriptor is sent, so the workload's other
			// descriptors are kept as they are.
			if _, err := client.AddAuthnDescriptor(id, descriptor); err != nil {
				return err
			}
			updated, err := client.ListAuthnDescriptors(id)
			if err != nil {
				return err
			}

			return workloadListEmit(cmd, redactAuthnDescriptors(updated.AuthnDescriptors), "authn descriptors")
		},
	}

	addAuthnDescriptorFlags(cmd)
	cmd.Flags().String("data", "", `The descriptor's data as a JSON object, e.g. {"sub": "system:serviceaccount:apps:my-app"} for jwt`)

	return cmd
}

func newRemoveAuthnDescriptorCmd(clientFactory workloadClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <workload-id>",
		Short: "Remove an authn descriptor from a workload",
		Long: `Remove an authn descriptor from a workload.

The workload can no longer authenticate with that authenticator. Removing
api_key makes its API key stop working. The last descriptor can be removed
too: the workload stays, but it can't authenticate until one is added.

Examples:
- conjur workload authn-descriptor remove data/apps/my-app --type gcp --service-id default
- conjur workload authn-descriptor remove data/apps/my-app --type api_key`,
		PreRunE: requireAuthnDescriptorFlags,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := workloadIDArg(cmd, args)
			if err != nil {
				return err
			}
			descriptor, err := authnDescriptorFromFlags(cmd)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			// Checked locally so a missing descriptor fails with a clear
			// message rather than whatever the server answers. This read is
			// only a check, not read-modify-write: the delete itself addresses
			// one descriptor.
			current, err := client.ListAuthnDescriptors(id)
			if err != nil {
				return err
			}
			if !hasAuthnDescriptor(current.AuthnDescriptors, descriptor) {
				return fmt.Errorf("workload %q has no authn descriptor %s", id, describeAuthnDescriptor(descriptor))
			}

			if err := client.DeleteAuthnDescriptor(id, descriptor); err != nil {
				return err
			}

			return output.Describe(cmd,
				map[string]any{"workload": id, "type": descriptor.Type, "service_id": descriptor.ServiceID, "status": "removed"},
				output.WithDescribeFields(
					output.DescribeField{Label: "Workload", Value: id},
					output.DescribeField{Label: "Authn Descriptor", Value: describeAuthnDescriptor(descriptor)},
					output.DescribeField{Label: "Status", Value: "removed"},
				))
		},
	}

	addAuthnDescriptorFlags(cmd)

	return cmd
}

func newListAuthnDescriptorsCmd(clientFactory workloadClientFactoryFunc) *cobra.Command {
	return &cobra.Command{
		Use:   "list <workload-id>",
		Short: "List a workload's authn descriptors",
		Long: `List a workload's authn descriptors.

Examples:
- conjur workload authn-descriptor list data/apps/my-app
- conjur workload authn-descriptor list data/apps/my-app --output json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := workloadIDArg(cmd, args)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			list, err := client.ListAuthnDescriptors(id)
			if err != nil {
				return err
			}

			return workloadListEmit(cmd, redactAuthnDescriptors(list.AuthnDescriptors), "authn descriptors")
		},
	}
}

func init() {
	cmd := newWorkloadCommand(workloadClientFactory)
	// Registered on Self-Hosted too, so invoking it gives the platform error
	// rather than "unknown command"; hidden there, like other commands the
	// backend doesn't support.
	cmd.Hidden = !capabilityAvailable(clients.LoadConfigOrDefault(), contract.CapabilityWorkloadV2)
	rootCmd.AddCommand(cmd)
}
