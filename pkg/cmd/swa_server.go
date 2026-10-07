package cmd

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/cyberark/conjur-api-go/conjurapi/swa"
	"github.com/cyberark/conjur-cli-go/pkg/clients"
	"github.com/cyberark/conjur-cli-go/pkg/output"
	"github.com/cyberark/conjur-cli-go/pkg/pagination"
	"github.com/spf13/cobra"
)

type serversClientFactoryFunc func(*cobra.Command) (swa.ServersAPI, error)

func serversClientFactory(cmd *cobra.Command) (swa.ServersAPI, error) {
	v2, err := clients.AuthenticatedConjurV2ClientForCommand(cmd)
	if err != nil {
		return nil, err
	}
	client, err := v2.SWA()
	if err != nil {
		return nil, err
	}
	return client.Servers(), nil
}

// jwtAuthOtherFlags are the JWT authentication flags besides --sub, settable
// on both create and update. jwtAuthCreateOnlyFlags are additional flags only
// settable on create (CaCert and Identity.* aren't settable on update).
var jwtAuthOtherFlags = []string{"audience", "issuer", "jwks-uri", "jwks-file"}
var jwtAuthCreateOnlyFlags = []string{"jwks-ca-cert-file", "identity-claim-aliases", "identity-enforced-claims", "identity-path", "identity-token-app-property"}

func addServerJWTAuthCreateFlags(cmd *cobra.Command) {
	cmd.Flags().String("sub", "", "Expected JWT 'sub' claim value identifying the server workload (required if any other JWT authentication flag is set)")
	cmd.Flags().String("audience", "", "Expected JWT 'aud' claim value")
	cmd.Flags().String("issuer", "", "Expected JWT 'iss' claim value")
	cmd.Flags().String("jwks-uri", "", "JWKS URL used to fetch the JWT signing keys")
	cmd.Flags().String("jwks-file", "", `Path to a JSON file containing the JWKS (format: {"type":"jwks","value":<JWKS>}), used when a JWKS URL isn't reachable`)
	cmd.Flags().String("jwks-ca-cert-file", "", "Path to a PEM-encoded CA certificate file for the JWKS provider")
	cmd.Flags().StringToString("identity-claim-aliases", nil, "JWT claim name aliases, as <alias>=<claim>")
	cmd.Flags().StringSlice("identity-enforced-claims", nil, "JWT claims that workloads must include in their annotations")
	cmd.Flags().String("identity-path", "", "Policy path prefix combined with --identity-token-app-property to derive the workload's identity")
	cmd.Flags().String("identity-token-app-property", "", "JWT claim name mapped to the workload's identity")
}

func addServerJWTAuthUpdateFlags(cmd *cobra.Command) {
	cmd.Flags().String("sub", "", "Expected JWT 'sub' claim value identifying the server workload (required if any other JWT authentication flag is set)")
	cmd.Flags().String("audience", "", "Expected JWT 'aud' claim value")
	cmd.Flags().String("issuer", "", "Expected JWT 'iss' claim value")
	cmd.Flags().String("jwks-uri", "", "JWKS URL used to fetch the JWT signing keys")
	cmd.Flags().String("jwks-file", "", `Path to a JSON file containing the JWKS (format: {"type":"jwks","value":<JWKS>}), used when a JWKS URL isn't reachable`)
	cmd.Flags().String("annotations-env", "", "Environment annotation metadata")
	cmd.Flags().String("annotations-kubernetes-cluster", "", "Kubernetes cluster annotation metadata")
}

func addServerCreateBodyFlags(cmd *cobra.Command) {
	addServerJWTAuthCreateFlags(cmd)
	addSWAFileFlag(cmd)
}

func addServerUpdateBodyFlags(cmd *cobra.Command) {
	addServerJWTAuthUpdateFlags(cmd)
	addSWAFileFlag(cmd)
}

// existingAuthDataMap extracts the "data" object already present on
// authentication (typically populated from --file) as a plain map, so
// buildServerJWTAuthDataFromFlags can overlay individual flag values onto it
// without discarding fields the flags don't touch. authentication's static
// type is inferred from the caller's struct field (CreateServerRequest's or
// UpdateServerRequest's Authentication), so this works for both without
// naming either's polymorphic Data type directly.
func existingAuthDataMap(authentication any) (map[string]any, error) {
	raw, err := json.Marshal(authentication)
	if err != nil {
		return nil, err
	}
	var wrapper struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return nil, err
	}
	if wrapper.Data == nil {
		return map[string]any{}, nil
	}
	return wrapper.Data, nil
}

