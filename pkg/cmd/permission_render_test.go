package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-cli-go/pkg/output"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderPermissions(t *testing.T) {
	// render runs renderPermissions with the given --output format ("" is
	// plain) and returns what it wrote.
	render := func(t *testing.T, format string, perms []conjurapi.Permission) string {
		t.Helper()
		cmd := &cobra.Command{Use: "test"}
		resolved, _, err := output.Resolve(format)
		require.NoError(t, err)
		output.SetContext(cmd, resolved, false)
		buf := new(bytes.Buffer)
		cmd.SetOut(buf)

		require.NoError(t, renderPermissions(cmd, perms))
		return buf.String()
	}
	perms := []conjurapi.Permission{
		{Subject: conjurapi.Subject{Id: "data/team/devs", Kind: "group"}, Privileges: []string{"read", "update"}},
		{Subject: conjurapi.Subject{Id: "data/ops", Kind: "group"}, Privileges: []string{"execute"}},
	}

	t.Run("plain prints one line per role", func(t *testing.T) {
		assert.Equal(t, "group:data/team/devs  read, update\ngroup:data/ops        execute\n", render(t, "", perms))
	})

	t.Run("JSON is the list of permissions", func(t *testing.T) {
		assert.JSONEq(t, `[
			{"subject": {"id": "data/team/devs", "kind": "group"}, "privileges": ["read", "update"]},
			{"subject": {"id": "data/ops", "kind": "group"}, "privileges": ["execute"]}
		]`, render(t, "json", perms))
	})

	t.Run("plain drops the escape sequences a server-supplied role id may hold", func(t *testing.T) {
		hostile := []conjurapi.Permission{
			{Subject: conjurapi.Subject{Id: "data/\x1b[2Jdevs", Kind: "group"}, Privileges: []string{"read"}},
			{Subject: conjurapi.Subject{Id: "data/ops\u202e", Kind: "group"}, Privileges: []string{"read"}},
		}

		out := render(t, "", hostile)

		assert.NotContains(t, out, "\x1b")
		assert.NotContains(t, out, "\u202e")
		assert.Contains(t, out, "data/[2Jdevs")
	})

	t.Run("no permissions print nothing in plain", func(t *testing.T) {
		assert.Empty(t, strings.TrimSpace(render(t, "", nil)))
	})

	t.Run("no permissions render [] as JSON", func(t *testing.T) {
		assert.JSONEq(t, "[]", render(t, "json", nil))
	})
}
