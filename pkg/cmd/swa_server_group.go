package cmd

import (
	"fmt"

	"github.com/cyberark/conjur-api-go/conjurapi/swa"
	"github.com/cyberark/conjur-cli-go/pkg/clients"
	"github.com/cyberark/conjur-cli-go/pkg/output"
	"github.com/cyberark/conjur-cli-go/pkg/pagination"
	"github.com/spf13/cobra"
)

type serverGroupsClientFactoryFunc func(*cobra.Command) (swa.ServerGroupsAPI, error)

func serverGroupsClientFactory(cmd *cobra.Command) (swa.ServerGroupsAPI, error) {
	v2, err := clients.AuthenticatedConjurV2ClientForCommand(cmd)
	if err != nil {
		return nil, err
	}
	client, err := v2.SWA()
	if err != nil {
		return nil, err
	}
	return client.ServerGroups(), nil
}

func buildCreateServerGroupRequest(cmd *cobra.Command, name string) (swa.CreateServerGroupRequest, error) {
	var req swa.CreateServerGroupRequest
	if _, err := swaReadBodyFlag(cmd, &req); err != nil {
		return req, err
	}
	req.Name = name

	if cmd.Flags().Changed("description") {
		v, err := cmd.Flags().GetString("description")
		if err != nil {
			return req, err
		}
		req.Description = &v
	}

	attestation, err := buildAttestationFromFlags(cmd)
	if err != nil {
		return req, err
	}
	if attestation != nil {
		req.Attestation = attestation
	}

	return req, nil
}

func buildUpdateServerGroupRequest(cmd *cobra.Command) (swa.UpdateServerGroupRequest, error) {
	var req swa.UpdateServerGroupRequest
	if _, err := swaReadBodyFlag(cmd, &req); err != nil {
		return req, err
	}

	if cmd.Flags().Changed("description") {
		v, err := cmd.Flags().GetString("description")
		if err != nil {
			return req, err
		}
		req.Description = &v
	}

	attestation, err := buildAttestationFromFlags(cmd)
	if err != nil {
		return req, err
	}
	if attestation != nil {
		req.Attestation = attestation
	}

	return req, nil
}

func addServerGroupBodyFlags(cmd *cobra.Command) {
	cmd.Flags().String("description", "", "Server group description")
	addSWAAttestationFlag(cmd)
	addAttestationRequiredFlags(cmd)
	addSWAFileFlag(cmd)
}

// serverGroupFileHelp documents --file's expected JSON shape for
// server-group create/update/apply, matching swa.CreateServerGroupRequest
// (update's request lacks "name", but it's shown here for completeness —
// it's always overridden by the positional arg on create/apply anyway).
const serverGroupFileHelp = `--file JSON shape:
  {
    "name": "<ignored — always taken from the positional arg>",
    "description": "<server group description>",
    "attestation": {
      "aws_iid": {},
      "gcp_service_account": {"allowed_project_ids": ["<GCP project ID>"]},
      "gemini_enterprise": {"allowed_org_ids": ["<GCP organization ID>"]},
      "k8s_psat": {},
      "x509pop": {"ca_certificates": "<PEM CA certificate bundle>"}
    }
  }
Include exactly one attestation type.`

func newSWAServerGroupCreateCmd(clientFactory serverGroupsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <trust-domain> <name>",
		Short: "Create a SWA server group",
		Long: `Create a Secure Workload Access (SWA) server group.

--attestation selects an attestation type with default settings. aws_iid
and k8s_psat need nothing further. gcp_service_account and gemini_enterprise
also need --allowed-project-ids / --allowed-org-ids; x509pop needs
--ca-certificate-file. If one of those is required and omitted, running
with --interactive prompts for it; otherwise the command fails immediately
rather than sending an incomplete request to the server. For configuration
beyond these flags, pass attestation via --file instead.

Examples:
- conjur swa server-group create prod.example.com web-servers --description "Production web tier"
- conjur swa server-group create prod.example.com web-servers --attestation aws_iid
- conjur swa server-group create prod.example.com web-servers --attestation gcp_service_account --allowed-project-ids proj1,proj2
- conjur swa server-group create prod.example.com web-servers --file attestation.json`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "trust-domain", "name")
			if err != nil {
				return err
			}
			trustDomain, name := args[0], args[1]

			req, err := buildCreateServerGroupRequest(cmd, name)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, err := client.Create(resolveSWACmdContext(cmd), trustDomain, req)
			if err != nil {
				return err
			}

			return output.Describe(cmd, result)
		},
	}
	addServerGroupBodyFlags(cmd)
	setSWAFileSchemaHelp(cmd, serverGroupFileHelp)
	return cmd
}

