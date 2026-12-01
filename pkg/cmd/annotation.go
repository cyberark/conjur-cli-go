package cmd

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-cli-go/pkg/clients"
	"github.com/cyberark/conjur-cli-go/pkg/output"
	"github.com/spf13/cobra"
)

// annotationClient is the subset of *conjurapi.ClientV2 the annotation
// commands use.
type annotationClient interface {
	SetAnnotation(kind conjurapi.AnnotationKind, identifier string, annotationName string, value string) error
	GetAnnotation(kind conjurapi.AnnotationKind, identifier string, annotationName string) (string, error)
	ListAnnotations(kind conjurapi.AnnotationKind, identifier string) (map[string]string, error)
	DeleteAnnotation(kind conjurapi.AnnotationKind, identifier string, annotationName string) error
}

type annotationClientFactoryFunc func(*cobra.Command) (annotationClient, error)

// annotationTarget is the resource an annotation command acts on.
type annotationTarget struct {
	Kind       conjurapi.AnnotationKind
	Identifier string
}

// annotationKindCapability is the API that annotations of each kind need.
var annotationKindCapability = map[conjurapi.AnnotationKind]contract.Capability{
	conjurapi.AnnotationKindGroup:    contract.CapabilityGroupsV2,
	conjurapi.AnnotationKindBranch:   contract.CapabilityBranchAnnotationsV2,
	conjurapi.AnnotationKindWorkload: contract.CapabilityWorkloadV2,
}

// annotationClientFactory returns an authenticated v2 client for cmd.
func annotationClientFactory(cmd *cobra.Command) (annotationClient, error) {
	client, err := clients.AuthenticatedConjurV2ClientForCommand(cmd)
	if err != nil {
		return nil, err
	}
	return client, nil
}

// addAnnotationKindFlag registers the required --kind flag on cmd.
func addAnnotationKindFlag(cmd *cobra.Command) {
	cmd.Flags().StringP(
		"kind",
		"k",
		"",
		fmt.Sprintf(
			"(Required) The kind of resource the annotation is on, one of: %s",
			strings.Join(conjurapi.SupportedAnnotationKindNames(), " | "),
		),
	)
}

// addAnnotationNameFlag registers the required --name flag on cmd.
func addAnnotationNameFlag(cmd *cobra.Command) {
	cmd.Flags().StringP("name", "n", "", "(Required) The name of the annotation")
}

// addAnnotationValueFlag registers the required --value flag on cmd.
func addAnnotationValueFlag(cmd *cobra.Command) {
	cmd.Flags().StringP("value", "v", "", "(Required) The value of the annotation")
}

// resolveAnnotationTarget pairs identifier with the kind read from --kind. It
// returns an error if identifier is empty. An unknown kind is rejected by the
// SDK.
func resolveAnnotationTarget(cmd *cobra.Command, identifier string) (annotationTarget, error) {
	raw, err := cmd.Flags().GetString("kind")
	if err != nil {
		return annotationTarget{}, err
	}
	if identifier == "" {
		return annotationTarget{}, errors.New("Must specify a resource identifier")
	}
	// Checked again here because an interactive user may have picked the kind
	// at the prompt, after the PreRunE gate saw none.
	if err := requireAnnotationKindCapability(cmd, conjurapi.AnnotationKind(raw)); err != nil {
		return annotationTarget{}, err
	}
	return annotationTarget{Kind: conjurapi.AnnotationKind(raw), Identifier: identifier}, nil
}

// String returns the target as kind:identifier.
func (t annotationTarget) String() string {
	return string(t.Kind) + ":" + t.Identifier
}

// resolveAnnotationName returns the value of --name. It returns an error if
// the name is empty.
func resolveAnnotationName(cmd *cobra.Command) (string, error) {
	name, err := cmd.Flags().GetString("name")
	if err != nil {
		return "", err
	}
	if name == "" {
		return "", errors.New("Must specify --name")
	}
	return name, nil
}

