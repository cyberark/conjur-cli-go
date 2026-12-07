package cmd

import (
	"testing"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withSafePrompts makes prompting available and answers prompts with answers
// in order. It returns a pointer to the names of the prompts asked. A prompt
// beyond the last answer fails the test.
func withSafePrompts(t *testing.T, answers ...string) *[]string {
	t.Helper()
	origAvailable := promptingAvailable
	origAsk := askForValue
	asked := []string{}
	promptingAvailable = func() bool { return true }
	askForValue = func(name string) (string, error) {
		asked = append(asked, name)
		if len(asked) > len(answers) {
			t.Errorf("unexpected prompt for %q", name)
			return "", nil
		}
		return answers[len(asked)-1], nil
	}
	t.Cleanup(func() {
		promptingAvailable = origAvailable
		askForValue = origAsk
	})
	return &asked
}

// TestSafeCmdInteractivePrompting tests prompting for missing input. It
// overrides package-level prompting seams, so it must not run in parallel.
func TestSafeCmdInteractivePrompting(t *testing.T) {
	t.Run("create prompts for the safe id", func(t *testing.T) {
		asked := withSafePrompts(t, "managed/MySafe")
		client := mockSafeClient{
			create: func(safe conjurapi.Safe) (*conjurapi.Safe, error) {
				assert.Equal(t, conjurapi.Safe{Type: "managed", Name: "MySafe"}, safe)
				return &safe, nil
			},
		}

		_, _, err := runSafeCmd(t, client, "create", "--interactive")

		require.NoError(t, err)
		assert.Equal(t, []string{"safe-id"}, *asked)
	})

	t.Run("update prompts for --data, then the safe id", func(t *testing.T) {
		asked := withSafePrompts(t, `{"description":"New"}`, "managed/MySafe")
		client := mockSafeClient{
			update: func(safe conjurapi.Safe) (*conjurapi.Safe, error) {
				assert.Equal(t, conjurapi.Safe{Type: "managed", Name: "MySafe", Description: "New"}, safe)
				return &safe, nil
			},
		}

		_, _, err := runSafeCmd(t, client, "update", "--interactive")

		require.NoError(t, err)
		assert.Equal(t, []string{"data", "safe-id"}, *asked)
	})

	t.Run("permissions add prompts for the role and privilege, then the safe id", func(t *testing.T) {
		asked := withSafePrompts(t, "group:data/team/ops", "read,execute", "managed/MySafe")
		client := mockSafeClient{
			grant: func(target conjurapi.PermissionTarget, grant conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
				assert.Equal(t, safeTarget, target)
				assert.Equal(t, conjurapi.Subject{Id: "data/team/ops", Kind: "group"}, grant.Subject)
				assert.Equal(t, []string{"read", "execute"}, grant.Privileges)
				return &conjurapi.Permission{Subject: grant.Subject, Privileges: grant.Privileges}, nil
			},
		}

		_, _, err := runSafeCmd(t, client, "permissions", "add", "--interactive")

		require.NoError(t, err)
		assert.Equal(t, []string{"role", "privilege", "safe-id"}, *asked)
	})

	t.Run("permissions remove prompts only for what is missing", func(t *testing.T) {
		asked := withSafePrompts(t, "user:alice")
		client := mockSafeClient{
			revoke: func(target conjurapi.PermissionTarget, subject conjurapi.Subject) error {
				assert.Equal(t, safeTarget, target)
				assert.Equal(t, conjurapi.Subject{Id: "alice", Kind: "user"}, subject)
				return nil
			},
		}

		_, _, err := runSafeCmd(t, client, "permissions", "remove", "managed/MySafe", "--interactive")

		require.NoError(t, err)
		assert.Equal(t, []string{"role"}, *asked)
	})

	t.Run("a prompted safe id is validated before any client is created", func(t *testing.T) {
		withSafePrompts(t, "MySafe")
		created := false
		cmd := newSafeCommand(func(*cobra.Command) (safeClient, error) {
			created = true
			return nil, nil
		})

		_, _, err := executeCommandForTest(t, cmd, "safe", "get", "--interactive")

		assert.ErrorContains(t, err, `invalid safe id "MySafe" (expected <type>/<name>`)
		assert.False(t, created)
	})

	t.Run("without a TTY nothing is prompted and missing input fails fast", func(t *testing.T) {
		withPromptingSeams(t, false)

		_, _, err := runSafeCmd(t, mockSafeClient{}, "update", "--interactive")

		assert.ErrorContains(t, err, `required flag(s) "data" not set`)
	})

	t.Run("without --interactive nothing is prompted", func(t *testing.T) {
		asked := withSafePrompts(t)

		_, _, err := runSafeCmd(t, mockSafeClient{}, "get")

		assert.ErrorContains(t, err, "accepts 1 arg(s), received 0")
		assert.Empty(t, *asked)
	})
}
