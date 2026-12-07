package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-cli-go/pkg/clients"
	"github.com/cyberark/conjur-cli-go/pkg/output"
	"github.com/spf13/cobra"
)

// variableStaticClient is the part of conjurapi.ClientV2 that variable
// create, show and permissions list use: the V2 (beta) static secrets API.
type variableStaticClient interface {
	CreateStaticSecret(secret conjurapi.StaticSecret) (*conjurapi.StaticSecretResponse, error)
	GetStaticSecretDetails(identifier string) (*conjurapi.StaticSecretResponse, error)
	GetStaticSecretPermissions(identifier string) (*conjurapi.PermissionResponse, error)
}

type variableStaticClientFactoryFunc func(*cobra.Command) (variableStaticClient, error)

// variableStaticConfig is a test-overridable seam for the profile
// requireVariableStaticPlatform checks.
var variableStaticConfig = func() (conjurapi.Config, error) {
	return clients.LoadAndValidateConjurConfig(0)
}

var errVariableStaticSelfHosted = errors.New("this command is not supported on Self-Hosted: " +
	"it uses the V2 static secrets API of Idira Secrets Manager, SaaS. On Self-Hosted, " +
	"load a policy to create a variable, and use 'conjur resource show' and 'conjur resource permitted-roles'")

// variableCreateData is what --data on variable create may carry. The value is
// deliberately absent: it arrives through --value or --file, so it never sits
// in a JSON payload that a parse error or shell history could expose.
type variableCreateData struct {
	Branch      string                 `json:"branch,omitempty"`
	Name        string                 `json:"name,omitempty"`
	MimeType    string                 `json:"mime_type,omitempty"`
	Annotations map[string]string      `json:"annotations,omitempty"`
	Permissions []conjurapi.Permission `json:"permissions,omitempty"`
}

// variableMetadata is what variable create and show render.
// StaticSecretResponse embeds the variable's value, and the default report
// renders every field by reflection, so the response is never rendered
// directly: copying it into a type that has no value field keeps it out of
// every output format. The yaml tags keep --output yaml's keys the same as
// --output json's.
//
// It has no permissions: the server's "permissions" is only a link to the
// permissions route (live), so variable permissions list shows them.
type variableMetadata struct {
	Branch      string            `json:"branch" yaml:"branch"`
	Name        string            `json:"name" yaml:"name"`
	MimeType    string            `json:"mime_type,omitempty" yaml:"mime_type,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty" yaml:"annotations,omitempty"`
}

func variableStaticClientFactory(cmd *cobra.Command) (variableStaticClient, error) {
	client, err := clients.AuthenticatedConjurV2ClientForCommand(cmd)
	if err != nil {
		return nil, err
	}
	return client, nil
}

// requireVariableStaticPlatform fails unless the active profile can reach the
// V2 static secrets API, which the capability registry marks SaaS-only.
//
// conjurapi refuses static secret calls on Self-Hosted as well, but only once
// a client exists, so a Self-Hosted user would first be asked to log in.
// Checking here decides it locally, before any request is sent.
func requireVariableStaticPlatform() error {
	config, err := variableStaticConfig()
	if err != nil {
		return err
	}
	return requireSaaSCapability(config, contract.CapabilityStaticSecretV2, errVariableStaticSelfHosted)
}

// gateVariableStaticCommand runs requireVariableStaticPlatform ahead of cmd
// and every runnable command under it, in PreRunE so it fires before
// required-input validation and prompting.
func gateVariableStaticCommand(cmd *cobra.Command) {
	for _, c := range cmd.Commands() {
		gateVariableStaticCommand(c)
	}
	if cmd.RunE == nil {
		return
	}
	preRunE := cmd.PreRunE
	cmd.PreRunE = func(cmd *cobra.Command, args []string) error {
		if err := requireVariableStaticPlatform(); err != nil {
			return err
		}
		if preRunE != nil {
			return preRunE(cmd, args)
		}
		return nil
	}
}

// splitVariableID splits a fully-qualified variable ID, <branch>/<name>, at
// its last "/". One leading "/" is accepted, since the server reports
// branches that way (/data/apps). It returns the ID without that "/", which is
// the form the SDK puts in the request path.
//
// The SDK does not escape the ID, so segments that would resolve to another
// path ("", ".", "..") and characters that would end the path ("?", "#") or
// start an escape ("%") are rejected rather than sent.
func splitVariableID(id string) (normalized, branch, name string, err error) {
	normalized = strings.TrimPrefix(id, "/")
	if strings.ContainsAny(normalized, "?#%") {
		return "", "", "", fmt.Errorf("invalid variable-id %q: it must not contain \"?\", \"#\" or \"%%\"", id)
	}
	for segment := range strings.SplitSeq(normalized, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return "", "", "", fmt.Errorf("invalid variable-id %q: segments must not be empty, \".\", or \"..\"", id)
		}
	}
	i := strings.LastIndex(normalized, "/")
	if i < 0 {
		return "", "", "", fmt.Errorf("invalid variable-id %q: it has no branch. Pass the fully-qualified ID <branch>/<name>, e.g. data/%s", id, id)
	}
	return normalized, normalized[:i], normalized[i+1:], nil
}

