package cmd

import (
	"bytes"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
)

func newUnknownSubcommandTestTree() (*cobra.Command, *bool) {
	ran := false
	root := &cobra.Command{Use: "root"}
	group := &cobra.Command{Use: "group"}
	nested := &cobra.Command{Use: "nested"}
	nested.AddCommand(&cobra.Command{Use: "list", Run: func(*cobra.Command, []string) { ran = true }})
	group.AddCommand(nested)
	group.AddCommand(&cobra.Command{Use: "delete", Run: func(*cobra.Command, []string) {}})
	root.AddCommand(group)
	rejectUnknownSubcommands(root)
	root.SetOut(new(bytes.Buffer))
	root.SetErr(new(bytes.Buffer))
	return root, &ran
}

func TestRejectUnknownSubcommands_SuggestsNested(t *testing.T) {
	root, _ := newUnknownSubcommandTestTree()
	root.SetArgs([]string{"group", "nested", "lst"})

	err := root.Execute()

	assert.ErrorContains(t, err, `unknown command "lst" for "root group nested"`)
	assert.ErrorContains(t, err, "Did you mean this?")
	assert.ErrorContains(t, err, "list")
}

func TestRejectUnknownSubcommands_NoSuggestionStillErrors(t *testing.T) {
	root, _ := newUnknownSubcommandTestTree()
	root.SetArgs([]string{"group", "zzzzzz"})

	err := root.Execute()

	assert.ErrorContains(t, err, `unknown command "zzzzzz"`)
	assert.NotContains(t, err.Error(), "Did you mean")
}

func TestRejectUnknownSubcommands_BareGroupShowsHelp(t *testing.T) {
	root, _ := newUnknownSubcommandTestTree()
	out := new(bytes.Buffer)
	root.SetOut(out)
	root.SetArgs([]string{"group"})

	assert.NoError(t, root.Execute())
	assert.Contains(t, out.String(), "Available Commands")
}

func TestRejectUnknownSubcommands_ValidSubcommandStillRuns(t *testing.T) {
	root, ran := newUnknownSubcommandTestTree()
	root.SetArgs([]string{"group", "nested", "list"})

	assert.NoError(t, root.Execute())
	assert.True(t, *ran)
}
