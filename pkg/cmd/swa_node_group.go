package cmd

import (
	"fmt"

	"github.com/cyberark/conjur-api-go/conjurapi/swa"
	"github.com/cyberark/conjur-cli-go/pkg/clients"
	"github.com/cyberark/conjur-cli-go/pkg/output"
	"github.com/cyberark/conjur-cli-go/pkg/pagination"
	"github.com/spf13/cobra"
)

type nodeGroupsClientFactoryFunc func(*cobra.Command) (swa.NodeGroupsAPI, error)

func nodeGroupsClientFactory(cmd *cobra.Command) (swa.NodeGroupsAPI, error) {
	v2, err := clients.AuthenticatedConjurV2ClientForCommand(cmd)
	if err != nil {
		return nil, err
	}
	client, err := v2.SWA()
	if err != nil {
		return nil, err
	}
	return client.NodeGroups(), nil
}

func applyNodeGroupOptionalFlags(cmd *cobra.Command, setDescription func(*string), setSpiffeIDTemplate func(*string), setWorkloadRegistrationPolicies func([]string)) error {
	if cmd.Flags().Changed("description") {
		v, err := cmd.Flags().GetString("description")
		if err != nil {
			return err
		}
		setDescription(&v)
	}
	if cmd.Flags().Changed("spiffe-id-template") {
		v, err := cmd.Flags().GetString("spiffe-id-template")
		if err != nil {
			return err
		}
		setSpiffeIDTemplate(&v)
	}
	if cmd.Flags().Changed("workload-registration-policies") {
		v, err := cmd.Flags().GetStringSlice("workload-registration-policies")
		if err != nil {
			return err
		}
		setWorkloadRegistrationPolicies(v)
	}
	return nil
}

func buildNodeGroupCreateRequest(cmd *cobra.Command, name string) (swa.NodeGroupCreateRequest, error) {
	var req swa.NodeGroupCreateRequest
	if _, err := swaReadBodyFlag(cmd, &req); err != nil {
		return req, err
	}
	req.Name = name

	if cmd.Flags().Changed("workload-type") {
		v, err := cmd.Flags().GetString("workload-type")
		if err != nil {
			return req, err
		}
		req.WorkloadType = swa.WorkloadType(v)
	}

	err := applyNodeGroupOptionalFlags(cmd,
		func(v *string) { req.Description = v },
		func(v *string) {
			if req.WorkloadConfiguration == nil {
				req.WorkloadConfiguration = &swa.WorkloadConfiguration{}
			}
			req.WorkloadConfiguration.SpiffeIdTemplate = v
		},
		func(v []string) {
			if req.WorkloadConfiguration == nil {
				req.WorkloadConfiguration = &swa.WorkloadConfiguration{}
			}
			req.WorkloadConfiguration.WorkloadRegistrationPolicies = &v
		},
	)
	return req, err
}

func buildNodeGroupUpdateRequest(cmd *cobra.Command) (swa.NodeGroupUpdateRequest, error) {
	var req swa.NodeGroupUpdateRequest
	if _, err := swaReadBodyFlag(cmd, &req); err != nil {
		return req, err
	}

	err := applyNodeGroupOptionalFlags(cmd,
		func(v *string) { req.Description = v },
		func(v *string) {
			if req.WorkloadConfiguration == nil {
				req.WorkloadConfiguration = &swa.WorkloadConfiguration{}
			}
			req.WorkloadConfiguration.SpiffeIdTemplate = v
		},
		func(v []string) {
			if req.WorkloadConfiguration == nil {
				req.WorkloadConfiguration = &swa.WorkloadConfiguration{}
			}
			req.WorkloadConfiguration.WorkloadRegistrationPolicies = &v
		},
	)
	return req, err
}

func addNodeGroupCreateBodyFlags(cmd *cobra.Command) {
	cmd.Flags().String("workload-type", "", "(Required) Workload platform for this node group (unix, kubernetes)")
	cmd.Flags().String("description", "", "Node group description")
	cmd.Flags().String("spiffe-id-template", "", "Go template for workload SPIFFE IDs")
	cmd.Flags().StringSlice("workload-registration-policies", nil, "Policies allowed to register workloads in this node group")
	addSWAFileFlag(cmd)
}

