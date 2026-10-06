package cmd

import (
	"fmt"

	"github.com/cyberark/conjur-api-go/conjurapi/swa"
	"github.com/cyberark/conjur-cli-go/pkg/clients"
	"github.com/cyberark/conjur-cli-go/pkg/output"
	"github.com/cyberark/conjur-cli-go/pkg/pagination"
	"github.com/spf13/cobra"
)

type trustDomainsClientFactoryFunc func(*cobra.Command) (swa.TrustDomainsAPI, error)

func trustDomainsClientFactory(cmd *cobra.Command) (swa.TrustDomainsAPI, error) {
	v2, err := clients.AuthenticatedConjurV2ClientForCommand(cmd)
	if err != nil {
		return nil, err
	}
	client, err := v2.SWA()
	if err != nil {
		return nil, err
	}
	return client.TrustDomains(), nil
}

func addTrustDomainJWTFlags(cmd *cobra.Command) {
	cmd.Flags().String("jwt-signature-algorithm", "", "JWT signature algorithm (ES256, ES384, ES512, RS256, RS384, RS512)")
	cmd.Flags().String("jwt-signing-key-type", "", "JWT signing key type (EC_P256, EC_P384, EC_P521, RSA_2048, RSA_4096)")
	cmd.Flags().Int32("jwt-signing-key-ttl", 0, "Signing key lifetime in seconds")
	cmd.Flags().Int32("jwt-token-ttl", 0, "JWT-SVID lifetime in seconds")
	cmd.Flags().Int32("x509-workload-ttl", 0, "Workload X.509 SVID lifetime in seconds")
}

func buildCreateTrustDomainRequest(cmd *cobra.Command, name string) (swa.CreateTrustDomainRequest, error) {
	req := swa.CreateTrustDomainRequest{Name: name}

	var jwt swa.JWTConfigurationInput
	var jwtSet bool
	if cmd.Flags().Changed("jwt-signature-algorithm") {
		v, err := cmd.Flags().GetString("jwt-signature-algorithm")
		if err != nil {
			return req, err
		}
		alg := swa.SignatureAlgorithm(v)
		jwt.SignatureAlgorithm = &alg
		jwtSet = true
	}
	if cmd.Flags().Changed("jwt-signing-key-type") {
		v, err := cmd.Flags().GetString("jwt-signing-key-type")
		if err != nil {
			return req, err
		}
		kt := swa.SigningKeyType(v)
		jwt.SigningKeyType = &kt
		jwtSet = true
	}
	if cmd.Flags().Changed("jwt-signing-key-ttl") {
		v, err := cmd.Flags().GetInt32("jwt-signing-key-ttl")
		if err != nil {
			return req, err
		}
		jwt.SigningKeyTtl = &v
		jwtSet = true
	}
	if cmd.Flags().Changed("jwt-token-ttl") {
		v, err := cmd.Flags().GetInt32("jwt-token-ttl")
		if err != nil {
			return req, err
		}
		jwt.TokenTtl = &v
		jwtSet = true
	}
	if jwtSet {
		req.Jwt = &jwt
	}

	if cmd.Flags().Changed("x509-workload-ttl") {
		v, err := cmd.Flags().GetInt32("x509-workload-ttl")
		if err != nil {
			return req, err
		}
		req.X509 = &swa.X509ConfigurationInput{WorkloadTtl: &v}
	}

	return req, nil
}

func buildUpdateTrustDomainRequest(cmd *cobra.Command) (swa.UpdateTrustDomainRequest, error) {
	var req swa.UpdateTrustDomainRequest

	var jwt swa.UpdateJWTConfigurationInput
	var jwtSet bool
	if cmd.Flags().Changed("jwt-signature-algorithm") {
		v, err := cmd.Flags().GetString("jwt-signature-algorithm")
		if err != nil {
			return req, err
		}
		alg := swa.UpdateSignatureAlgorithm(v)
		jwt.SignatureAlgorithm = &alg
		jwtSet = true
	}
	if cmd.Flags().Changed("jwt-signing-key-type") {
		v, err := cmd.Flags().GetString("jwt-signing-key-type")
		if err != nil {
			return req, err
		}
		kt := swa.UpdateSigningKeyType(v)
		jwt.SigningKeyType = &kt
		jwtSet = true
	}
	if cmd.Flags().Changed("jwt-signing-key-ttl") {
		v, err := cmd.Flags().GetInt32("jwt-signing-key-ttl")
		if err != nil {
			return req, err
		}
		jwt.SigningKeyTtl = &v
		jwtSet = true
	}
	if cmd.Flags().Changed("jwt-token-ttl") {
		v, err := cmd.Flags().GetInt32("jwt-token-ttl")
		if err != nil {
			return req, err
		}
		jwt.TokenTtl = &v
		jwtSet = true
	}
	if jwtSet {
		req.Jwt = &jwt
	}

	if cmd.Flags().Changed("x509-workload-ttl") {
		v, err := cmd.Flags().GetInt32("x509-workload-ttl")
		if err != nil {
			return req, err
		}
		req.X509 = &swa.UpdateX509ConfigurationInput{WorkloadTtl: v}
	}

	return req, nil
}