// newAnnotationCommand returns the annotation command with its set, get, list and
// delete subcommands.
func newAnnotationCommand(clientFactory annotationClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "annotation",
		Short: "Manage annotations on a resource (beta)",
		Long: `Manage annotations on a resource (beta)

Set, get, list and delete the annotations on a branch, group or workload.

These commands are in beta. Their flags and output may change in a later
release. Group annotations are available on Conjur Cloud and Self-Hosted;
branch and workload annotations are available only on Conjur Cloud.

Supported kinds: ` + strings.Join(conjurapi.SupportedAnnotationKindNames(), ", ") + `

Examples:

- conjur annotation set data/team -k branch -n owner -v team-a
- conjur annotation get data/team/devs -k group -n owner
- conjur annotation list data/team/app -k workload
- conjur annotation delete data/team -k branch -n owner`,
	}

	cmd.AddCommand(newAnnotationSetCmd(clientFactory))
	cmd.AddCommand(newAnnotationGetCmd(clientFactory))
	cmd.AddCommand(newAnnotationListCmd(clientFactory))
	cmd.AddCommand(newAnnotationDeleteCmd(clientFactory))
	for _, sub := range cmd.Commands() {
		gateCommand(sub, func(c *cobra.Command) error {
			kind, err := c.Flags().GetString("kind")
			if err != nil {
				return err
			}
			return requireAnnotationKindCapability(c, conjurapi.AnnotationKind(kind))
		})
	}

	return cmd
}

// requireAnnotationKindCapability fails unless the profile can reach the API
// that annotations of kind need. Without a kind it checks group annotations,
// the only kind Self-Hosted has; an unknown kind is left to the SDK, which
// refuses it.
func requireAnnotationKindCapability(cmd *cobra.Command, kind conjurapi.AnnotationKind) error {
	if kind == "" {
		kind = conjurapi.AnnotationKindGroup
	}
	cap, ok := annotationKindCapability[kind]
	if !ok {
		return nil
	}
	return requireCapability(cmd, cap, "")
}

// newAnnotationSetCmd returns the annotation set command.
func newAnnotationSetCmd(clientFactory annotationClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set <resource-id>",
		Short: "Set an annotation on a resource (beta)",
		Long: `Set an annotation on a resource (beta)

This command requires a [resource-id], the resource kind [-k|--kind], the
annotation name [-n|--name] and its value [-v|--value].

Setting an annotation creates it or replaces its value. Other annotations on
the resource are left unchanged, so concurrent changes to different
annotations do not overwrite each other.

The value cannot be empty or only whitespace. To remove an annotation, use
'conjur annotation delete'.

The service limits the length of annotation names and values, and a
resource can hold at most 20 annotations. Some workload annotations, such as
type, are managed by Conjur and cannot be set.

Examples:

- conjur annotation set data/team -k branch -n owner -v team-a
- conjur annotation set data/team/devs -k group -n cost-center -v 1234
- conjur annotation set data/team/app -k workload -n team/owner -v alice`,
		SilenceUsage: true,
		PreRunE:      requireFlagsAfterPrompt("name", "value", "kind"),
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "resource-id")
			if err != nil {
				return err
			}

			target, err := resolveAnnotationTarget(cmd, args[0])
			if err != nil {
				return err
			}

			name, err := resolveAnnotationName(cmd)
			if err != nil {
				return err
			}

			value, err := cmd.Flags().GetString("value")
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			if err := client.SetAnnotation(target.Kind, target.Identifier, name, value); err != nil {
				return err
			}

			result := map[string]any{
				"resource": map[string]string{"kind": string(target.Kind), "id": target.Identifier},
				"name":     name,
				"value":    value,
				"status":   "set",
			}
			return output.Describe(cmd, result,
				output.WithDescribeFields(
					output.DescribeField{Label: "Resource", Value: target.String()},
					output.DescribeField{Label: "Annotation", Value: name},
					output.DescribeField{Label: "Value", Value: value},
					output.DescribeField{Label: "Status", Value: "set"},
				))
		},
	}

	addAnnotationNameFlag(cmd)
	addAnnotationValueFlag(cmd)
	addAnnotationKindFlag(cmd)
	return cmd
}

// newAnnotationGetCmd returns the annotation get command.
func newAnnotationGetCmd(clientFactory annotationClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get <resource-id>",
		Short: "Get the value of an annotation on a resource (beta)",
		Long: `Get the value of an annotation on a resource (beta)

This command requires a [resource-id], the resource kind [-k|--kind] and the
annotation name [-n|--name]. It prints the annotation's value. If the
resource has no annotation with that name, it fails with a not found error.

Examples:

- conjur annotation get data/team -k branch -n owner
- conjur annotation get data/team/devs -k group -n cost-center
- conjur annotation get data/team/app -k workload -n team/owner --output json`,
		SilenceUsage: true,
		PreRunE:      requireFlagsAfterPrompt("name", "kind"),
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "resource-id")
			if err != nil {
				return err
			}

			target, err := resolveAnnotationTarget(cmd, args[0])
			if err != nil {
				return err
			}

			name, err := resolveAnnotationName(cmd)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			value, err := client.GetAnnotation(target.Kind, target.Identifier, name)
			if err != nil {
				return err
			}

			return output.Plain(cmd, map[string]any{"name": name, "value": value}, func() error {
				// PlainList, not PlainBare: the value comes from the service, and
				// PlainList drops the control and bidi characters a terminal would act on.
				return output.PlainList(cmd, []string{value})
			})
		},
	}

	addAnnotationNameFlag(cmd)
	addAnnotationKindFlag(cmd)
	return cmd
}