func addNodeGroupUpdateBodyFlags(cmd *cobra.Command) {
	cmd.Flags().String("description", "", "Node group description")
	cmd.Flags().String("spiffe-id-template", "", "Go template for workload SPIFFE IDs")
	cmd.Flags().StringSlice("workload-registration-policies", nil, "Policies allowed to register workloads in this node group")
	addSWAFileFlag(cmd)
}

// nodeGroupCreateFileHelp documents --file's expected JSON shape for
// node-group create/apply, matching swa.NodeGroupCreateRequest. "name" is
// shown for completeness but always overridden by the positional arg.
const nodeGroupCreateFileHelp = `--file JSON shape:
  {
    "name": "<ignored — always taken from the positional arg>",
    "workload_type": "unix|kubernetes",
    "description": "<node group description>",
    "workload_configuration": {
      "spiffe_id_template": "<Go template for workload SPIFFE IDs>",
      "workload_registration_policies": ["<policy>"]
    }
  }`

// nodeGroupUpdateFileHelp documents --file's expected JSON shape for
// node-group update, matching swa.NodeGroupUpdateRequest (no "name" or
// "workload_type" — the workload type can't be changed after creation).
const nodeGroupUpdateFileHelp = `--file JSON shape:
  {
    "description": "<node group description>",
    "workload_configuration": {
      "spiffe_id_template": "<Go template for workload SPIFFE IDs>",
      "workload_registration_policies": ["<policy>"]
    }
  }`

func newSWANodeGroupCreateCmd(clientFactory nodeGroupsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <trust-domain> <server-group> <name>",
		Short: "Create a SWA node group",
		Long: `Create a Secure Workload Access (SWA) node group.

Examples:
- conjur swa node-group create prod.example.com web-servers app-pods --workload-type kubernetes`,
		SilenceUsage: true,

		PreRunE: requireFlagsAfterPrompt("workload-type"),
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "trust-domain", "server-group", "name")
			if err != nil {
				return err
			}
			trustDomain, serverGroup, name := args[0], args[1], args[2]

			req, err := buildNodeGroupCreateRequest(cmd, name)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, err := client.Create(resolveSWACmdContext(cmd), trustDomain, serverGroup, req)
			if err != nil {
				return err
			}

			return output.Describe(cmd, result)
		},
	}
	addNodeGroupCreateBodyFlags(cmd)
	setSWAFileSchemaHelp(cmd, nodeGroupCreateFileHelp)
	return cmd
}

func newSWANodeGroupGetCmd(clientFactory nodeGroupsClientFactoryFunc) *cobra.Command {
	return &cobra.Command{
		Use:   "get <trust-domain> <server-group> <name>",
		Short: "Get a SWA node group",
		Long: `Get a Secure Workload Access (SWA) node group.

Examples:
- conjur swa node-group get prod.example.com web-servers app-pods`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "trust-domain", "server-group", "name")
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, err := client.Get(resolveSWACmdContext(cmd), args[0], args[1], args[2])
			if err != nil {
				return err
			}

			return output.Describe(cmd, result)
		},
	}
}

func newSWANodeGroupListCmd(clientFactory nodeGroupsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list <trust-domain> <server-group>",
		Short: "List SWA node groups",
		Long: `List Secure Workload Access (SWA) node groups in a server group.

Examples:
- conjur swa node-group list prod.example.com web-servers`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "trust-domain", "server-group")
			if err != nil {
				return err
			}
			trustDomain, serverGroup := args[0], args[1]

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			ctx := resolveSWACmdContext(cmd)
			fetchPage := func(offset, limit int) ([]swa.NodeGroup, error) {
				page, err := client.List(ctx, trustDomain, serverGroup, &swa.ListOptions{Offset: int32(offset), Limit: int32(limit)})
				if err != nil {
					return nil, err
				}
				return page.NodeGroups, nil
			}

			items, truncated, pageSize, err := pagination.FetchAll(cmd, ctx, fetchPage)
			if err != nil {
				return err
			}

			if err := swaListEmit(cmd, items, func(g swa.NodeGroup) string { return g.Name }); err != nil {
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

func newSWANodeGroupUpdateCmd(clientFactory nodeGroupsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <trust-domain> <server-group> <name>",
		Short: "Update a SWA node group",
		Long: `Update a Secure Workload Access (SWA) node group.

Examples:
- conjur swa node-group update prod.example.com web-servers app-pods --description "New description"`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "trust-domain", "server-group", "name")
			if err != nil {
				return err
			}
			trustDomain, serverGroup, name := args[0], args[1], args[2]

			req, err := buildNodeGroupUpdateRequest(cmd)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, err := client.Update(resolveSWACmdContext(cmd), trustDomain, serverGroup, name, req)
			if err != nil {
				return err
			}

			return output.Describe(cmd, result)
		},
	}
	addNodeGroupUpdateBodyFlags(cmd)
	setSWAFileSchemaHelp(cmd, nodeGroupUpdateFileHelp)
	return cmd
}

