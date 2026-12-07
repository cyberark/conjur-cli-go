package cmd

import (
	"testing"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPermissionCmdInteractivePrompting tests prompting for missing input. It
// overrides package-level prompting seams, so it must not run in parallel.
func TestPermissionCmdInteractivePrompting(t *testing.T) {
	t.Run("grant prompts for the missing flags, then the resource id", func(t *testing.T) {
		withPromptingSeams(t, true, "group:data/team/ops", "read", "branch", "data/team")

		client := mockPermissionClient{
			grant: func(target conjurapi.PermissionTarget, grant conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
				assert.Equal(t, conjurapi.PermissionTarget{Kind: conjurapi.PermissionKindBranch, Identifier: "data/team"}, target)
				assert.Equal(t, conjurapi.Subject{Id: "data/team/ops", Kind: "group"}, grant.Subject)
				assert.Equal(t, []string{"read"}, grant.Privileges)
				return &conjurapi.Permission{Subject: grant.Subject, Privileges: grant.Privileges}, nil
			},
		}

		_, _, err := runPermissionCmd(t, client, "grant", "--interactive")

		require.NoError(t, err)
	})

	t.Run("revoke prompts only for what is missing", func(t *testing.T) {
		withPromptingSeams(t, true, "group:data/team/ops")

		client := mockPermissionClient{
			revoke: func(target conjurapi.PermissionTarget, subject conjurapi.Subject) error {
				assert.Equal(t, "data/team", target.Identifier)
				assert.Equal(t, "data/team/ops", subject.Id)
				return nil
			},
		}

		_, _, err := runPermissionCmd(t, client, "revoke", "data/team", "-k", "branch", "--interactive")

		require.NoError(t, err)
	})

	t.Run("grant does not re-prompt explicitly set flags", func(t *testing.T) {
		// Only --kind is unset, so a second prompt would panic on an
		// out-of-range seam read.
		withPromptingSeams(t, true, "workload")

		client := mockPermissionClient{
			grant: func(target conjurapi.PermissionTarget, grant conjurapi.PermissionGrant) (*conjurapi.Permission, error) {
				assert.Equal(t, conjurapi.PermissionKindWorkload, target.Kind)
				assert.Equal(t, conjurapi.Subject{Id: "explicit", Kind: "group"}, grant.Subject)
				return &conjurapi.Permission{Subject: grant.Subject, Privileges: grant.Privileges}, nil
			},
		}

		_, _, err := runPermissionCmd(t, client, "grant", "data/app", "-r", "group:explicit", "-p", "read", "--interactive")

		require.NoError(t, err)
	})

	t.Run("list prompts for the kind, then the resource id", func(t *testing.T) {
		withPromptingSeams(t, true, "group", "data/team/devs")

		client := mockPermissionClient{
			list: func(target conjurapi.PermissionTarget, _ *conjurapi.PermissionFilter) (*conjurapi.PermissionResponse, error) {
				assert.Equal(t, conjurapi.PermissionTarget{Kind: conjurapi.PermissionKindGroup, Identifier: "data/team/devs"}, target)
				return &conjurapi.PermissionResponse{}, nil
			},
		}

		_, _, err := runPermissionCmd(t, client, "list", "--interactive")

		require.NoError(t, err)
	})

	t.Run("without a TTY nothing is prompted and missing input fails fast", func(t *testing.T) {
		withPromptingSeams(t, false)

		_, _, err := runPermissionCmd(t, mockPermissionClient{}, "grant", "--interactive")

		assert.ErrorContains(t, err, "required flag(s)")
	})

	t.Run("a prompted value is validated like a flag", func(t *testing.T) {
		withPromptingSeams(t, true, "devs")

		_, _, err := runPermissionCmd(t, mockPermissionClient{}, "revoke", "data/team", "-k", "branch", "--interactive")

		assert.ErrorContains(t, err, `invalid --role "devs" (expected kind:id`)
	})
}
