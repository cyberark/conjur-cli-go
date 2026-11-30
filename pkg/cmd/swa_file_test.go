package cmd

import (
	"bytes"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
)

type swaFileTestBody struct {
	Name string `json:"name"`
}

func newSWAFileTestCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "test"}
	addSWAFileFlag(cmd)
	return cmd
}

func TestSwaReadBodyFlag_NotProvided(t *testing.T) {
	cmd := newSWAFileTestCmd()
	assert.NoError(t, cmd.ParseFlags(nil))

	var target swaFileTestBody
	provided, err := swaReadBodyFlag(cmd, &target)

	assert.NoError(t, err)
	assert.False(t, provided)
}

func TestSwaReadBodyFlag_Stdin(t *testing.T) {
	cmd := newSWAFileTestCmd()
	assert.NoError(t, cmd.ParseFlags([]string{"--file", "-"}))
	cmd.SetIn(bytes.NewBufferString(`{"name":"from-stdin"}`))

	var target swaFileTestBody
	provided, err := swaReadBodyFlag(cmd, &target)

	assert.NoError(t, err)
	assert.True(t, provided)
	assert.Equal(t, "from-stdin", target.Name)
}

func TestSwaReadBodyFlag_InvalidJSON(t *testing.T) {
	cmd := newSWAFileTestCmd()
	assert.NoError(t, cmd.ParseFlags([]string{"--file", "-"}))
	cmd.SetIn(bytes.NewBufferString(`not json`))

	var target swaFileTestBody
	_, err := swaReadBodyFlag(cmd, &target)

	assert.ErrorContains(t, err, "failed to parse JSON request body")
}

func TestSwaReadBodyFlag_UnknownField(t *testing.T) {
	cmd := newSWAFileTestCmd()
	assert.NoError(t, cmd.ParseFlags([]string{"--file", "-"}))
	cmd.SetIn(bytes.NewBufferString(`{"name":"x","nmae":"typo"}`))

	var target swaFileTestBody
	provided, err := swaReadBodyFlag(cmd, &target)

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "nmae")
	assert.False(t, provided)
}

func TestSwaReadBodyFlag_RejectsDataAfterTheBody(t *testing.T) {
	for name, body := range map[string]string{
		"second object": `{"name":"a"}{"name":"b"}`,
		"trailing text": `{"name":"a"} x`,
	} {
		t.Run(name, func(t *testing.T) {
			cmd := newSWAFileTestCmd()
			assert.NoError(t, cmd.ParseFlags([]string{"--file", "-"}))
			cmd.SetIn(bytes.NewBufferString(body))

			var target swaFileTestBody
			provided, err := swaReadBodyFlag(cmd, &target)

			assert.ErrorContains(t, err, "unexpected data after the first JSON value")
			assert.False(t, provided)
		})
	}
}

func TestSwaReadBodyFlag_TrailingWhitespace(t *testing.T) {
	cmd := newSWAFileTestCmd()
	assert.NoError(t, cmd.ParseFlags([]string{"--file", "-"}))
	cmd.SetIn(bytes.NewBufferString("{\"name\":\"a\"}\n\n"))

	var target swaFileTestBody
	provided, err := swaReadBodyFlag(cmd, &target)

	assert.NoError(t, err)
	assert.True(t, provided)
	assert.Equal(t, "a", target.Name)
}

func TestSwaReadBodyFlag_RejectsNull(t *testing.T) {
	cmd := newSWAFileTestCmd()
	assert.NoError(t, cmd.ParseFlags([]string{"--file", "-"}))
	cmd.SetIn(bytes.NewBufferString(" null\n"))

	var target swaFileTestBody
	provided, err := swaReadBodyFlag(cmd, &target)

	assert.ErrorContains(t, err, "expected a JSON object, got null")
	assert.False(t, provided)
}

func TestSetSWAFileSchemaHelp_HiddenWithoutFileFlag(t *testing.T) {
	cmd := newSWAFileTestCmd()
	setSWAFileSchemaHelp(cmd, "SCHEMA MARKER")

	stdout, _, err := executeCommandForTest(t, cmd, "test", "--help")

	assert.NoError(t, err)
	assert.NotContains(t, stdout, "SCHEMA MARKER")
}

func TestSetSWAFileSchemaHelp_ShownWithFileFlag(t *testing.T) {
	cmd := newSWAFileTestCmd()
	setSWAFileSchemaHelp(cmd, "SCHEMA MARKER")

	stdout, _, err := executeCommandForTest(t, cmd, "test", "--file", "-", "--help")

	assert.NoError(t, err)
	assert.Contains(t, stdout, "SCHEMA MARKER")
}

func TestSwaApplyResult(t *testing.T) {
	type resource struct {
		Name string `json:"name"`
	}

	result, err := swaApplyResult(resource{Name: "prod"}, "created")

	assert.NoError(t, err)
	assert.Equal(t, "prod", result["name"])
	assert.Equal(t, "created", result["action"])
}

func TestAddSWAFileFlag_UsageHintsAtSchemaHelp(t *testing.T) {
	cmd := newSWAFileTestCmd()
	assert.Contains(t, cmd.Flags().Lookup("file").Usage, "--file <path> --help")
}
