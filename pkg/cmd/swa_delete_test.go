package cmd

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func stubConfirm(t *testing.T, available bool, answer bool) *[]string {
	t.Helper()
	var asked []string
	origAvail, origAsk := promptingAvailable, askForConfirmation
	t.Cleanup(func() { promptingAvailable, askForConfirmation = origAvail, origAsk })
	promptingAvailable = func() bool { return available }
	askForConfirmation = func(msg string) (bool, error) {
		asked = append(asked, msg)
		return answer, nil
	}
	return &asked
}

func TestSWADelete_NonInteractiveWithoutForceRefuses(t *testing.T) {
	asked := stubConfirm(t, false, true)
	called := false
	cmd := newServerGroupTestCmd(&mockServerGroups{
		deleteFn: func(ctx context.Context, td, name string) error { called = true; return nil },
	})

	_, _, err := executeCommandForTest(t, cmd, "server-group", "delete", "prod.example.com", "web-servers")

	assert.ErrorContains(t, err, "--force")
	assert.False(t, called)
	assert.Empty(t, *asked)
}

func TestSWADelete_ForceSkipsPrompt(t *testing.T) {
	asked := stubConfirm(t, true, false)
	called := false
	cmd := newServerGroupTestCmd(&mockServerGroups{
		deleteFn: func(ctx context.Context, td, name string) error { called = true; return nil },
	})

	_, _, err := executeCommandForTest(t, cmd, "server-group", "delete", "prod.example.com", "web-servers", "--force")

	assert.NoError(t, err)
	assert.True(t, called)
	assert.Empty(t, *asked)
}

func TestSWADelete_InteractiveConfirmed(t *testing.T) {
	asked := stubConfirm(t, true, true)
	called := false
	cmd := newServerGroupTestCmd(&mockServerGroups{
		deleteFn: func(ctx context.Context, td, name string) error { called = true; return nil },
	})

	_, _, err := executeCommandForTest(t, cmd, "server-group", "delete", "prod.example.com", "web-servers")

	assert.NoError(t, err)
	assert.True(t, called)
	assert.Len(t, *asked, 1)
	assert.Contains(t, (*asked)[0], "web-servers")
}

func TestSWADelete_InteractiveDeclined(t *testing.T) {
	stubConfirm(t, true, false)
	called := false
	cmd := newServerGroupTestCmd(&mockServerGroups{
		deleteFn: func(ctx context.Context, td, name string) error { called = true; return nil },
	})

	_, _, err := executeCommandForTest(t, cmd, "server-group", "delete", "prod.example.com", "web-servers")

	assert.ErrorContains(t, err, "cancelled")
	assert.False(t, called)
}
