package cmd

import (
	"errors"
	"fmt"
	"strings"

	"github.com/cyberark/conjur-cli-go/pkg/output"
	"github.com/cyberark/conjur-cli-go/pkg/prompts"
	"github.com/spf13/cobra"
)

// promptingAvailable, askForValue, and askForSecretValue are
// test-overridable seams for the prompts package functions of the same
// purpose.
var promptingAvailable = prompts.PromptingAvailable
var askForValue = prompts.AskForValue
var askForSecretValue = prompts.AskForSecretValue

// interactivePromptingEnabled reports whether the command was invoked with
// --interactive (or an equivalent --output interactive alias) AND a real
// TTY is available on both stdin and stdout. Both conditions must hold
// before any required-field prompting is attempted, so that --interactive
// passed in a non-TTY context (CI, a pipe, a background subshell) fails
// fast instead of blocking on a read that will never resolve.
//
// The swa command tree is the one exception: it prompts for missing
// required fields whenever a TTY is available, without needing
// --interactive at all — see isSWACommand. A TTY is still required, so
// non-interactive contexts (CI, a pipe) still fail fast rather than
// blocking.
func interactivePromptingEnabled(cmd *cobra.Command) (bool, error) {
	if isSWACommand(cmd) {
		return promptingAvailable(), nil
	}
	_, isInteractive, err := output.FromContext(cmd)
	if err != nil {
		return false, err
	}
	return isInteractive && promptingAvailable(), nil
}

// requirePositionalArgs ensures exactly len(names) positional args are
// present in args, prompting for any missing ones (in order) when
// interactive prompting is available, or failing with a standard
// Cobra-style arity error otherwise.
func requirePositionalArgs(cmd *cobra.Command, args []string, names ...string) ([]string, error) {
	n := len(names)
	if len(args) == n {
		return args, nil
	}

	fail := func() ([]string, error) {
		cmd.Help()
		return nil, fmt.Errorf("accepts %d arg(s), received %d", n, len(args))
	}

	if len(args) > n {
		return fail()
	}

	interactive, err := interactivePromptingEnabled(cmd)
	if err != nil {
		return nil, err
	}
	if !interactive {
		return fail()
	}

	filled := make([]string, len(args), n)
	copy(filled, args)
	for i := len(filled); i < n; i++ {
		value, err := askForValue(names[i])
		if err != nil {
			return nil, err
		}
		filled = append(filled, value)
	}
	return filled, nil
}

// promptForMissingRequiredFlags fills any of the named required flags the
// caller hasn't explicitly set, when interactive prompting is available.
// Intended to be called from a command's PreRunE, before Cobra's own
// ValidateRequiredFlags runs, so a filled-in flag satisfies that check.
// When interactive prompting isn't available, this is a no-op and Cobra's
// ValidateRequiredFlags produces the normal "required flag(s) ... not set"
// error as it does today.
func promptForMissingRequiredFlags(cmd *cobra.Command, names ...string) error {
	interactive, err := interactivePromptingEnabled(cmd)
	if err != nil {
		return err
	}
	if !interactive {
		return nil
	}

	for _, name := range names {
		if cmd.Flags().Changed(name) {
			continue
		}
		value, err := askForValue(name)
		if err != nil {
			return err
		}
		if err := cmd.Flags().Set(name, value); err != nil {
			return err
		}
	}
	return nil
}

// helpOnError wraps a cobra.PositionalArgs validator so that on failure it
// prints the command's help before the error propagates. This is needed
// because fang (see pkg/cmd/style) forces SilenceUsage on the root command,
// so Cobra's own usage output never appears otherwise - the Args slot is
// the only remaining hook that still receives *cobra.Command before RunE.
func helpOnError(validate cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := validate(cmd, args); err != nil {
			cmd.Help()
			return err
		}
		return nil
	}
}

// requireFlags returns a cobra.PositionalArgs-shaped validator (it ignores
// args) that fails if any of the named flags were not explicitly set.
//
// Do not put this in a command's Args field if the command also has
// interactive flag-prompting (promptForMissingRequiredFlags in PreRunE):
// Cobra runs Args before PreRunE, so the check would fire before the prompt
// ever gets a chance to fill the flag in. Use requireFlagsAfterPrompt
// instead for those commands; reserve requireFlags/Args for flags that have
// no prompting fallback.
func requireFlags(names ...string) cobra.PositionalArgs {
	return func(cmd *cobra.Command, _ []string) error {
		var missing []string
		for _, name := range names {
			if !cmd.Flags().Changed(name) {
				missing = append(missing, name)
			}
		}
		if len(missing) > 0 {
			return fmt.Errorf(`required flag(s) "%s" not set`, strings.Join(missing, `", "`))
		}
		return nil
	}
}

// requireFlagsAfterPrompt returns a PreRunE-compatible function that first
// gives interactive prompting (promptForMissingRequiredFlags) a chance to
// fill any of the named flags, then fails - printing help first, since
// fang forces SilenceUsage on the root command - if any are still unset.
// This mirrors the timing of Cobra's own (now-unused) ValidateRequiredFlags,
// which always ran after PreRunE.
func requireFlagsAfterPrompt(names ...string) func(cmd *cobra.Command, args []string) error {
	return func(cmd *cobra.Command, args []string) error {
		if err := promptForMissingRequiredFlags(cmd, names...); err != nil {
			return err
		}
		return helpOnError(requireFlags(names...))(cmd, args)
	}
}

// rejectUnknownSubcommands makes every group command (one with subcommands
// but no Run/RunE of its own) fail on an unrecognized subcommand with
// Cobra's "Did you mean this?" suggestions, instead of silently printing
// help and exiting 0. Cobra only does this natively for the root command:
// for a non-runnable group, execute() returns flag.ErrHelp before Args is
// consulted, so the group has to be made runnable. Bare `group` still
// shows help.
func rejectUnknownSubcommands(cmd *cobra.Command) {
	for _, c := range cmd.Commands() {
		rejectUnknownSubcommands(c)
	}
	if !cmd.HasParent() || !cmd.HasSubCommands() || cmd.Runnable() {
		return
	}
	// SuggestionsFor, unlike Cobra's own root-level path, does not default
	// this itself (0 would only match exact names).
	if cmd.SuggestionsMinimumDistance <= 0 {
		cmd.SuggestionsMinimumDistance = 2
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		if len(args) == 0 {
			return c.Help()
		}
		msg := fmt.Sprintf("unknown command %q for %q", args[0], c.CommandPath())
		if s := c.SuggestionsFor(args[0]); len(s) > 0 {
			msg += "\n\nDid you mean this?\n\t" + strings.Join(s, "\n\t")
		}
		return errors.New(msg)
	}
}