// newAnnotationListCmd returns the annotation list command.
func newAnnotationListCmd(clientFactory annotationClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list <resource-id>",
		Short: "List the annotations on a resource (beta)",
		Long: `List the annotations on a resource (beta)

This command requires a [resource-id] and the resource kind [-k|--kind]. It
prints each annotation as name=value, one per line, sorted by name. Values
are printed as they are, so a value that contains a newline spans several
lines; use --json to parse the output in scripts.

Examples:

- conjur annotation list data/team -k branch
- conjur annotation list data/team/devs -k group
- conjur annotation list data/team/app -k workload --output json`,
		SilenceUsage: true,
		PreRunE:      requireFlagsAfterPrompt("kind"),
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "resource-id")
			if err != nil {
				return err
			}

			target, err := resolveAnnotationTarget(cmd, args[0])
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			annotations, err := client.ListAnnotations(target.Kind, target.Identifier)
			if err != nil {
				return err
			}
			if annotations == nil {
				annotations = map[string]string{}
			}

			format, isInteractive, err := output.FromContext(cmd)
			if err != nil {
				return err
			}
			if !isInteractive && format.Type == output.FormatTable {
				return output.Emit(cmd, annotationRows(annotations))
			}

			return output.Plain(cmd, annotations, func() error {
				return output.PlainList(cmd, annotationLines(annotations))
			})
		},
	}

	addAnnotationKindFlag(cmd)
	return cmd
}

// newAnnotationDeleteCmd returns the annotation delete command.
func newAnnotationDeleteCmd(clientFactory annotationClientFactoryFunc) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <resource-id>",
		Short: "Delete an annotation from a resource (beta)",
		Long: `Delete an annotation from a resource (beta)

This command requires a [resource-id], the resource kind [-k|--kind] and the
annotation name [-n|--name]. If the resource has no annotation with that
name, it fails with a not found error.

Examples:

- conjur annotation delete data/team -k branch -n owner
- conjur annotation delete data/team/devs -k group -n cost-center
- conjur annotation delete data/team/app -k workload -n team/owner`,
		SilenceUsage: true,
		PreRunE:      requireFlagsAfterPrompt("name", "kind"),
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := requirePositionalArgs(cmd, args, "resource-id")
			if err != nil {
				return err
			}

			target, err := resolveAnnotationTarget(cmd, args[0])
			if err != nil {
				return err
			}

			name, err := resolveAnnotationName(cmd)
			if err != nil {
				return err
			}

			client, err := clientFactory(cmd)
			if err != nil {
				return err
			}

			if err := client.DeleteAnnotation(target.Kind, target.Identifier, name); err != nil {
				return err
			}

			result := map[string]any{
				"resource": map[string]string{"kind": string(target.Kind), "id": target.Identifier},
				"name":     name,
				"status":   "deleted",
			}
			return output.Describe(cmd, result,
				output.WithDescribeFields(
					output.DescribeField{Label: "Resource", Value: target.String()},
					output.DescribeField{Label: "Annotation", Value: name},
					output.DescribeField{Label: "Status", Value: "deleted"},
				))
		},
	}

	addAnnotationNameFlag(cmd)
	addAnnotationKindFlag(cmd)
	return cmd
}

// annotationLines returns annotations as name=value lines sorted by name.
func annotationLines(annotations map[string]string) []string {
	names := sortedAnnotationNames(annotations)
	lines := make([]string, len(names))
	for i, name := range names {
		lines[i] = name + "=" + annotations[name]
	}
	return lines
}

// annotationRows returns annotations as name/value rows sorted by name, so
// --output table shows one row per annotation rather than a column for each.
func annotationRows(annotations map[string]string) []map[string]string {
	names := sortedAnnotationNames(annotations)
	rows := make([]map[string]string, len(names))
	for i, name := range names {
		rows[i] = map[string]string{"name": name, "value": annotations[name]}
	}
	return rows
}

func sortedAnnotationNames(annotations map[string]string) []string {
	names := make([]string, 0, len(annotations))
	for name := range annotations {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func init() {
	cmd := newAnnotationCommand(annotationClientFactory)
	// Hidden only where no kind is available: Self-Hosted has group
	// annotations from the V2 API version on.
	hideUnlessAvailable(cmd, contract.CapabilityGroupsV2)
	rootCmd.AddCommand(cmd)
}
