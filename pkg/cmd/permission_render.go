package cmd

import (
	"fmt"
	"strings"

	"github.com/cyberark/conjur-api-go/conjurapi"
	"github.com/cyberark/conjur-cli-go/pkg/output"
	"github.com/spf13/cobra"
)

// renderPermissions writes the roles permitted on a resource to cmd's output:
// one line per role in plain mode, otherwise the list in the selected format.
// conjur permission list and conjur safe permissions list both use it, so the
// same permissions look the same whichever command lists them.
func renderPermissions(cmd *cobra.Command, perms []conjurapi.Permission) error {
	if perms == nil {
		perms = []conjurapi.Permission{}
	}

	format, isInteractive, err := output.FromContext(cmd)
	if err != nil {
		return err
	}
	if isInteractive || format.Type != output.FormatPlain {
		return output.Emit(cmd, perms)
	}
	// PlainList, not PlainOneLine: role ids come from the server, and PlainList
	// drops the control and bidi characters a terminal would act on.
	return output.PlainList(cmd, permissionLines(perms))
}

// permissionLines returns one "kind:id  privileges" line per permission, with
// the privileges aligned, so each role reads on its own line.
func permissionLines(perms []conjurapi.Permission) []string {
	roles := make([]string, len(perms))
	width := 0
	for i, p := range perms {
		roles[i] = p.Subject.Kind + ":" + p.Subject.Id
		width = max(width, len(roles[i]))
	}
	lines := make([]string, len(perms))
	for i, p := range perms {
		lines[i] = fmt.Sprintf("%-*s  %s", width, roles[i], strings.Join(p.Privileges, ", "))
	}
	return lines
}
