package cmd

import (
	"errors"
	"testing"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-api-go/conjurapi/contract"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Command tests run against a SaaS profile unless they set another one with
// withCapabilityPlatform, so they don't depend on the user's .conjurrc.
func init() {
	capabilityConfig = func() (conjurapi.Config, error) {
		return conjurapi.Config{Environment: conjurapi.EnvironmentSaaS}, nil
	}
}

// withCapabilityPlatform points the capability gate at config for the
// duration of the test.
func withCapabilityPlatform(t *testing.T, config conjurapi.Config) {
	t.Helper()
	orig := capabilityConfig
	t.Cleanup(func() { capabilityConfig = orig })
	capabilityConfig = func() (conjurapi.Config, error) { return config, nil }
}

func selfHosted(version string) conjurapi.Config {
	return conjurapi.Config{Environment: conjurapi.EnvironmentSH, ServerVersion: version}
}

func TestRequireCapability(t *testing.T) {
	cmd := &cobra.Command{Use: "verb"}
	(&cobra.Command{Use: "conjur"}).AddCommand(cmd)

	t.Run("lets SaaS through for a SaaS-only API", func(t *testing.T) {
		withCapabilityPlatform(t, conjurapi.Config{Environment: conjurapi.EnvironmentSaaS})
		assert.NoError(t, requireCapability(cmd, contract.CapabilityWorkloadV2, ""))
	})

	t.Run("refuses a SaaS-only API on Self-Hosted with the SDK's reason", func(t *testing.T) {
		withCapabilityPlatform(t, selfHosted(contract.V2MinVersion))
		err := requireCapability(cmd, contract.CapabilityWorkloadV2, "")

		var notSupported *contract.FeatureNotSupportedError
		require.ErrorAs(t, err, &notSupported)
		assert.EqualError(t, err, "conjur verb: Workload API is not supported in Idira Secrets Manager/Conjur OSS")
	})

	t.Run("adds the hint after the SDK's reason", func(t *testing.T) {
		withCapabilityPlatform(t, selfHosted(contract.V2MinVersion))
		err := requireCapability(cmd, contract.CapabilityWorkloadV2, "On Self-Hosted, define hosts in policy with 'conjur policy load'")

		var notSupported *contract.FeatureNotSupportedError
		require.ErrorAs(t, err, &notSupported)
		assert.EqualError(t, err, "conjur verb: Workload API is not supported in Idira Secrets Manager/Conjur OSS. "+
			"On Self-Hosted, define hosts in policy with 'conjur policy load'")
	})

	t.Run("refuses Self-Hosted older than the API", func(t *testing.T) {
		withCapabilityPlatform(t, selfHosted("1.28.0"))
		assert.EqualError(t, requireCapability(cmd, contract.CapabilityGroupsV2, ""),
			"conjur verb: Group API is not supported in Idira Secrets Manager versions older than "+contract.V2MinVersion)
	})

	t.Run("lets a new enough Self-Hosted through", func(t *testing.T) {
		withCapabilityPlatform(t, selfHosted(contract.V2MinVersion))
		assert.NoError(t, requireCapability(cmd, contract.CapabilityGroupsV2, ""))
	})

	t.Run("lets Self-Hosted through when its version isn't cached", func(t *testing.T) {
		withCapabilityPlatform(t, selfHosted(""))
		assert.NoError(t, requireCapability(cmd, contract.CapabilityGroupsV2, ""))
	})

	t.Run("returns a config error as is", func(t *testing.T) {
		errConfig := errors.New("Must specify an ApplianceURL")
		orig := capabilityConfig
		t.Cleanup(func() { capabilityConfig = orig })
		capabilityConfig = func() (conjurapi.Config, error) { return conjurapi.Config{}, errConfig }

		assert.ErrorIs(t, requireCapability(cmd, contract.CapabilityGroupsV2, ""), errConfig)
	})
}

func TestGateCommand(t *testing.T) {
	errGate := errors.New("gate")
	var calls []string
	newCmd := func(gateErr error) *cobra.Command {
		calls = nil
		cmd := &cobra.Command{
			Use:     "verb",
			PreRunE: func(*cobra.Command, []string) error { calls = append(calls, "prerun"); return nil },
			RunE:    func(*cobra.Command, []string) error { calls = append(calls, "run"); return nil },
		}
		gateCommand(cmd, func(*cobra.Command) error { calls = append(calls, "gate"); return gateErr })
		return cmd
	}

	t.Run("runs the check before PreRunE", func(t *testing.T) {
		cmd := newCmd(nil)
		cmd.SetArgs(nil)
		require.NoError(t, cmd.Execute())
		assert.Equal(t, []string{"gate", "prerun", "run"}, calls)
	})

	t.Run("stops at a failed check", func(t *testing.T) {
		cmd := newCmd(errGate)
		cmd.SetArgs(nil)
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		assert.ErrorIs(t, cmd.Execute(), errGate)
		assert.Equal(t, []string{"gate"}, calls)
	})
}

func TestGateCommandTree(t *testing.T) {
	withCapabilityPlatform(t, selfHosted(contract.V2MinVersion))
	root := &cobra.Command{Use: "conjur"}
	group := &cobra.Command{Use: "workload"}
	list := &cobra.Command{Use: "list", RunE: func(*cobra.Command, []string) error { return nil }}
	group.AddCommand(list)
	root.AddCommand(group)
	gateCommandTree(group, contract.CapabilityWorkloadV2, "Use policy instead")

	root.SetArgs([]string{"workload", "list"})
	root.SilenceErrors, root.SilenceUsage = true, true
	err := root.Execute()

	var notSupported *contract.FeatureNotSupportedError
	require.ErrorAs(t, err, &notSupported)
	assert.EqualError(t, err, "conjur workload list: Workload API is not supported in Idira Secrets Manager/Conjur OSS. Use policy instead")
}

func TestLeafCommands(t *testing.T) {
	root := &cobra.Command{Use: "root"}
	group := &cobra.Command{Use: "group"}
	a := &cobra.Command{Use: "a", Run: func(*cobra.Command, []string) {}}
	b := &cobra.Command{Use: "b", Run: func(*cobra.Command, []string) {}}
	c := &cobra.Command{Use: "c", Run: func(*cobra.Command, []string) {}}
	group.AddCommand(b, c)
	root.AddCommand(a, group)

	assert.ElementsMatch(t, []*cobra.Command{a, b, c}, leafCommands(root))
}