// variableIDArg resolves and validates the single positional variable-id
// that create, show and permissions list take, returning it in the form
// splitVariableID normalizes to.
func variableIDArg(cmd *cobra.Command, args []string) (string, error) {
	args, err := requirePositionalArgs(cmd, args, "variable-id")
	if err != nil {
		return "", err
	}
	id, _, _, err := splitVariableID(args[0])
	if err != nil {
		return "", err
	}
	return id, nil
}

// decodeVariableCreateData parses a --data payload, rejecting fields
// variableCreateData doesn't have so a misspelled key fails instead of being
// silently dropped.
func decodeVariableCreateData(data string) (variableCreateData, error) {
	var parsed variableCreateData

	// Checked before decoding so the message can point at --value and --file,
	// rather than reporting "value" as just another unknown field.
	var keys map[string]json.RawMessage
	if json.Unmarshal([]byte(data), &keys) == nil {
		if _, ok := keys["value"]; ok {
			return parsed, errors.New(`invalid --data: it can't set "value"; pass the value with --value or --file`)
		}
	}

	decoder := json.NewDecoder(strings.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&parsed); err != nil {
		return parsed, fmt.Errorf("failed to parse --data JSON: %w", err)
	}
	// More() is false before a stray ] or }, so require a clean EOF instead.
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return parsed, errors.New("failed to parse --data JSON: unexpected data after the top-level object")
	}
	return parsed, nil
}

// readVariableCreateValue resolves the value from --value or --file, exactly
// as variable set does (ADR 0003): "-" reads stdin as raw bytes, and nothing
// is trimmed unless --trim-whitespace is set. Unlike variable set, the value is
// optional, so neither flag is required and there is no prompt. A value that
// isn't valid UTF-8 is refused: the SDK sends it inside JSON, which would
// replace every invalid byte with U+FFFD.
func readVariableCreateValue(cmd *cobra.Command) (string, error) {
	value, err := cmd.Flags().GetString("value")
	if err != nil {
		return "", err
	}
	file, err := cmd.Flags().GetString("file")
	if err != nil {
		return "", err
	}

	// Changed, not the values: an explicit --value "" with --file is still
	// two values.
	if cmd.Flags().Changed("value") && cmd.Flags().Changed("file") {
		return "", fmt.Errorf("must specify at most one of --value or --file")
	}

	if file != "" {
		var valueBytes []byte
		if file == "-" {
			valueBytes, err = io.ReadAll(cmd.InOrStdin())
			if err != nil {
				return "", fmt.Errorf("failed to read value from stdin: %w", err)
			}
		} else {
			valueBytes, err = os.ReadFile(file)
			if err != nil {
				return "", fmt.Errorf("failed to read file %s: %w", file, err)
			}
		}
		value = string(valueBytes)
	}

	if !utf8.ValidString(value) {
		return "", errors.New("the value is not valid UTF-8, so it can't be stored without corruption; " +
			"create the variable without a value, then set it with 'conjur variable set'")
	}

	trimWhitespace, err := cmd.Flags().GetBool("trim-whitespace")
	if err != nil {
		return "", err
	}
	if trimWhitespace {
		value = strings.TrimSpace(value)
	}
	return value, nil
}

func newVariableMetadata(resp *conjurapi.StaticSecretResponse) variableMetadata {
	return variableMetadata{
		Branch:      resp.Branch,
		Name:        resp.Name,
		MimeType:    resp.MimeType,
		Annotations: resp.Annotations,
	}
}

// addVariableStaticCommands adds create, show and permissions list to the
// variable command. They use the V2 (beta) static secrets API, SaaS only:
// registered on Self-Hosted too, so invoking them gives the platform error
// rather than "unknown command", but hidden there.
func addVariableStaticCommands(variableCmd *cobra.Command, clientFactory variableStaticClientFactoryFunc, hidden bool) {
	createCmd := newVariableCreateCmd(clientFactory)
	showCmd := newVariableShowCmd(clientFactory)
	permissionsCmd := &cobra.Command{
		Use:   "permissions",
		Short: "Show the permissions on a variable (SaaS only)",
	}
	permissionsCmd.AddCommand(newVariablePermissionsListCmd(clientFactory))

	for _, c := range []*cobra.Command{createCmd, showCmd, permissionsCmd} {
		gateVariableStaticCommand(c)
		c.Hidden = hidden
		variableCmd.AddCommand(c)
	}
}

