package cmd

import (
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"

	"github.com/cyberark/conjur-api-go/conjurapi/swa"
	"github.com/spf13/cobra"
)

var attestationConfigurationType = reflect.TypeOf(swa.AttestationConfiguration{})

// attestationTypeNames returns the attestation type names --attestation
// accepts, derived from AttestationConfiguration's JSON field names so the
// allowed set can't drift from the API's actual struct.
func attestationTypeNames() []string {
	t := attestationConfigurationType
	names := make([]string, 0, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// newAttestationConfiguration builds an AttestationConfiguration with the
// sub-object matching typeName set to its zero value. It only selects the
// attestation type with default settings — anything beyond that requires
// --file.
func newAttestationConfiguration(typeName string) (*swa.AttestationConfiguration, error) {
	t := attestationConfigurationType
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name != typeName {
			continue
		}
		cfg := &swa.AttestationConfiguration{}
		reflect.ValueOf(cfg).Elem().Field(i).Set(reflect.New(field.Type.Elem()))
		return cfg, nil
	}
	return nil, fmt.Errorf("invalid attestation type %q (allowed: %s)", typeName, strings.Join(attestationTypeNames(), ", "))
}

func addSWAAttestationFlag(cmd *cobra.Command) {
	cmd.Flags().String("attestation", "",
		fmt.Sprintf("Attestation type to enable with default settings (%s); for detailed configuration use --file",
			strings.Join(attestationTypeNames(), ", ")))
}

// attestationRequiredFlag maps the attestation types whose required field
// is caller-specific data (not something a default could stand in for) to
// the flag that supplies it: gcp_service_account and gemini_enterprise each
// need an allow-list only the caller knows, and x509pop needs a CA
// certificate. aws_iid and k8s_psat have no required fields and aren't
// listed here.
var attestationRequiredFlag = map[string]string{
	"gcp_service_account": "allowed-project-ids",
	"gemini_enterprise":   "allowed-org-ids",
	"x509pop":             "ca-certificate-file",
}

func addAttestationRequiredFlags(cmd *cobra.Command) {
	cmd.Flags().StringSlice("allowed-project-ids", nil, "GCP project IDs allowed to attest (required with --attestation gcp_service_account)")
	cmd.Flags().StringSlice("allowed-org-ids", nil, "GCP organization IDs allowed to attest (required with --attestation gemini_enterprise)")
	cmd.Flags().String("ca-certificate-file", "", "Path to a PEM-encoded CA certificates file (required with --attestation x509pop)")
}

// checkAttestationFlagMismatch rejects an attestation companion flag
// (--allowed-project-ids, --allowed-org-ids, --ca-certificate-file) passed
// without --attestation, or alongside an --attestation type it doesn't
// belong to (e.g. --attestation aws_iid --allowed-org-ids ...) — both would
// otherwise be silently ignored by fillAttestationRequiredFields, which
// only reads the one companion flag matching typeName. typeName is ""
// when --attestation wasn't passed.
//
// Each message leads with the word "flag", not the flag name itself: the
// shared error printer capitalizes the whole first whitespace-delimited
// token (see fang's titleFirstWord/cases.Title), which would otherwise
// title-case every hyphen-separated segment of "--allowed-org-ids" into
// "--Allowed-Org-Ids".
func checkAttestationFlagMismatch(cmd *cobra.Command, typeName string) error {
	wantFlag := attestationRequiredFlag[typeName]
	for _, flagName := range attestationCompanionFlagNames() {
		if !cmd.Flags().Changed(flagName) {
			continue
		}
		if typeName == "" {
			return fmt.Errorf("flag --%s requires --attestation", flagName)
		}
		if flagName != wantFlag {
			return fmt.Errorf("flag --%s is not used by attestation type %q", flagName, typeName)
		}
	}
	return nil
}

func attestationCompanionFlagNames() []string {
	names := make([]string, 0, len(attestationRequiredFlag))
	for _, flagName := range attestationRequiredFlag {
		names = append(names, flagName)
	}
	sort.Strings(names)
	return names
}

// buildAttestationFromFlags builds an AttestationConfiguration from
// --attestation and its companion flags, or returns nil if --attestation
// wasn't passed. It always runs checkAttestationFlagMismatch first, even
// when --attestation is absent, so a companion flag passed on its own
// fails clearly rather than being silently ignored.
func buildAttestationFromFlags(cmd *cobra.Command) (*swa.AttestationConfiguration, error) {
	var typeName string
	if cmd.Flags().Changed("attestation") {
		v, err := cmd.Flags().GetString("attestation")
		if err != nil {
			return nil, err
		}
		typeName = v
	}

	if err := checkAttestationFlagMismatch(cmd, typeName); err != nil {
		return nil, err
	}
	if typeName == "" {
		return nil, nil
	}

	cfg, err := newAttestationConfiguration(typeName)
	if err != nil {
		return nil, err
	}
	if err := fillAttestationRequiredFields(cmd, typeName, cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

// fillAttestationRequiredFields populates the fields newAttestationConfiguration
// left zero-valued when typeName needs data no default could supply. It
// prompts for the companion flag when interactive prompting is available
// (see promptForMissingRequiredFlags), then fails clearly — instead of
// sending an incomplete request the server would reject — if the value is
// still missing.
func fillAttestationRequiredFields(cmd *cobra.Command, typeName string, cfg *swa.AttestationConfiguration) error {
	flagName, needed := attestationRequiredFlag[typeName]
	if !needed {
		return nil
	}

	if err := promptForMissingRequiredFlags(cmd, flagName); err != nil {
		return err
	}
	if !cmd.Flags().Changed(flagName) {
		return fmt.Errorf("attestation type %q requires --%s", typeName, flagName)
	}

	switch typeName {
	case "gcp_service_account":
		ids, err := cmd.Flags().GetStringSlice(flagName)
		if err != nil {
			return err
		}
		cfg.GcpServiceAccount.AllowedProjectIds = ids
	case "gemini_enterprise":
		ids, err := cmd.Flags().GetStringSlice(flagName)
		if err != nil {
			return err
		}
		cfg.GeminiEnterprise.AllowedOrgIds = ids
	case "x509pop":
		path, err := cmd.Flags().GetString(flagName)
		if err != nil {
			return err
		}
		pem, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("failed to read CA certificate file '%s': %w", path, err)
		}
		cfg.X509pop.CaCertificates = string(pem)
	}
	return nil
}
