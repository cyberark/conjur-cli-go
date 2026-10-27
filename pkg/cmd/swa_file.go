package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/cyberark/conjur-api-go/conjurapi/swa"
	"github.com/spf13/cobra"
)

// addSWAFileFlag registers the --file/-f flag shared by server-group,
// node-group, and server subcommands whose request body has nested
// structure no flag reaches (attestation, workload configuration beyond
// the SPIFFE ID template, server authentication data).
func addSWAFileFlag(cmd *cobra.Command) {
	cmd.Flags().StringP("file", "f", "", "JSON request body. Fields also settable by flags are overridden by whichever flag was explicitly passed. Use '-' to read from stdin. Run with --file <path> --help to see the expected JSON shape.")
}

// swaReadBodyFlag reads --file (if provided) as JSON into target. It
// reports provided=false, with target left untouched, when --file was
// never passed — the caller then builds the request from flags alone.
// '-' reads cmd.InOrStdin() per ADR 3; there is no whitespace-trimming
// option because a JSON body's surrounding whitespace is already
// insignificant to json.Unmarshal.
func swaReadBodyFlag(cmd *cobra.Command, target any) (bool, error) {
	if !cmd.Flags().Changed("file") {
		return false, nil
	}

	path, err := cmd.Flags().GetString("file")
	if err != nil {
		return false, err
	}

	var r io.Reader
	if path == "-" {
		r = cmd.InOrStdin()
	} else {
		f, err := os.Open(path)
		if err != nil {
			return false, fmt.Errorf("failed to open file '%s': %w", path, err)
		}
		defer f.Close()
		r = f
	}

	data, err := io.ReadAll(r)
	if err != nil {
		return false, fmt.Errorf("failed to read request body: %w", err)
	}

	// null decodes without an error and leaves target unchanged, so it would
	// send an empty request.
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return false, errors.New("failed to parse JSON request body: expected a JSON object, got null")
	}

	// Unknown fields are rejected so a typo in a field name fails loudly
	// instead of silently dropping part of the operator's request.
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return false, fmt.Errorf("failed to parse JSON request body: %w", err)
	}
	// Decode reads only the first JSON value, so anything after it is
	// rejected rather than dropped.
	if err := dec.Decode(&json.RawMessage{}); err != io.EOF {
		return false, errors.New("failed to parse JSON request body: unexpected data after the first JSON value")
	}

	return true, nil
}

// setSWAFileSchemaHelp wraps cmd's help func so that --help also shows
// schema's --file JSON shape documentation, but only when --file was
// explicitly passed alongside --help (e.g. `... create --file - --help`) —
// keeping the default --help output free of a long JSON block most callers
// don't need. Cobra parses flags before invoking the help func, so
// cmd.Flags().Changed("file") already reflects the command line by the time
// this runs.
func setSWAFileSchemaHelp(cmd *cobra.Command, schema string) {
	defaultHelpFunc := cmd.HelpFunc()
	cmd.SetHelpFunc(func(c *cobra.Command, args []string) {
		defaultHelpFunc(c, args)
		if c.Flags().Changed("file") {
			c.Println()
			c.Println(schema)
		}
	})
}

// swaApplyResult flattens resource's JSON representation into a map and
// adds an "action" field ("created" or "updated") reporting what Apply
// did, so apply's plain output includes the outcome alongside the
// resource's own fields.
func swaApplyResult(resource any, action swa.ApplyAction) (map[string]any, error) {
	raw, err := json.Marshal(resource)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	m["action"] = string(action)
	return m, nil
}
