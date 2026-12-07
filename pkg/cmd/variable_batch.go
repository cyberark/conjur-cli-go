package cmd

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/cyberark/conjur-cli-go/pkg/clients"
	"github.com/cyberark/conjur-cli-go/pkg/output"
	"github.com/spf13/cobra"
)

// exitPartialFailure is what variable get --status exits with when some, but
// not all, of the variables could be retrieved.
const exitPartialFailure = 2

// variableStatusConfig is a test-overridable seam for the profile
// requireVariableStatusPlatform checks.
var variableStatusConfig = func() (conjurapi.Config, error) {
	return clients.LoadAndValidateConjurConfig(0)
}

var errVariableStatusSelfHosted = errors.New("conjur variable get --status is not supported on Self-Hosted: " +
	"it reads through the V2 batch API of Idira Secrets Manager, SaaS. On Self-Hosted, get several variables with " +
	"'conjur variable get -i <variable-id>,<variable-id>'")

// requireVariableStatusPlatform fails with errVariableStatusSelfHosted unless
// the active profile can reach the V2 batch API. The capability registry
// marks that API SaaS-only, so "unsupported" here means a Self-Hosted
// profile.
//
// conjurapi refuses batch calls on Self-Hosted as well, but only once a
// client exists, so a Self-Hosted user would first be asked to log in.
// Checking here, before the client is built, decides it locally.
func requireVariableStatusPlatform() error {
	config, err := variableStatusConfig()
	if err != nil {
		return err
	}
	return requireSaaSCapability(config, contract.CapabilityBatchRetrieveSecretsV2, errVariableStatusSelfHosted)
}

// requireSaaSCapability fails unless config's backend has cap, a SaaS-only
// capability: with selfHosted on a Self-Hosted profile, and on SaaS with the
// SDK's own error, which says when the API isn't released yet.
func requireSaaSCapability(config conjurapi.Config, cap contract.Capability, selfHosted error) error {
	if capabilityAvailable(config, cap) {
		return nil
	}
	if !config.IsSaaS() {
		return selfHosted
	}
	noVersion := func() (string, error) { return "", errServerVersionNotCached }
	if err := contract.CheckCapability(cap, true, noVersion); err != nil {
		return err
	}
	return selfHosted
}

// variableGetIDs returns the variable IDs variable get was given: --id, or the
// lines of --file, where "-" reads stdin. Only the line ending is stripped
// from each line, and empty lines are skipped. Duplicates are dropped, keeping
// the first.
func variableGetIDs(cmd *cobra.Command) ([]string, error) {
	ids, err := cmd.Flags().GetStringSlice("id")
	if err != nil {
		return nil, err
	}
	file, err := cmd.Flags().GetString("file")
	if err != nil {
		return nil, err
	}

	if file != "" {
		if len(ids) > 0 {
			return nil, errors.New("must specify the variable IDs with --id or --file, not both")
		}
		var data []byte
		if file == "-" {
			data, err = io.ReadAll(cmd.InOrStdin())
			if err != nil {
				return nil, fmt.Errorf("failed to read variable IDs from stdin: %w", err)
			}
		} else {
			data, err = os.ReadFile(file)
			if err != nil {
				return nil, fmt.Errorf("failed to read file %s: %w", file, err)
			}
		}
		for line := range strings.SplitSeq(string(data), "\n") {
			if line = strings.TrimSuffix(line, "\r"); line != "" {
				ids = append(ids, line)
			}
		}
		if len(ids) == 0 {
			return nil, fmt.Errorf("no variable IDs in %s", fileLabel(file))
		}
	}

	unique := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	return unique, nil
}

func fileLabel(file string) string {
	if file == "-" {
		return "stdin"
	}
	return file
}

