package states

import (
	am "github.com/pancsta/asyncmachine-go/pkg/machine"
	. "github.com/pancsta/asyncmachine-go/pkg/states/global"

	ssbase "github.com/pancsta/secai/states"
)

// ///// ///// /////

// ///// STATES

// ///// ///// /////

// ScriptStatesDef contains all the states of the Script state machine.
type ScriptStatesDef struct {
	*am.StatesBase

	// flow

	// ScriptReply is a single LLM reply to the user's prompt.
	ScriptReply string
	// Reply is the text of the LLM reply, ready to be displayed.
	Reply string

	// inherit from AgentBase
	*ssbase.AgentBaseStatesDef
}

// ScriptGroupsDef contains all the state groups of the Script state machine.
type ScriptGroupsDef struct {
	// Group with the states of the main flow.
	MainFlow S
}

// ScriptSchema represents all relations and properties of ScriptStates.
// inherit from AgentBase
var ScriptSchema = ssbase.AgentSchema.Merge(am.Schema{

	// flow

	ssS.ScriptReply: {
		Require: S{ssS.Ready},
		Remove:  S{ssS.InputPending},
		Tags:    S{ssbase.TagPrompt},
	},
	ssS.Reply: {Multi: true},

	// OVERRIDES

	// Ready once the agent started and the base DB is ready. No AI config
	// validation nor character generation.
	ssS.Ready: {
		Auto:    true,
		Require: S{ssS.Start, ssS.BaseDBReady},
	},
	// disable the inherited AI config validation
	ssS.ConfigValidating: {},
})

// EXPORTS AND GROUPS

var (
	ssS = am.NewStates(ScriptStatesDef{})
	sgS = am.NewStateGroups(ScriptGroupsDef{
		MainFlow: S{ssS.ScriptReply, ssS.Reply},
	}, ssbase.AgentBaseGroups)

	// ScriptStates contains all the states for the Script machine.
	ScriptStates = ssS
	// ScriptGroups contains all the state groups for the Script machine.
	ScriptGroups = sgS
)
