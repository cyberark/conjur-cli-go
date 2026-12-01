package cmd

import (
	"testing"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withRecordedPrompts makes prompting available and answers prompts with
// answers in order. It returns a pointer to the names of the prompts asked.
// A prompt beyond the last answer fails the test.
func withRecordedPrompts(t *testing.T, answers ...string) *[]string {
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

// TestAnnotationCmdInteractivePrompting tests prompting for missing input. It
// overrides package-level prompting seams, so it must not run in parallel.
func TestAnnotationCmdInteractivePrompting(t *testing.T) {
	t.Run("set prompts for every missing input, then the resource id", func(t *testing.T) {
		asked := withRecordedPrompts(t, "owner", "team-a", "branch", "data/team")
		client := mockAnnotationClient{
			set: func(kind conjurapi.AnnotationKind, id, name, value string) error {
				assert.Equal(t, conjurapi.AnnotationKindBranch, kind)
				assert.Equal(t, "data/team", id)
				assert.Equal(t, "owner", name)
				assert.Equal(t, "team-a", value)
				return nil
			},
		}

		_, _, err := runAnnotationCmd(t, client, "set", "--interactive")

		require.NoError(t, err)
		assert.Equal(t, []string{"name", "value", "kind", "resource-id"}, *asked)
	})

	t.Run("get prompts only for what is missing", func(t *testing.T) {
		asked := withRecordedPrompts(t, "owner")
		client := mockAnnotationClient{
			get: func(_ conjurapi.AnnotationKind, _, name string) (string, error) {
				assert.Equal(t, "owner", name)
				return "team-a", nil
			},
		}

		_, _, err := runAnnotationCmd(t, client, "get", "data/team/devs", "-k", "group", "--interactive")

		require.NoError(t, err)
		assert.Equal(t, []string{"name"}, *asked)
	})

	t.Run("list prompts for the kind, then the resource id", func(t *testing.T) {
		asked := withRecordedPrompts(t, "workload", "data/team/app")
		client := mockAnnotationClient{
			list: func(kind conjurapi.AnnotationKind, id string) (map[string]string, error) {
				assert.Equal(t, conjurapi.AnnotationKindWorkload, kind)
				assert.Equal(t, "data/team/app", id)
				return map[string]string{}, nil
			},
		}

		_, _, err := runAnnotationCmd(t, client, "list", "--interactive")

		require.NoError(t, err)
		assert.Equal(t, []string{"kind", "resource-id"}, *asked)
	})

	t.Run("delete prompts for the name and kind", func(t *testing.T) {
		asked := withRecordedPrompts(t, "owner", "branch")
		client := mockAnnotationClient{
			delete: func(kind conjurapi.AnnotationKind, id, name string) error {
				assert.Equal(t, conjurapi.AnnotationKindBranch, kind)
				assert.Equal(t, "data/team", id)
				assert.Equal(t, "owner", name)
				return nil
			},
		}

		_, _, err := runAnnotationCmd(t, client, "delete", "data/team", "--interactive")

		require.NoError(t, err)
		assert.Equal(t, []string{"name", "kind"}, *asked)
	})

	t.Run("an explicitly empty value is not prompted for", func(t *testing.T) {
		asked := withRecordedPrompts(t)
		client := mockAnnotationClient{
			set: func(_ conjurapi.AnnotationKind, _, _, value string) error {
				assert.Equal(t, "", value)
				return nil
			},
		}

		_, _, err := runAnnotationCmd(t, client, "set", "data/team", "-k", "branch", "-n", "owner", "-v", "", "--interactive")

		require.NoError(t, err)
		assert.Empty(t, *asked)
	})

	t.Run("a prompted kind is passed to the SDK like a flag", func(t *testing.T) {
		withRecordedPrompts(t, "safe")
		var got conjurapi.AnnotationKind
		client := mockAnnotationClient{
			list: func(kind conjurapi.AnnotationKind, _ string) (map[string]string, error) {
				got = kind
				return map[string]string{}, nil
			},
		}

		_, _, err := runAnnotationCmd(t, client, "list", "data/team", "--interactive")

		require.NoError(t, err)
		assert.Equal(t, conjurapi.AnnotationKind("safe"), got)
	})

	t.Run("without a TTY nothing is prompted and missing input fails fast", func(t *testing.T) {
		withPromptingSeams(t, false)

		_, _, err := runAnnotationCmd(t, mockAnnotationClient{}, "set", "--interactive")

		assert.ErrorContains(t, err, "required flag(s)")
	})

	t.Run("without --interactive nothing is prompted", func(t *testing.T) {
		asked := withRecordedPrompts(t)

		_, _, err := runAnnotationCmd(t, mockAnnotationClient{}, "get", "data/team", "-k", "branch")

		assert.ErrorContains(t, err, `required flag(s) "name" not set`)
		assert.Empty(t, *asked)
	})
}