// buildServerJWTAuthDataFromFlags overlays JWT authentication flags onto
// baseline (the data --file already supplied, or an empty map), so a flag
// explicitly passed overrides the corresponding field while any field only
// --file supplied survives untouched. It returns set=false when neither
// flags nor baseline supplied anything, and errors if the result would lack
// the API-required "sub" field. createFields also reads the creation-only
// flags (CaCert, Identity.*), which don't exist on update.
func buildServerJWTAuthDataFromFlags(cmd *cobra.Command, createFields bool, baseline map[string]any) (map[string]any, bool, error) {
	otherFlags := jwtAuthOtherFlags
	if createFields {
		otherFlags = append(append([]string{}, jwtAuthOtherFlags...), jwtAuthCreateOnlyFlags...)
	}

	anySet := cmd.Flags().Changed("sub")
	for _, f := range otherFlags {
		if cmd.Flags().Changed(f) {
			anySet = true
			break
		}
	}
	if !anySet {
		if len(baseline) == 0 {
			return nil, false, nil
		}
		return baseline, true, nil
	}

	data := baseline
	if data == nil {
		data = map[string]any{}
	}

	if cmd.Flags().Changed("sub") {
		v, err := cmd.Flags().GetString("sub")
		if err != nil {
			return nil, false, err
		}
		data["sub"] = v
	}
	if sub, ok := data["sub"].(string); !ok || sub == "" {
		return nil, false, fmt.Errorf("flag --sub is required when configuring JWT authentication via flags")
	}

	if cmd.Flags().Changed("audience") {
		v, err := cmd.Flags().GetString("audience")
		if err != nil {
			return nil, false, err
		}
		data["audience"] = v
	}
	if cmd.Flags().Changed("issuer") {
		v, err := cmd.Flags().GetString("issuer")
		if err != nil {
			return nil, false, err
		}
		data["issuer"] = v
	}
	if cmd.Flags().Changed("jwks-uri") {
		v, err := cmd.Flags().GetString("jwks-uri")
		if err != nil {
			return nil, false, err
		}
		data["jwks_uri"] = v
	}
	if cmd.Flags().Changed("jwks-file") {
		path, err := cmd.Flags().GetString("jwks-file")
		if err != nil {
			return nil, false, err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, false, fmt.Errorf("failed to read JWKS file '%s': %w", path, err)
		}
		var keys any
		if err := json.Unmarshal(raw, &keys); err != nil {
			return nil, false, fmt.Errorf("failed to parse JWKS file '%s': %w", path, err)
		}
		data["public_keys"] = keys
	}

	if !createFields {
		return data, true, nil
	}

	if cmd.Flags().Changed("jwks-ca-cert-file") {
		path, err := cmd.Flags().GetString("jwks-ca-cert-file")
		if err != nil {
			return nil, false, err
		}
		pem, err := os.ReadFile(path)
		if err != nil {
			return nil, false, fmt.Errorf("failed to read JWKS CA certificate file '%s': %w", path, err)
		}
		data["ca_cert"] = string(pem)
	}

	identity, _ := data["identity"].(map[string]any)
	if identity == nil {
		identity = map[string]any{}
	}
	if cmd.Flags().Changed("identity-claim-aliases") {
		v, err := cmd.Flags().GetStringToString("identity-claim-aliases")
		if err != nil {
			return nil, false, err
		}
		identity["claim_aliases"] = v
	}
	if cmd.Flags().Changed("identity-enforced-claims") {
		v, err := cmd.Flags().GetStringSlice("identity-enforced-claims")
		if err != nil {
			return nil, false, err
		}
		identity["enforced_claims"] = v
	}
	if cmd.Flags().Changed("identity-path") {
		v, err := cmd.Flags().GetString("identity-path")
		if err != nil {
			return nil, false, err
		}
		identity["identity_path"] = v
	}
	if cmd.Flags().Changed("identity-token-app-property") {
		v, err := cmd.Flags().GetString("identity-token-app-property")
		if err != nil {
			return nil, false, err
		}
		identity["token_app_property"] = v
	}
	if len(identity) > 0 {
		data["identity"] = identity
	}

	return data, true, nil
}

// unmarshalInto JSON round-trips src into target, so a plain map built to
// match the API's JSON shape can populate a struct field (such as
// swa.CreateServerRequest's Authentication) whose polymorphic/internal type
// this package has no exported name for.
func unmarshalInto(src any, target any) error {
	raw, err := json.Marshal(src)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, target)
}

