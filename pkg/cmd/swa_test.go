package cmd

import (
	"errors"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
)

func TestSWACommand_HasAllResourceSubcommands(t *testing.T) {
	cmd := newSWACommand()

	names := make([]string, 0)
	for _, c := range cmd.Commands() {
		names = append(names, c.Name())
	}

	assert.ElementsMatch(t, []string{"trust-domain", "server-group", "node-group", "server"}, names)
}

func TestWrapSWAErrors_SubstitutesUserMessageWhenDifferent(t *testing.T) {
	leaf := &cobra.Command{
		Use: "leaf",
		RunE: func(cmd *cobra.Command, args []string) error {
			return errors.New("swa: OpTrustDomainsGet: not found [status=404 request_id=abc]")
		},
	}
	root := &cobra.Command{Use: "root"}
	root.AddCommand(leaf)

	wrapSWAErrors(root, func(err error) string { return "trust domain not found" })

	err := leaf.RunE(leaf, nil)
	assert.EqualError(t, err, "trust domain not found")
}

func TestWrapSWAErrors_LeavesUnrecognizedErrorsUnchanged(t *testing.T) {
	leaf := &cobra.Command{
		Use: "leaf",
		RunE: func(cmd *cobra.Command, args []string) error {
			return errors.New("boom")
		},
	}

	wrapSWAErrors(leaf, func(err error) string { return err.Error() })

	err := leaf.RunE(leaf, nil)
	assert.EqualError(t, err, "boom")
}

func TestIsSWACommand(t *testing.T) {
	t.Run("the swa root command itself", func(t *testing.T) {
		swaRoot := &cobra.Command{Use: "swa"}
		assert.True(t, isSWACommand(swaRoot))
	})

	t.Run("a command nested under swa", func(t *testing.T) {
		swaRoot := &cobra.Command{Use: "swa"}
		trustDomain := &cobra.Command{Use: "trust-domain"}
		create := &cobra.Command{Use: "create"}
		trustDomain.AddCommand(create)
		swaRoot.AddCommand(trustDomain)

		assert.True(t, isSWACommand(create))
	})

	t.Run("a command outside the swa tree", func(t *testing.T) {
		other := &cobra.Command{Use: "list"}
		assert.False(t, isSWACommand(other))
	})
}

func TestWrapSWAErrors_LeavesNilErrorUnchanged(t *testing.T) {
	leaf := &cobra.Command{
		Use: "leaf",
		RunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
	}

	wrapSWAErrors(leaf, func(err error) string { return "should never be called" })

	assert.NoError(t, leaf.RunE(leaf, nil))
}

func TestSWAPositionalArgs_RejectsDotSegments(t *testing.T) {
	cmd := &cobra.Command{Use: "get"}

	for _, bad := range []string{"", ".", "..", "a/b", "/"} {
		_, err := swaPositionalArgs(cmd, []string{"td", bad}, "trust-domain", "name")
		assert.Error(t, err, bad)
		assert.Contains(t, err.Error(), "name")

		_, err = swaPositionalArgs(cmd, []string{bad, "x"}, "trust-domain", "name")
		assert.Error(t, err, bad)
		assert.Contains(t, err.Error(), "trust-domain")
	}
}

func TestSWAPositionalArgs_AcceptsOrdinaryNames(t *testing.T) {
	cmd := &cobra.Command{Use: "get"}

	for _, ok := range []string{"td", "my.trust-domain_1", ".hidden", "a..b", "..."} {
		args, err := swaPositionalArgs(cmd, []string{ok}, "name")
		assert.NoError(t, err, ok)
		assert.Equal(t, []string{ok}, args)
	}
}