func newSWANodeGroupDeleteCmd(clientFactory nodeGroupsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <trust-domain> <server-group> <name>",
		Short: "Delete a SWA node group",
		Long: `Delete a Secure Workload Access (SWA) node group.

Examples:
- conjur swa node-group delete prod.example.com web-servers app-pods`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "trust-domain", "server-group", "name")
			if err != nil {
				return err
			}
			trustDomain, serverGroup, name := args[0], args[1], args[2]

			if err := confirmSWADelete(cmd, fmt.Sprintf("node group '%s' in server group '%s' of trust domain '%s'", name, serverGroup, trustDomain)); err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			if err := client.Delete(resolveSWACmdContext(cmd), trustDomain, serverGroup, name); err != nil {
				return err
			}

			result := map[string]any{"trust_domain": trustDomain, "server_group": serverGroup, "node_group": name, "status": "deleted"}
			return output.Describe(cmd, result,
				output.WithDescribeFields(
					output.DescribeField{Label: "Trust Domain", Value: trustDomain},
					output.DescribeField{Label: "Server Group", Value: serverGroup},
					output.DescribeField{Label: "Node Group", Value: name},
					output.DescribeField{Label: "Status", Value: "deleted"},
				))
		},
	}
	addSWAForceFlag(cmd)
	return cmd
}

func newSWANodeGroupApplyCmd(clientFactory nodeGroupsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "apply <trust-domain> <server-group> <name>",
		Short: "Create or update a SWA node group (upsert)",
		Long: `Create a SWA node group if it doesn't exist, or update it to match if it does.

Examples:
- conjur swa node-group apply prod.example.com web-servers app-pods --workload-type kubernetes`,
		SilenceUsage: true,

		PreRunE: requireFlagsAfterPrompt("workload-type"),
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "trust-domain", "server-group", "name")
			if err != nil {
				return err
			}
			trustDomain, serverGroup, name := args[0], args[1], args[2]

			req, err := buildNodeGroupCreateRequest(cmd, name)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, action, err := client.Apply(resolveSWACmdContext(cmd), trustDomain, serverGroup, req)
			if err != nil {
				return err
			}

			data, err := swaApplyResult(result, action)
			if err != nil {
				return err
			}
			return output.Describe(cmd, data,
				output.WithDescribeSource(result),
				output.WithPrefixField("Action", string(action)))
		},
	}
	addNodeGroupCreateBodyFlags(cmd)
	setSWAFileSchemaHelp(cmd, nodeGroupCreateFileHelp)
	return cmd
}

func newSWANodeGroupCommand(clientFactory nodeGroupsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "node-group",
		Short: "Manage SWA node groups",
	}
	cmd.AddCommand(newSWANodeGroupCreateCmd(clientFactory))
	cmd.AddCommand(newSWANodeGroupGetCmd(clientFactory))
	cmd.AddCommand(newSWANodeGroupListCmd(clientFactory))
	cmd.AddCommand(newSWANodeGroupUpdateCmd(clientFactory))
	cmd.AddCommand(newSWANodeGroupDeleteCmd(clientFactory))
	cmd.AddCommand(newSWANodeGroupApplyCmd(clientFactory))
	return cmd
}
