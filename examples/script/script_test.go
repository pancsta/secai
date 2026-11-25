package script

import (
	"testing"

	amhelp "github.com/pancsta/asyncmachine-go/pkg/helpers"
	"github.com/pancsta/secai/examples/script/states"
	ssbase "github.com/pancsta/secai/states"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSchema(t *testing.T) {
	// all AgentBase states are implemented
	require.NoError(t, amhelp.Implements(ss.Names(), ssbase.AgentBaseStates.Names()))

	// Ready waits for the agent to start and the base DB to be ready
	assert.True(t, states.ScriptSchema[ss.Ready].Auto)
	assert.Contains(t, states.ScriptSchema[ss.Ready].Require, ss.Start)
	assert.Contains(t, states.ScriptSchema[ss.Ready].Require, ss.BaseDBReady)
	assert.NotContains(t, states.ScriptSchema[ss.Ready].Require, ss.ConfigValid)

	// no AI config validation
	assert.False(t, states.ScriptSchema[ss.ConfigValidating].Auto)

	// a reply can only happen when Ready
	assert.Contains(t, states.ScriptSchema[ss.ScriptReply].Require, ss.Ready)
}