func newVariableCreateCmd(clientFactory variableStaticClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <variable-id>",
		Short: "Create a variable with its MIME type, annotations and permissions (SaaS only)",
		Long: `Create a variable with its MIME type, annotations and permissions, through
the V2 static secrets API of Idira Secrets Manager, SaaS.

The variable's branch and name come from <variable-id>, split at its last
"/": data/apps/db-password creates db-password in branch data/apps. --data
carries the rest of its metadata as a JSON object: "mime_type",
"annotations" and "permissions". If --data also sets "name" or "branch",
they must match <variable-id>.

The value is optional and comes from --value or --file, never from --data.
--file - reads it from stdin. The value is used byte for byte, including any
trailing newline, unless --trim-whitespace is set. It is not printed. A value
that isn't valid UTF-8 is refused; set it with 'conjur variable set'.

Not available on Self-Hosted; there, create variables by loading a policy.

Examples:
- conjur variable create data/apps/db-password --value 's3cr3t'
- conjur variable create data/apps/db-password -f password.txt --trim-whitespace
- printf '%s' 's3cr3t' | conjur variable create data/apps/db-password -f -
- conjur variable create data/apps/config -f config.json --data '{"mime_type": "application/json", "annotations": {"owner": "team-a"}}'
- conjur variable create data/apps/db-password --data '{"permissions": [{"subject": {"kind": "group", "id": "data/apps/devs"}, "privileges": ["read"]}]}'`,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := variableIDArg(cmd, args)
			if err != nil {
				return err
			}
			_, branch, name, _ := splitVariableID(id)

			var data variableCreateData
			if cmd.Flags().Changed("data") {
				raw, err := cmd.Flags().GetString("data")
				if err != nil {
					return err
				}
				if data, err = decodeVariableCreateData(raw); err != nil {
					return err
				}
			}

			if data.Name != "" && data.Name != name {
				return fmt.Errorf("conflicting name: --data sets \"name\" to %q, but variable-id %q names %q", data.Name, id, name)
			}
			if data.Branch != "" && strings.TrimPrefix(data.Branch, "/") != branch {
				return fmt.Errorf("conflicting branch: --data sets \"branch\" to %q, but variable-id %q is in branch %q", data.Branch, id, branch)
			}

			value, err := readVariableCreateValue(cmd)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			// The branch is sent rooted, the form the server reports it in.
			created, err := client.CreateStaticSecret(conjurapi.StaticSecret{
				Branch:      "/" + branch,
				Name:        name,
				MimeType:    data.MimeType,
				Value:       value,
				Annotations: data.Annotations,
				Permissions: data.Permissions,
			})
			if err != nil {
				return err
			}

			return output.Describe(cmd, newVariableMetadata(created))
		},
	}

	cmd.Flags().String("data", "", `The variable's metadata as a JSON object, e.g. {"mime_type": "text/plain", "annotations": {"owner": "team-a"}}`)
	cmd.Flags().StringP("value", "v", "", "The value of the variable")
	cmd.Flags().StringP("file", "f", "", "Set the value of the variable based on file contents. Use \"-\" to read from stdin")
	cmd.Flags().Bool("trim-whitespace", false, "Trim leading and trailing whitespace from the resolved value")

	return cmd
}

func newVariableShowCmd(clientFactory variableStaticClientFactoryFunc) *cobra.Command {
	return &cobra.Command{
		Use:   "show <variable-id>",
		Short: "Show a variable's MIME type and annotations (SaaS only)",
		Long: `Show a variable's metadata: its branch, name, MIME type and annotations,
through the V2 static secrets API of Idira Secrets Manager, SaaS. The value
is not shown; get it with 'conjur variable get'. List its permissions with
'conjur variable permissions list'.

Not available on Self-Hosted; there, use 'conjur resource show'.

Examples:
- conjur variable show data/apps/db-password
- conjur variable show data/apps/db-password --output json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := variableIDArg(cmd, args)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			variable, err := client.GetStaticSecretDetails(id)
			if err != nil {
				return err
			}

			// A variable named "permissions" shares its URL with the parent's
			// permissions route, so make sure the server answered with the
			// variable that was asked for.
			_, branch, name, _ := splitVariableID(id)
			if variable.Name != name || strings.TrimPrefix(variable.Branch, "/") != branch {
				return fmt.Errorf("the server did not return variable %q", id)
			}

			return output.Describe(cmd, newVariableMetadata(variable))
		},
	}
}

func newVariablePermissionsListCmd(clientFactory variableStaticClientFactoryFunc) *cobra.Command {
	return &cobra.Command{
		Use:   "list <variable-id>",
		Short: "List the permissions on a variable (SaaS only)",
		Long: `List every role holding a permission on a variable, with its privileges,
through the V2 static secrets API of Idira Secrets Manager, SaaS.

Not available on Self-Hosted; there, use 'conjur resource permitted-roles'.

Examples:
- conjur variable permissions list data/apps/db-password
- conjur variable permissions list data/apps/db-password --output json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := variableIDArg(cmd, args)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			permissions, err := client.GetStaticSecretPermissions(id)
			if err != nil {
				return err
			}

			return renderPermissions(cmd, permissions.Permission)
		},
	}
}