// buildServerCreateRequest builds the request from --file (as a baseline)
// and/or JWT authentication flags, which override whatever --file supplied.
// Only Name is ever set outside the file, since it always comes from the
// positional arg.
func buildServerCreateRequest(cmd *cobra.Command, name string) (swa.CreateServerRequest, error) {
	var req swa.CreateServerRequest
	if _, err := swaReadBodyFlag(cmd, &req); err != nil {
		return req, err
	}
	req.Name = name

	baseline, err := existingAuthDataMap(req.Authentication)
	if err != nil {
		return req, err
	}
	data, set, err := buildServerJWTAuthDataFromFlags(cmd, true, baseline)
	if err != nil {
		return req, err
	}
	if set {
		auth := map[string]any{"type": "JWT", "data": data}
		if err := unmarshalInto(auth, &req.Authentication); err != nil {
			return req, err
		}
	}

	return req, nil
}

// buildServerUpdateRequest builds the request from --file (as a baseline)
// and/or JWT authentication/annotation flags, which override whatever --file
// supplied.
func buildServerUpdateRequest(cmd *cobra.Command) (swa.UpdateServerRequest, error) {
	var req swa.UpdateServerRequest
	if _, err := swaReadBodyFlag(cmd, &req); err != nil {
		return req, err
	}

	baseline, err := existingAuthDataMap(req.Authentication)
	if err != nil {
		return req, err
	}
	data, set, err := buildServerJWTAuthDataFromFlags(cmd, false, baseline)
	if err != nil {
		return req, err
	}

	annotations := map[string]any{}
	if cmd.Flags().Changed("annotations-env") {
		v, err := cmd.Flags().GetString("annotations-env")
		if err != nil {
			return req, err
		}
		annotations["env"] = v
	}
	if cmd.Flags().Changed("annotations-kubernetes-cluster") {
		v, err := cmd.Flags().GetString("annotations-kubernetes-cluster")
		if err != nil {
			return req, err
		}
		annotations["kubernetes_cluster"] = v
	}

	if set || len(annotations) > 0 {
		auth := map[string]any{}
		if set {
			auth["data"] = data
		}
		if len(annotations) > 0 {
			auth["annotations"] = annotations
		}
		if err := unmarshalInto(auth, &req.Authentication); err != nil {
			return req, err
		}
	}

	return req, nil
}

// serverCreateFileHelp documents --file's expected JSON shape for server
// create/apply, matching swa.CreateServerRequest. "name" is shown for
// completeness but always overridden by the positional arg.
const serverCreateFileHelp = `--file JSON shape:
  {
    "name": "<ignored — always taken from the positional arg>",
    "authentication": {
      "type": "JWT",
      "data": {
        "sub": "<expected JWT 'sub' claim>",
        "audience": "<expected JWT 'aud' claim>",
        "issuer": "<expected JWT 'iss' claim>",
        "jwks_uri": "<JWKS URL>",
        "ca_cert": "<PEM CA certificate for the JWKS provider>",
        "public_keys": {"type": "jwks", "value": {"keys": ["..."]}},
        "identity": {
          "claim_aliases": {"<alias>": "<claim>"},
          "enforced_claims": ["<claim>"],
          "identity_path": "<policy path prefix>",
          "token_app_property": "<claim mapped to workload identity>"
        }
      }
    }
  }`

// serverUpdateFileHelp documents --file's expected JSON shape for server
// update, matching the update-only fields of swa.UpdateServerRequest
// (no ca_cert/identity — those aren't updatable).
const serverUpdateFileHelp = `--file JSON shape:
  {
    "authentication": {
      "data": {
        "sub": "<expected JWT 'sub' claim>",
        "audience": "<expected JWT 'aud' claim>",
        "issuer": "<expected JWT 'iss' claim>",
        "jwks_uri": "<JWKS URL>",
        "public_keys": {"type": "jwks", "value": {"keys": ["..."]}}
      },
      "annotations": {
        "env": "<environment annotation>",
        "kubernetes_cluster": "<Kubernetes cluster annotation>"
      }
    }
  }`

func newSWAServerCreateCmd(clientFactory serversClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <trust-domain> <server-group> <name>",
		Short: "Register a SWA server",
		Long: `Register a Secure Workload Access (SWA) server. JWT authentication fields
also settable by flags are overridden by whichever flag was explicitly
passed; anything beyond the JWT flags (a different authentication type)
requires --file.

Examples:
- conjur swa server create prod.example.com web-servers server-a --sub app530 --jwks-uri https://issuer.example.com/.well-known/jwks.json
- conjur swa server create prod.example.com web-servers server-a --file auth.json`,
		SilenceUsage: true,

		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "trust-domain", "server-group", "name")
			if err != nil {
				return err
			}
			trustDomain, serverGroup, name := args[0], args[1], args[2]

			req, err := buildServerCreateRequest(cmd, name)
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
	addServerCreateBodyFlags(cmd)
	setSWAFileSchemaHelp(cmd, serverCreateFileHelp)
	return cmd
}

