package style

import (
	"bytes"
	"errors"
	"fmt"
	"testing"

	"charm.land/fang/v2"
	"github.com/stretchr/testify/assert"
)

type silentError struct{ silent bool }

func (e silentError) Error() string { return "some failed" }
func (e silentError) Silent() bool  { return e.silent }

func TestErrorHandler(t *testing.T) {
	printed := func(err error) string {
		var buf bytes.Buffer
		errorHandler(&buf, fang.Styles{}, err)
		return buf.String()
	}

	assert.Contains(t, printed(errors.New("failed")), "failed")
	assert.Contains(t, printed(silentError{silent: false}), "some failed")
	assert.Empty(t, printed(silentError{silent: true}))
	assert.Empty(t, printed(fmt.Errorf("wrapped: %w", silentError{silent: true})))
}
