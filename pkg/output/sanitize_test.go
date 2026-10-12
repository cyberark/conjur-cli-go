package output

import (
	"bytes"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
)

func TestSanitizeText(t *testing.T) {
	assert.Equal(t, "plain\ttext\nline2", sanitizeText("plain\ttext\nline2"))
	assert.Equal(t, "héllo 世界", sanitizeText("héllo 世界"))
	assert.Equal(t, "[31mred", sanitizeText("\x1b[31mred"))
	assert.Equal(t, "]0;titlex", sanitizeText("\x1b]0;title\x07x"))
	assert.Equal(t, "ab", sanitizeText("a\rb"))
	assert.Equal(t, "ab", sanitizeText("a\x08b\x7f"))
	assert.Equal(t, "ab", sanitizeText("a\u009bb"))
	assert.Equal(t, "ab", sanitizeText("a‮b"))
}

func TestRender_StripsControlCharacters(t *testing.T) {
	data := []map[string]any{{"name": "evil\x1b]0;pwned\x07", "desc": "a\x1b[2Jb"}}
	formats := []Format{
		{Type: FormatTable},
		{Type: FormatCustomColumns, Columns: []ColumnSpec{{Header: "NAME", Path: "name"}}},
	}
	for _, f := range formats {
		var buf bytes.Buffer
		assert.NoError(t, Render(&buf, f, data))
		assert.NotContains(t, buf.String(), "\x1b", string(f.Type))
		assert.NotContains(t, buf.String(), "\x07", string(f.Type))
	}
}

func TestRenderDescribe_StripsControlCharacters(t *testing.T) {
	cmd := &cobra.Command{}
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	doc := &DescribeDoc{
		Fields: []DescribeField{{Label: "Name", Value: "x\x1b[31m"}},
		Groups: []DescribeGroup{{Label: "G\x1b[1m", Fields: []DescribeField{{Label: "k", Value: "v\x1b[2J"}}}},
		Tables: []DescribeTable{{Label: "T", Headers: []string{"h"}, Rows: [][]string{{"c\x1b[0m"}}}},
	}
	assert.NoError(t, RenderDescribe(cmd, doc))
	assert.NotContains(t, buf.String(), "\x1b")
}

func TestPlainList_StripsControlCharacters(t *testing.T) {
	cmd := &cobra.Command{}
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)

	assert.NoError(t, PlainList(cmd, []string{"a\x1b[2Jb"}))
	assert.NoError(t, PlainList(cmd, []map[string]any{{"name": "x\x1b[31m", "n": map[string]any{"k": "v\x1b[0m"}}}))
	assert.NotContains(t, buf.String(), "\x1b")
}

func TestPlainBare_LeavesValueUntouched(t *testing.T) {
	cmd := &cobra.Command{}
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	assert.NoError(t, PlainBare(cmd, "secret\x1bvalue"))
	assert.Contains(t, buf.String(), "secret\x1bvalue")
}

func TestSafeWriter_RuneSplitAcrossWrites(t *testing.T) {
	var buf bytes.Buffer
	w := safeWriter(&buf)
	b := []byte("\x1b世界")
	// Split mid-rune, with a control character in the first chunk so the
	// chunk is actually rewritten.
	for _, chunk := range [][]byte{b[:3], b[3:]} {
		n, err := w.Write(chunk)
		assert.NoError(t, err)
		assert.Equal(t, len(chunk), n)
	}
	assert.Equal(t, "世界", buf.String())
}