func newSWATrustDomainCreateCmd(clientFactory trustDomainsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a SWA trust domain",
		Long: `Create a Secure Workload Access (SWA) trust domain.

Examples:
- conjur swa trust-domain create prod.example.com
- conjur swa trust-domain create prod.example.com --jwt-signature-algorithm ES256 --jwt-token-ttl 300`,

		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "name")
			if err != nil {
				return err
			}
			name := args[0]

			req, err := buildCreateTrustDomainRequest(cmd, name)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, err := client.Create(resolveSWACmdContext(cmd), req)
			if err != nil {
				return err
			}

			return output.Describe(cmd, result)
		},
	}
	addTrustDomainJWTFlags(cmd)
	return cmd
}

func newSWATrustDomainGetCmd(clientFactory trustDomainsClientFactoryFunc) *cobra.Command {
	return &cobra.Command{
		Use:   "get <name>",
		Short: "Get a SWA trust domain",
		Long: `Get a Secure Workload Access (SWA) trust domain.

Examples:
- conjur swa trust-domain get prod.example.com`,

		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "name")
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, err := client.Get(resolveSWACmdContext(cmd), args[0])
			if err != nil {
				return err
			}

			return output.Describe(cmd, result)
		},
	}
}

func newSWATrustDomainListCmd(clientFactory trustDomainsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List SWA trust domains",
		Long: `List Secure Workload Access (SWA) trust domains.

Examples:
- conjur swa trust-domain list
- conjur swa trust-domain list --limit 5`,
		Args: helpOnError(cobra.NoArgs),

		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			ctx := resolveSWACmdContext(cmd)
			fetchPage := func(offset, limit int) ([]swa.TrustDomain, error) {
				page, err := client.List(ctx, &swa.ListOptions{Offset: int32(offset), Limit: int32(limit)})
				if err != nil {
					return nil, err
				}
				return page.TrustDomains, nil
			}

			items, truncated, pageSize, err := pagination.FetchAll(cmd, ctx, fetchPage)
			if err != nil {
				return err
			}

			if err := swaListEmit(cmd, items, func(td swa.TrustDomain) string { return td.Name }); err != nil {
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

func newSWATrustDomainUpdateCmd(clientFactory trustDomainsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update <name>",
		Short: "Update a SWA trust domain",
		Long: `Update a Secure Workload Access (SWA) trust domain.

Examples:
- conjur swa trust-domain update prod.example.com --x509-workload-ttl 7200`,

		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "name")
			if err != nil {
				return err
			}
			name := args[0]

			req, err := buildUpdateTrustDomainRequest(cmd)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, err := client.Update(resolveSWACmdContext(cmd), name, req)
			if err != nil {
				return err
			}

			return output.Describe(cmd, result)
		},
	}
	addTrustDomainJWTFlags(cmd)
	return cmd
}

func newSWATrustDomainDeleteCmd(clientFactory trustDomainsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a SWA trust domain",
		Long: `Delete a Secure Workload Access (SWA) trust domain.

Examples:
- conjur swa trust-domain delete prod.example.com`,

		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "name")
			if err != nil {
				return err
			}
			name := args[0]

			if err := confirmSWADelete(cmd, fmt.Sprintf("trust domain '%s' and all server groups, servers and node groups beneath it", name)); err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			if err := client.Delete(resolveSWACmdContext(cmd), name); err != nil {
				return err
			}

			result := map[string]any{"trust_domain": name, "status": "deleted"}
			return output.Describe(cmd, result,
				output.WithDescribeFields(
					output.DescribeField{Label: "Trust Domain", Value: name},
					output.DescribeField{Label: "Status", Value: "deleted"},
				))
		},
	}
	addSWAForceFlag(cmd)
	return cmd
}

func newSWATrustDomainApplyCmd(clientFactory trustDomainsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "apply <name>",
		Short: "Create or update a SWA trust domain (upsert)",
		Long: `Create a SWA trust domain if it doesn't exist, or update it to match if it does.

Examples:
- conjur swa trust-domain apply prod.example.com --jwt-signature-algorithm ES256`,

		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "name")
			if err != nil {
				return err
			}
			name := args[0]

			req, err := buildCreateTrustDomainRequest(cmd, name)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			result, action, err := client.Apply(resolveSWACmdContext(cmd), req)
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
	addTrustDomainJWTFlags(cmd)
	return cmd
}

func newSWATrustDomainCommand(clientFactory trustDomainsClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "trust-domain",
		Short: "Manage SWA trust domains",
	}
	cmd.AddCommand(newSWATrustDomainCreateCmd(clientFactory))
	cmd.AddCommand(newSWATrustDomainGetCmd(clientFactory))
	cmd.AddCommand(newSWATrustDomainListCmd(clientFactory))
	cmd.AddCommand(newSWATrustDomainUpdateCmd(clientFactory))
	cmd.AddCommand(newSWATrustDomainDeleteCmd(clientFactory))
	cmd.AddCommand(newSWATrustDomainApplyCmd(clientFactory))
	return cmd
}
