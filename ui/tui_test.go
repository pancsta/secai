package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRunDisposeOnce(t *testing.T) {
	calls := 0
	ui := &TUIAgent{dispose: func() error {
		calls++
		return nil
	}}

	ui.runDispose()
	ui.runDispose()
	assert.Equal(t, 1, calls)
}