func newSWAServerGroupGetCmd(clientFactory serverGroupsClientFactoryFunc) *cobra.Command {
	return &cobra.Command{
		Use:   "get <trust-domain> <name>",
		Short: "Get a SWA server group",
		Long: `Get a Secure Workload Access (SWA) server group.

Examples:
- conjur swa server-group get prod.example.com web-servers`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "trust-domain", "name")
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, err := client.Get(resolveSWACmdContext(cmd), args[0], args[1])
			if err != nil {
				return err
			}

			return output.Describe(cmd, result)
		},
	}
}

func newSWAServerGroupListCmd(clientFactory serverGroupsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list <trust-domain>",
		Short: "List SWA server groups",
		Long: `List Secure Workload Access (SWA) server groups in a trust domain.

Examples:
- conjur swa server-group list prod.example.com`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "trust-domain")
			if err != nil {
				return err
			}
			trustDomain := args[0]

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			ctx := resolveSWACmdContext(cmd)
			fetchPage := func(offset, limit int) ([]swa.ServerGroup, error) {
				page, err := client.List(ctx, trustDomain, &swa.ListOptions{Offset: int32(offset), Limit: int32(limit)})
				if err != nil {
					return nil, err
				}
				return page.ServerGroups, nil
			}

			items, truncated, pageSize, err := pagination.FetchAll(cmd, ctx, fetchPage)
			if err != nil {
				return err
			}

			if err := swaListEmit(cmd, items, func(g swa.ServerGroup) string { return g.Name }); err != nil {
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

func newSWAServerGroupUpdateCmd(clientFactory serverGroupsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <trust-domain> <name>",
		Short: "Update a SWA server group",
		Long: `Update a Secure Workload Access (SWA) server group.

Examples:
- conjur swa server-group update prod.example.com web-servers --description "New description"
- conjur swa server-group update prod.example.com web-servers --file attestation.json`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "trust-domain", "name")
			if err != nil {
				return err
			}
			trustDomain, name := args[0], args[1]

			req, err := buildUpdateServerGroupRequest(cmd)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, err := client.Update(resolveSWACmdContext(cmd), trustDomain, name, req)
			if err != nil {
				return err
			}

			return output.Describe(cmd, result)
		},
	}
	addServerGroupBodyFlags(cmd)
	setSWAFileSchemaHelp(cmd, serverGroupFileHelp)
	return cmd
}

func newSWAServerGroupDeleteCmd(clientFactory serverGroupsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <trust-domain> <name>",
		Short: "Delete a SWA server group",
		Long: `Delete a Secure Workload Access (SWA) server group.

Examples:
- conjur swa server-group delete prod.example.com web-servers`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "trust-domain", "name")
			if err != nil {
				return err
			}
			trustDomain, name := args[0], args[1]

			if err := confirmSWADelete(cmd, fmt.Sprintf("server group '%s' in trust domain '%s' and all servers and node groups beneath it", name, trustDomain)); err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			if err := client.Delete(resolveSWACmdContext(cmd), trustDomain, name); err != nil {
				return err
			}

			result := map[string]any{"trust_domain": trustDomain, "server_group": name, "status": "deleted"}
			return output.Describe(cmd, result,
				output.WithDescribeFields(
					output.DescribeField{Label: "Trust Domain", Value: trustDomain},
					output.DescribeField{Label: "Server Group", Value: name},
					output.DescribeField{Label: "Status", Value: "deleted"},
				))
		},
	}
	addSWAForceFlag(cmd)
	return cmd
}

func newSWAServerGroupApplyCmd(clientFactory serverGroupsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "apply <trust-domain> <name>",
		Short: "Create or update a SWA server group (upsert)",
		Long: `Create a SWA server group if it doesn't exist, or update it to match if it does.

Examples:
- conjur swa server-group apply prod.example.com web-servers --file attestation.json`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "trust-domain", "name")
			if err != nil {
				return err
			}
			trustDomain, name := args[0], args[1]

			req, err := buildCreateServerGroupRequest(cmd, name)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, action, err := client.Apply(resolveSWACmdContext(cmd), trustDomain, req)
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
	addServerGroupBodyFlags(cmd)
	setSWAFileSchemaHelp(cmd, serverGroupFileHelp)
	return cmd
}

func newSWAServerGroupCommand(clientFactory serverGroupsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "server-group",
		Short: "Manage SWA server groups",
	}
	cmd.AddCommand(newSWAServerGroupCreateCmd(clientFactory))
	cmd.AddCommand(newSWAServerGroupGetCmd(clientFactory))
	cmd.AddCommand(newSWAServerGroupListCmd(clientFactory))
	cmd.AddCommand(newSWAServerGroupUpdateCmd(clientFactory))
	cmd.AddCommand(newSWAServerGroupDeleteCmd(clientFactory))
	cmd.AddCommand(newSWAServerGroupApplyCmd(clientFactory))
	return cmd
}
