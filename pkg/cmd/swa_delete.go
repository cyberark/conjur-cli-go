package cmd

import (
	"errors"
	"fmt"

	"github.com/cyberark/conjur-cli-go/pkg/prompts"
	"github.com/spf13/cobra"
)

// askForConfirmation is a test-overridable seam for prompts.Confirm.
var askForConfirmation = prompts.Confirm

// addSWAForceFlag registers --force on swa delete commands, letting
// non-interactive callers (CI, scripts) skip the confirmation prompt.
func addSWAForceFlag(cmd *cobra.Command) {
	cmd.Flags().Bool("force", false, "Delete without asking for confirmation. Required when no terminal is available.")
}

// confirmSWADelete gates a destructive swa delete. With --force it proceeds
// silently; with a TTY it asks the user to confirm; otherwise it refuses,
// so a piped/CI invocation never deletes without an explicit opt-in.
// what describes the resource (and anything removed along with it).
func confirmSWADelete(cmd *cobra.Command, what string) error {
	force, err := cmd.Flags().GetBool("force")
	if err != nil {
		return err
	}
	if force {
		return nil
	}
	if !promptingAvailable() {
		return errors.New("refusing to delete without confirmation in non-interactive mode; pass --force to proceed")
	}
	ok, err := askForConfirmation(fmt.Sprintf("Delete %s? This cannot be undone.", what))
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("deletion cancelled")
	}
	return nil
}
