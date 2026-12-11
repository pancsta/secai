package script

import (
	"fmt"

	am "github.com/pancsta/asyncmachine-go/pkg/machine"

	sa "github.com/pancsta/secai/examples/script/schema"
	"github.com/pancsta/secai/shared"
)

var _ = ss.Exception

func (a *Agent) ExceptionState(e *am.Event) {
	// call base handler
	a.ExceptionHandler.ExceptionState(e)

	// show the error
	args := am.ParseArgs[am.AException](e.Args)
	if a.Config.Debug.Verbose {
		a.Output(fmt.Sprintf("ERROR: %s", args.Err), shared.FromSystem)
	}
}

var _ = ss.UIMsg

// UIMsgState prints all the agent's messages to stdout.
func (a *Agent) UIMsgState(e *am.Event) {
	msg := am.ParseArgs[shared.AUIMsg](e.Args).Msg
	if msg == nil {
		return
	}

	fmt.Printf("%s: %s\n", msg.From.Value, msg.Text)
}

var _ = ss.Ready

func (a *Agent) ReadyState(e *am.Event) {
	a.Output("Type a prompt, or leave it empty to quit.", shared.FromSystem)
	a.Mach().EvAdd1(e, ss.InputPending, nil)
}

var _ = ss.Prompt

func (a *Agent) PromptState(e *am.Event) {
	// call super
	a.AgentBase.PromptState(e)

	// trigger a reply
	a.Mach().EvAdd1(e, ss.ScriptReply, e.Args)
}

var _ = ss.ScriptReply

func (a *Agent) ScriptReplyState(e *am.Event) {
	mach := a.Mach()
	ctx := mach.NewStateCtx(ss.ScriptReply, e)
	prompt := am.ParseArgs[shared.APrompt](e.Args).Prompt

	// unblock
	mach.Fork(ctx, e, func() {
		// run the prompt (checks ctx)
		res, _, err := a.pReply.Exec(e, sa.ParamsReply{Prompt: prompt}, nil)
		if ctx.Err() != nil {
			return // expired
		}
		if err != nil {
			mach.EvAddErrState(e, ss.ErrAI, err, nil)
		} else {
			mach.EvAdd1(e, ss.Reply, am.Pass(&AReply{Text: res.Text}))
		}

		// next
		mach.EvRemove1(e, ss.ScriptReply, nil)
		mach.EvAdd1(e, ss.InputPending, nil)
	})
}

var _ = ss.Reply

func (a *Agent) ReplyState(e *am.Event) {
	text := am.ParseArgs[AReply](e.Args).Text
	a.Output(text, shared.FromAssistant)
}
