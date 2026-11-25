// Package schema contains the prompts of the Script agent.
package schema

import (
	"github.com/pancsta/secai/examples/script/states"
	"github.com/pancsta/secai/shared"
)

var ss = states.ScriptStates

// ///// ///// /////

// ///// PROMPTS

// ///// ///// /////

// Comments are automatically converted to a jsonschema_description tag.

// REPLY

type PromptReply = shared.Prompt[ParamsReply, ResultReply]

func NewPromptReply(agent shared.AgentBaseAPI) *PromptReply {
	return shared.NewPrompt[ParamsReply, ResultReply](
		agent, ss.ScriptReply, `
			- You're a helpful and friendly AI assistant in a CLI.
		`, `
			1. Reply to the user's prompt.
			2. Keep the reply short and to the point.
		`, ``)
}

type ParamsReply struct {
	// The user's prompt to reply to.
	Prompt string
}

type ResultReply struct {
	// The reply for the user.
	Text string
}