func newSWAServerGetCmd(clientFactory serversClientFactoryFunc) *cobra.Command {
	return &cobra.Command{
		Use:   "get <trust-domain> <server-group> <name>",
		Short: "Get a SWA server",
		Long: `Get a Secure Workload Access (SWA) server.

Examples:
- conjur swa server get prod.example.com web-servers server-a`,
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

func newSWAServerListCmd(clientFactory serversClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list <trust-domain> <server-group>",
		Short: "List SWA servers",
		Long: `List Secure Workload Access (SWA) servers in a server group.

Examples:
- conjur swa server list prod.example.com web-servers`,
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
			fetchPage := func(offset, limit int) ([]swa.Server, error) {
				page, err := client.List(ctx, trustDomain, serverGroup, &swa.ListOptions{Offset: int32(offset), Limit: int32(limit)})
				if err != nil {
					return nil, err
				}
				return page.Components, nil
			}

			items, truncated, pageSize, err := pagination.FetchAll(cmd, ctx, fetchPage)
			if err != nil {
				return err
			}

			if err := swaListEmit(cmd, items, func(s swa.Server) string { return s.Name }); err != nil {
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

func newSWAServerUpdateCmd(clientFactory serversClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <trust-domain> <server-group> <name>",
		Short: "Update a SWA server's authenticator",
		Long: `Update a Secure Workload Access (SWA) server's authenticator. Fields also
settable by flags are overridden by whichever flag was explicitly passed.

Examples:
- conjur swa server update prod.example.com web-servers server-a --sub app530 --issuer https://issuer.example.com
- conjur swa server update prod.example.com web-servers server-a --file update.json`,
		SilenceUsage: true,

		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "trust-domain", "server-group", "name")
			if err != nil {
				return err
			}
			trustDomain, serverGroup, name := args[0], args[1], args[2]

			req, err := buildServerUpdateRequest(cmd)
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
	addServerUpdateBodyFlags(cmd)
	setSWAFileSchemaHelp(cmd, serverUpdateFileHelp)
	return cmd
}

func newSWAServerDeleteCmd(clientFactory serversClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <trust-domain> <server-group> <name>",
		Short: "Delete a SWA server",
		Long: `Delete a Secure Workload Access (SWA) server.

Examples:
- conjur swa server delete prod.example.com web-servers server-a`,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "trust-domain", "server-group", "name")
			if err != nil {
				return err
			}
			trustDomain, serverGroup, name := args[0], args[1], args[2]

			if err := confirmSWADelete(cmd, fmt.Sprintf("server '%s' in server group '%s' of trust domain '%s'", name, serverGroup, trustDomain)); err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			if err := client.Delete(resolveSWACmdContext(cmd), trustDomain, serverGroup, name); err != nil {
				return err
			}

			result := map[string]any{"trust_domain": trustDomain, "server_group": serverGroup, "server": name, "status": "deleted"}
			return output.Describe(cmd, result,
				output.WithDescribeFields(
					output.DescribeField{Label: "Trust Domain", Value: trustDomain},
					output.DescribeField{Label: "Server Group", Value: serverGroup},
					output.DescribeField{Label: "Server", Value: name},
					output.DescribeField{Label: "Status", Value: "deleted"},
				))
		},
	}
	addSWAForceFlag(cmd)
	return cmd
}

func newSWAServerApplyCmd(clientFactory serversClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "apply <trust-domain> <server-group> <name>",
		Short: "Register or update a SWA server (upsert)",
		Long: `Register a SWA server if it doesn't exist, or update its authentication to
match if it does.

Examples:
- conjur swa server apply prod.example.com web-servers server-a --sub app530 --jwks-uri https://issuer.example.com/.well-known/jwks.json
- conjur swa server apply prod.example.com web-servers server-a --file auth.json`,
		SilenceUsage: true,

		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "trust-domain", "server-group", "name")
			if err != nil {
				return err
			}
			trustDomain, serverGroup, name := args[0], args[1], args[2]

			req, err := buildServerCreateRequest(cmd, name)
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
	addServerCreateBodyFlags(cmd)
	setSWAFileSchemaHelp(cmd, serverCreateFileHelp)
	return cmd
}

func newSWAServerCommand(clientFactory serversClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "server",
		Short: "Manage SWA servers",
	}
	cmd.AddCommand(newSWAServerCreateCmd(clientFactory))
	cmd.AddCommand(newSWAServerGetCmd(clientFactory))
	cmd.AddCommand(newSWAServerListCmd(clientFactory))
	cmd.AddCommand(newSWAServerUpdateCmd(clientFactory))
	cmd.AddCommand(newSWAServerDeleteCmd(clientFactory))
	cmd.AddCommand(newSWAServerApplyCmd(clientFactory))
	return cmd
}