// requireVariableIDs is variable get's PreRunE: --id is required unless --file
// gives the IDs. With neither, it prompts for --id as before when interactive
// prompting is available. --status first checks the platform, so a
// Self-Hosted user gets the platform error rather than a usage one.
func requireVariableIDs(cmd *cobra.Command, args []string) error {
	status, err := cmd.Flags().GetBool("status")
	if err != nil {
		return err
	}
	if status {
		if err := requireVariableStatusPlatform(); err != nil {
			return err
		}
		// A partial result is an error with its own exit code, not a usage
		// mistake, so don't print the usage after the result.
		cmd.SilenceUsage = true
	}
	if cmd.Flags().Changed("file") {
		return nil
	}
	return requireFlagsAfterPrompt("id")(cmd, args)
}

// variableAccount is the account of the "variable get" client, which the IDs'
// account:variable: prefix is checked against.
func variableAccount(client variableGetClient) string {
	if c, ok := client.(v2BatchVariableClient); ok {
		return c.account
	}
	return ""
}

// getVariableStatuses fetches ids through the V2 batch API and prints every
// variable with its status, value and description. A variable that can't be
// retrieved doesn't stop the others. It exits with exitPartialFailure if some
// of them couldn't be retrieved and with 1 if none could; with --output json,
// yaml, custom-columns or go-template that error isn't printed, since the
// result already carries each status.
//
// The IDs are sent in the form the V2 API takes: without the account and kind
// prefix and one leading "/" (see v2Identifier). The V2 API refuses a whole
// request that names a variable outside the data branch or under
// data/dynamic/, so those aren't sent: each is listed after the others as not
// retrieved (see unbatchableVariableStatus).
func getVariableStatuses(cmd *cobra.Command, client variableV2Batcher, account string, ids []string) error {
	identifiers := make([]string, 0, len(ids))
	var unbatchable []string
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		identifier := v2Identifier(account, id)
		if identifier == "" || seen[identifier] {
			continue
		}
		seen[identifier] = true
		if v2Addressable(identifier) {
			identifiers = append(identifiers, identifier)
		} else {
			unbatchable = append(unbatchable, id)
		}
	}
	if len(identifiers) == 0 && len(unbatchable) == 0 {
		return errors.New("must specify at least one variable ID")
	}

	// The API takes at most MaxSecretsInSingleBatch IDs, so more are split
	// into several requests.
	secrets := make([]conjurapi.SecretValue, 0, len(identifiers)+len(unbatchable))
	for chunk := range slices.Chunk(identifiers, conjurapi.MaxSecretsInSingleBatch) {
		resp, err := client.BatchRetrieveSecretsSafe(chunk)
		if err != nil {
			return err
		}
		secrets = append(secrets, resp.Secrets...)
	}
	for _, id := range unbatchable {
		secrets = append(secrets, unbatchableVariableStatus(id))
	}

	format, isInteractive, err := output.FromContext(cmd)
	if err != nil {
		return err
	}
	if isInteractive || format.Type != output.FormatPlain {
		err = output.Emit(cmd, secrets)
	} else {
		err = output.PlainList(cmd, secrets)
	}
	if err != nil {
		return err
	}

	retrieved := 0
	for _, s := range secrets {
		if s.Status == http.StatusOK || s.Status == http.StatusNoContent {
			retrieved++
		}
	}
	if retrieved == len(secrets) {
		return nil
	}
	failure := &exitCodeError{
		code: exitPartialFailure,
		err:  fmt.Errorf("%d of the %d variables could not be retrieved", len(secrets)-retrieved, len(secrets)),
		// Formats meant for scripts already carry each status.
		silent: !isInteractive && format.Type != output.FormatPlain && format.Type != output.FormatTable,
	}
	if retrieved == 0 {
		failure.code = 1
		failure.err = fmt.Errorf("none of the %d variables could be retrieved", len(secrets))
	}
	return failure
}

// unbatchableVariableStatus is the result for id, a variable the V2 batch API
// doesn't take: not retrieved, with 422 (what the API answers for it) and a
// description that says how to read it instead. It isn't read at all.
func unbatchableVariableStatus(id string) conjurapi.SecretValue {
	return conjurapi.SecretValue{
		ID:     id,
		Status: http.StatusUnprocessableEntity,
		Description: "--status reads only variables under data/, outside data/dynamic/; " +
			"get this one with 'conjur variable get -i " + id + "'",
	}
}
