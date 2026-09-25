package cmd

import (
	"github.com/cyberark/conjur-cli-go/pkg/output"
	"github.com/spf13/cobra"
)

// addSWAInspectFlag registers the --inspect/-i flag shared by SWA list
// commands: by default they print names only, mirroring conjur list.
func addSWAInspectFlag(cmd *cobra.Command) {
	cmd.Flags().BoolP("inspect", "i", false, "List all fields instead of names only")
}

// swaListEmit prints items as names only, unless --inspect was passed, in
// which case it prints the full items. Unlike output.PlainListOrJSON, an
// omitted --output renders as a plain table rather than falling back to
// pretty JSON: SWA lists want plain as their default, not JSON.
func swaListEmit[T any](cmd *cobra.Command, items []T, name func(T) string) error {
	inspect, err := cmd.Flags().GetBool("inspect")
	if err != nil {
		return err
	}

	var data any
	if inspect {
		data = items
	} else {
		names := make([]string, len(items))
		for i, item := range items {
			names[i] = name(item)
		}
		data = names
	}

	format, isInteractive, err := output.FromContext(cmd)
	if err != nil {
		return err
	}
	if isInteractive || format.Type != output.FormatPlain {
		return output.Emit(cmd, data)
	}
	return output.PlainList(cmd, data)
}
