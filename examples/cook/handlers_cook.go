package cook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/ssh"
	"github.com/gdamore/tcell/v2"
	amhelp "github.com/pancsta/asyncmachine-go/pkg/helpers"
	am "github.com/pancsta/asyncmachine-go/pkg/machine"
	tclive "github.com/pancsta/cview/tcell-livepage"
	lp "github.com/pancsta/livepage"
	agentllm "github.com/pancsta/secai/agent_llm"
	"github.com/sblinch/kdl-go"

	"github.com/pancsta/secai/examples/cook/db"
	sa "github.com/pancsta/secai/examples/cook/schema"
	"github.com/pancsta/secai/examples/cook/states"
	"github.com/pancsta/secai/shared"
	"github.com/pancsta/secai/ui"
)

var _ = ss.Exception
var Pass = am.Pass

func (a *Agent) ExceptionState(e *am.Event) {
	// call base handler
	a.ExceptionHandler.ExceptionState(e)
	args := am.ParseArgs[am.AException](e.Args)

	// show the error
	if a.ConfigBase().Debug.Verbose {
		a.Output(fmt.Sprintf("ERROR: %s", args.Err), shared.FromSystem)
	}

	// exit on too many errors
	// TODO reset counter sometimes
	if a.Mach().Tick(ss.Exception) > 1000 {
		a.Mach().EvAdd1(e, ss.Disposing, nil)

	}

	// TODO remove empty errors (eg Scraping) and add ErrLoop for breaking errs
}

var _ = ss.Start

func (a *Agent) StartState(e *am.Event) {
	// parent handler
	a.AgentLLM.StartState(e)

	// collect
	mach := a.Mach()
	ctx := mach.NewStateCtx(ss.Start)

	// start the UI
	// TODO make UI optional
	mach.EvAdd1(e, ss.UIMode, nil)
	mach.EvAdd1(e, ss.Mock, nil)

	a.handlersWeb = NewWeb(a)
	_, err := mach.HandlersBind(a.handlersWeb, am.BindOpts{
		Id: "web.Handlers",
	})
	mach.EvAddErr(e, err, nil)

	mach.Fork(ctx, e, func() {
		// save the default config template
		if !a.Config.ProdBuild {
			mach.AddErr(shared.KdlTplWrite(
				filepath.Join(filepath.Dir(a.Config.File), "config.tpl.kdl"),
				ConfigTpl, ConfigDefault()), nil)
		}

		// start Heartbeat
		tick := time.NewTicker(a.Config.Cook.HeartbeatFreq)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return // expired
			case <-tick.C:
				mach.Add1(ss.Heartbeat, nil)
			}
		}
	})
}

func (a *Agent) StartEnd(e *am.Event) {
	mach := a.Mach()

	// web
	mach.EvAddErr(e,
		mach.HandlersDetach(a.handlersWeb.ID), nil)
	a.handlersWeb = nil
}

func (a *Agent) DisposingState(e *am.Event) {
	a.DisposedState(e)

	// mem
	if a.mem != nil {
		amhelp.Dispose(a.mem)
	}
}

var _ = ss.Mock

func (a *Agent) MockEnter(e *am.Event) bool {
	return a.Config.Debug.Mock && mock.Active
}

func (a *Agent) MockState(e *am.Event) {
	mach := a.Mach()
	ctx := mach.NewStateCtx(ss.Mock)

	// first msg when cooking steps are out, right after the narrator's recipe
	if in := mock.StoryCookingStartedInput; in != "" {
		mach.Fork(ctx, e, func() {
			<-mach.When1(ss.InputPending, ctx)
			if !amhelp.Wait(ctx, time.Second) {
				return
			}
			mach.EvAdd1(e, ss.Prompt, Pass(&shared.APrompt{
				Prompt: in,
			}))
		})
	}

	whenInput3 := mach.WhenTicks(ss.InputPending, 3, ctx)
	// first msg when cooking steps are out, right after the narrator's recipe
	if in := mock.StoryCookingStartedInput3; in != "" {
		mach.Fork(ctx, e, func() {
			<-whenInput3
			if !amhelp.Wait(ctx, time.Second) {
				return
			}
			mach.EvAdd1(e, ss.Prompt, Pass(&shared.APrompt{
				Prompt: in,
			}))
		})
	}
}

var _ = ss.Loop

func (a *Agent) LoopEnter(e *am.Event) bool {
	return !a.loop.Ended()
}

func (a *Agent) LoopState(e *am.Event) {
	mach := a.Mach()
	ctx := mach.NewStateCtx(ss.Loop)

	// global session timeout TODO handle better
	timeout := a.Config.Cook.SessionTimeout
	if amhelp.IsDebug() {
		timeout *= 10
		// timeout = time.Second * 3
	}

	// unblock
	mach.Fork(ctx, e, func() {
		for a.loop.Ok(nil) {

			// step ctx (for this select only)
			stepCtx, cancel := context.WithCancel(ctx)
			select {

			case <-ctx.Done():
				cancel()
				// expired
				a.loop.Break()

			case <-mach.When1(ss.Interrupted, stepCtx):
				// interrupted, wait until resumed and loop again
				<-mach.When1(ss.Resume, stepCtx)
				cancel()

			// timeout - trigger an interruption
			case <-time.After(timeout):
				cancel()
				mach.EvAdd1(e, ss.Interrupted, Pass(&shared.AInterrupted{
					IntByTimeout: true,
				}))
				a.loop.Break()
			}
		}

		// end
		mach.EvRemove1(e, ss.Loop, nil)
	})
}

var _ = am.StateAny

func (a *Agent) AnyState(e *am.Event) {
	mach := a.Mach()
	tx := e.Transition()
	mtime := mach.Time(nil).Sum(nil)

	// refresh stories on state changes but avoid recursion and DUPs
	// TODO bind each story directly via wait methods (maybe a group?)
	skipCalled := S{ss.CheckStories, ss.StoryChanged, ss.Healthcheck, ss.Loop, ss.Requesting,
		ss.RequestingAI, ss.RequestedAI, ss.Heartbeat, ss.UIRenderStories, ss.UICleanOutput, ss.UIUpdateClock}
	called := tx.Mutation.CalledIndex(mach.StateNames())
	if a.lastStoryCheck != mtime && called.Not(skipCalled) && !mach.WillBe1(ss.CheckStories) {
		mach.EvAdd1(e, ss.CheckStories, nil)
	}
	a.lastStoryCheck = mtime

	// redraw clock
	hist, err := a.Hist()
	if err != nil {
		return
	}

	// redraw on tracked changed
	added, removed := e.Transition().TimeIndexDiff()
	names := slices.Concat(added.ActiveStates(nil), removed.ActiveStates(nil))
	for _, s := range names {
		if hist.IsTracked1(s) {
			a.Mach().EvAdd1(e, ss.UIUpdateClock, nil)
			break
		}
	}
}

var _ = ss.Heartbeat

func (a *Agent) HeartbeatState(e *am.Event) {
	mach := a.Mach()
	mach.Remove1(ss.Heartbeat, nil)

	hist, err := a.Hist()
	if err == nil {
		mach.AddErr(
			hist.Sync(mach.Context()), nil)
	}

	// TODO check orienting
}

var _ = ss.CheckStories

func (a *Agent) CheckStoriesState(e *am.Event) {
	// TODO debounce using schedule
	// TODO move to base agent?
	// TODO bind to When methods, dont re-run each time on AnyState
	mach := a.Mach()
	ctx := mach.NewStateCtx(ss.CheckStories)

	a.Mach().Fork(ctx, e, func() {

		var stateList S
		var activateList []bool
		for _, s := range a.stories {

			// TODO env const
			isDebug := slices.Contains(a.Config.Debug.Story, s.State)
			if isDebug {
				a.Log("checking", "story", s.State)
			}

			// validate
			if !mach.Has1(s.State) {
				mach.AddErr(fmt.Errorf("%w: %s", am.ErrStateMissing, s.State), nil)
				continue
			}

			s.Tick = mach.Tick(s.State)
			// this story should be active
			activate := false
			// this story has automatic triggers
			hasTriggers := false

			// dont activate without passing triggers

			// check the agent machine
			if !s.Agent.Trigger.IsEmpty() {
				activate = s.Agent.Trigger.Check(s.Agent.Mach)
				if isDebug {
					a.Log("tbot", "check", activate)
				}
				hasTriggers = true
			}

			// check the memory machine
			if !s.Memory.Trigger.IsEmpty() {
				check := s.Memory.Trigger.Check(s.Memory.Mach)
				activate = (activate || !hasTriggers) && check
				if isDebug {
					a.Log("memory", "check", check)
				}
				hasTriggers = true
			}

			// manual story
			if !hasTriggers {
				if isDebug {
					a.Log("no triggers", "story", s.State)
				}
				continue
			}

			// add to the list after a passed "impossibility check"
			if mach.Is1(s.State) && !activate && !amhelp.CantRemove1(mach, s.State, nil) ||
				mach.Not1(s.State) && activate && !amhelp.CantAdd1(mach, s.State, nil) {

				if isDebug {
					a.Log("story changed", "story", s.State)
				}
				stateList = append(stateList, s.State)
				activateList = append(activateList, activate)
			}
			if ctx.Err() != nil {
				return // expired
			}
		}

		// apply the changes if any (no tracking)
		if len(stateList) > 0 {
			mach.Add1(ss.StoryChanged, Pass(&shared.AStoryChanged{
				StatesList:   stateList,
				ActivateList: activateList,
			}))
		}
	})
}

var _ = ss.StoryChanged

// TODO move to secai?
func (a *Agent) StoryChangedState(e *am.Event) {
	mach := a.Mach()
	args := am.ParseArgs[shared.AStoryChanged](e.Args)
	list := args.StatesList
	activates := args.ActivateList
	ctx := mach.NewStateCtx(ss.StoryChanged)

	mach.Fork(ctx, e, func() {
		for i, name := range list {
			if ctx.Err() != nil {
				return // expired
			}

			activate := activates[i]
			s := a.stories[name]

			if s == nil {
				a.Log("story not found", "state", name)
				continue
			}

			if a.IsStoryDisabled(s.State) {
				a.LogTrace("story disabled", "state", name)
				continue
			}

			// deactivate
			if mach.Is1(s.State) && (!activate || a.IsStoryDisabled(s.State)) {
				if amhelp.EvRemove1Sync(ctx, e, mach, s.State) {
					s.Agent.TimeDeactivated = mach.Time(nil)
					if a.mem != nil {
						s.Memory.TimeDeactivated = a.mem.Time(nil)
					}
					s.DeactivatedAt = time.Now()
					s.LastActiveTicks = s.Agent.TimeDeactivated.Sum(nil) -
						s.Agent.TimeActivated.Sum(nil)
				} else {
					a.LogDebug("failed to de-activate", "state", name)
				}

				// activate
			} else if mach.Not1(s.State) && activate && !a.IsStoryDisabled(s.State) {
				if amhelp.EvAdd1Sync(ctx, e, mach, s.State) {
					s.Agent.TimeActivated = mach.Time(nil)
					if a.mem != nil {
						s.Memory.TimeActivated = a.mem.Time(nil)
					}
				} else {
					a.LogDebug("failed to activate", "state", name)
				}
			}
		}

		// re-render all buttons TODO method
		mach.Eval("StoryChangedState", func() {
			a.hRenderStories(e)
		}, ctx)
	})
}

var _ = ss.Interrupted

func (a *Agent) InterruptedState(e *am.Event) {
	// call super
	a.AgentLLM.InterruptedState(e)

	mach := a.Mach()
	switch mach.Switch(states.CookGroups.Interruptable) {
	case ss.StoryWakingUp:
		a.Output("not waking up", shared.FromAssistant)
	}
}

var _ = ss.Ready

func (a *Agent) ReadyEnter(e *am.Event) bool {
	// wait for all the tools to be ready
	// return a.tSearxng.Mach().Is1(ss.Ready)
	return true
}

// ReadyState is a test mocking handler.

func (a *Agent) ReadyState(e *am.Event) {
	if mock.GenStepsRes == "" || mock.Recipe == "" || !a.Config.Debug.Mock || !mock.Active {
		return
	}
	mach := a.Mach()

	// store the recipe and to activate cooking
	recipe := sa.Recipe{}
	if err := json.Unmarshal([]byte(mock.Recipe), &recipe); err != nil {
		mach.EvAddErr(e, err, nil)
		return
	}
	a.recipe.Store(&recipe)
	mach.Add(S{ss.IngredientsReady, ss.RecipeReady}, nil)
}

// TODO enter

var _ = ss.SSHConn

func (a *Agent) SSHConnState(e *am.Event) {
	mach := a.Mach()
	args := am.ParseArgs[shared.ASSHConn](e.Args)
	sess := args.SSHSess
	// user := sess.User() TODO desktop / mobile for various UIs
	done := args.Done
	ctx := mach.NewStateCtx(ss.UIMode)

	screen, err := ui.NewSessionScreen(sess)
	if err != nil {
		err = fmt.Errorf("unable to create screen: %w", err)
		mach.EvAddErrState(e, ss.ErrUI, err, nil)
		return
	}

	// new UI will add UIReady
	mach.Remove1(ss.UIReady, nil)

	// screen init is required for cview, but not for tview TODO still?
	if err := screen.Init(); err != nil {
		_, _ = fmt.Fprintln(sess.Stderr(), "unable to init screen:", err)
		return
	}

	// TODO remote addr of local fwder, not the browser
	uiMain, err := a.newTUI(screen, sess.RemoteAddr().String())
	if err != nil {
		mach.EvAddErrState(e, ss.ErrUI, err, nil)
		return
	}

	// register
	a.tuis = append(a.tuis, uiMain)

	uiMain.Redraw()

	// start the UI
	mach.Fork(ctx, e, func() {
		defer close(done)
		if ctx.Err() != nil {
			return // expired
		}

		// TODO catch CTRL+C, CTRL+Q
		//   https://github.com/gliderlabs/ssh/issues/226
		err = uiMain.Start(sess.Close)
		// TODO log err if not EOF?

		mach.EvAdd1(e, ss.SSHDisconn, Pass(&shared.ASSHDisconn{
			Id: uiMain.Id,
		}))
	})
}

// newTUI creates and inits a TUI bound to the agent.
func (a *Agent) newTUI(
	screen tcell.Screen, clientAddr string,
) (*ui.TUIAgent, error) {
	uiMain := ui.NewTui(a.Mach(), a.Logger(), a.ConfigBase(), clientAddr)
	stories := ui.NewStories(uiMain, a.Actions(), a.Stories(), a.ConfigBase())
	chat := ui.NewChat(uiMain, slices.Clone(a.msgs))
	clock := ui.NewClock(uiMain, a.Store().ClockDiff)

	if err := uiMain.Init(screen, a.nextUIName(), stories, clock, chat); err != nil {
		return nil, err
	}

	return uiMain, nil
}

var _ = ss.SSHDisconn

func (a *Agent) SSHDisconnState(e *am.Event) {
	args := am.ParseArgs[shared.ASSHDisconn](e.Args)
	addr := args.Addr

	before := len(a.tuis)
	a.tuis = slices.DeleteFunc(a.tuis, func(t *ui.TUIAgent) bool {
		// dispose all on web disconn TODO add conn IDs via users, match IDs
		if args.Id == "" {
			amhelp.DisposeEv(t.MachTUI, e)
			return true
		}

		if t.Id == args.Id {
			return true
		}
		if t.ClientAddr == addr {
			return true
		}
		return false
	})

	after := len(a.tuis)
	if before == after {
		// TODO err state
		a.Mach().EvAddErr(e, fmt.Errorf("undisposed TUI"), nil)
	}
}

var _ = ss.UIMode

func (a *Agent) UIModeEnter(e *am.Event) bool {
	return a.Config.TUI.PortSSH != -1 || a.Config.TUI.PortWeb > 0
}

func (a *Agent) UIModeState(e *am.Event) {
	mach := a.Mach()
	ctx := mach.NewStateCtx(ss.UIMode)

	// SSH UI
	if a.Config.TUI.PortSSH != -1 {
		// new session handler passing to UINewSess state
		var handlerFn ssh.Handler = func(sess ssh.Session) {
			done := make(chan struct{})
			mach.EvAdd1(e, ss.SSHConn, Pass(&shared.ASSHConn{
				SSHSess: sess,
				Done:    done,
			}))

			// TODO WhenArgs for typed args
			// amhelp.WaitForAll(ctx, time.Hour*9999, mach.WhenArgs(ss.SSHDisconn, am.A{}))

			// keep this session alive
			select {
			case <-ctx.Done():
			case <-done:
			}
		}

		// start SSH
		mach.Fork(ctx, e, func() {
			// save srv ref
			optSrv := func(s *ssh.Server) error {
				mach.EvAdd1(e, ss.SSHReady, Pass(&shared.ASSHReady{
					SSHServer: s,
				}))
				return nil
			}

			addr := a.Config.TUI.Host + ":" + strconv.Itoa(a.Config.TUI.PortSSH)
			a.Log("SSH UI listening", "addr", addr)
			err := ssh.ListenAndServe(addr, handlerFn, optSrv)
			if err != nil {
				mach.EvAddErrState(e, ss.ErrUI, err, nil)
			}
		})
	}

	// web UI over livepage
	if a.Config.TUI.PortWeb > 0 {
		if err := a.startWebTUI(ctx, e); err != nil {
			mach.EvAddErrState(e, ss.ErrUI, err, nil)
		}
	}
}

// startWebTUI serves the TUI over livepage on [ConfigTUI.PortWeb].
func (a *Agent) startWebTUI(ctx context.Context, e *am.Event) error {
	mach := a.Mach()
	cfg := a.ConfigBase()

	screen, err := tclive.NewScreen(ctx, tclive.Opts{
		Title:           cfg.Agent.Label,
		RefreshInterval: 100 * time.Millisecond,
		Live: lp.Opts{
			Debounce: 100 * time.Millisecond,
		},
	})
	if err != nil {
		return err
	}
	uiMain, err := a.newTUI(screen, "livepage")
	if err != nil {
		screen.Fini()
		return err
	}
	a.tuis = append(a.tuis, uiMain)

	addr := cfg.TUI.Host + ":" + strconv.Itoa(cfg.TUI.PortWeb)
	if cfg.DockerMode {
		addr = "0.0.0.0:" + strconv.Itoa(cfg.TUI.PortWeb)
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           screen.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		err := srv.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			mach.EvAddErrState(e, ss.ErrUI, err, nil)
		}
	}()
	a.LogCtx(ctx, "web TUI listening", "addr", addr)

	// close the server when UIMode ends, even if the TUI never started
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()

	uiMain.Redraw()
	mach.Fork(ctx, e, func() {
		err := uiMain.Start(func() error {
			_ = srv.Close()
			screen.Fini()
			return nil
		})
		if err != nil && err.Error() != "EOF" {
			a.LogCtx(ctx, "web TUI stopped", "err", err)
		}
	})

	return nil
}

func (a *Agent) UIModeEnd(e *am.Event) {
	// TUIs
	for _, ui := range a.tuis {
		_ = ui.Stop()
	}
	a.tuis = nil

	// SSHs
	if a.srvUI != nil {
		_ = a.srvUI.Close()
	}
}

// TODO enter

var _ = ss.SSHReady

func (a *Agent) SSHReadyState(e *am.Event) {
	s := am.ParseArgs[shared.ASSHReady](e.Args).SSHServer
	a.srvUI = s
}

var _ = ss.UIMsg

func (a *Agent) UIMsgEnter(e *am.Event) bool {
	return am.ParseArgs[shared.AUIMsg](e.Args).Msg != nil
}

func (a *Agent) UIMsgState(e *am.Event) {
	msg := am.ParseArgs[shared.AUIMsg](e.Args).Msg
	a.msgs = append(a.msgs, msg)
	a.Log(ss.UIMsg, "text", msg.Text)
}

var _ = ss.Prompt

func (a *Agent) PromptEnter(e *am.Event) bool {
	// call super
	if !a.AgentLLM.PromptEnter(e) {
		return false
	}

	p := am.ParseArgs[shared.APrompt](e.Args).Prompt
	// long enough or a reference
	return len(p) >= a.Config.Cook.MinPromptLen || shared.NumRef(p) != -1
}

func (a *Agent) PromptState(e *am.Event) {
	mach := a.Mach()
	ctx := mach.NewStateCtx(ss.Prompt)

	limit := a.Config.AI.ReqLimit
	if int(mach.Time(S{ss.RequestingAI}).Sum(nil)) > limit {
		_ = a.OutputPhrase("ReqLimitReached", limit)
		a.reqLimitOk.Store(false)
		a.UserInput = ""
		return
	}

	if mach.Is1(ss.Interrupted) {
		_ = a.OutputPhrase("ResumeNeeded")
		return
	}

	// call super
	a.AgentLLM.PromptState(e)

	// start orienting if the input wasnt expected
	wasntPending := e.Transition().TimeIndexBefore().Not1(ss.InputPending)
	if mach.Not1(ss.InputPending) && wasntPending {
		// handle result
		mach.Fork(ctx, e, func() {
			amhelp.EvAdd1Sync(ctx, e, mach, ss.Orienting, e.Args)
			<-mach.WhenNot1(ss.Orienting, ctx)
			if ctx.Err() != nil {
				return // expired
			}

			move := a.MoveOrienting.Load()
			if move == nil {
				return
			}
			a.MoveOrienting.Store(nil)

			// exec the move
			mach.EvAdd1(e, ss.OrientingMove, Pass(&agentllm.AOrientingMove{
				Move: move,
			}))
		})
	}
}

// InputPendingState is a test mocking handler.
var _ = ss.InputPending

func (a *Agent) InputPendingState(e *am.Event) {
	mach := a.Mach()
	if !a.Config.Debug.Mock || !mock.Active {
		return
	}

	errs := mach.Tick(ss.ErrAI)

	switch mach.Tick(ss.InputPending) {
	case 1 + errs:
		if p := mock.FlowPromptIngredients; p != "" {
			mach.EvAdd1(e, ss.Prompt, Pass(&shared.APrompt{Prompt: p}))
		}
	case 3 + errs:
		if p := mock.FlowPromptRecipe; p != "" {
			mach.EvAdd1(e, ss.Prompt, Pass(&shared.APrompt{Prompt: p}))
		}
	case 5 + errs:
		if p := mock.FlowPromptCooking; p != "" {
			mach.EvAdd1(e, ss.Prompt, Pass(&shared.APrompt{Prompt: p}))
		}
	}
}

var _ = ss.UIReady

func (a *Agent) UIReadyEnter(e *am.Event) bool {
	for _, ui := range a.tuis {
		if ui.MachTUI.Not1(ss.Ready) {
			return false
		}
	}

	return true
}

// TODO enter?
// 		// stop on a DB err
// 		if mach.WillBe1(ss.ErrDB) {
// 			return
// 		}

var _ = ss.DBStarting

func (a *Agent) DBStartingState(e *am.Event) {
	mach := a.Mach()
	ctx := mach.NewStateCtx(ss.DBStarting)

	mach.Fork(ctx, e, func() {
		dbFile := filepath.Join(a.Config.Agent.Dir, "cook.sqlite")
		conn, _, err := db.Open(dbFile)
		if ctx.Err() != nil {
			return // expired
		}
		if err != nil {
			shared.AddErrDB(e, mach, err)
			return
		}
		a.dbConn = conn

		if ctx.Err() != nil {
			return // expired
		}
		mach.Add1(ss.DBReady, nil)
	})
}

var _ = ss.StepCompleted

func (a *Agent) StepCompletedState(e *am.Event) {
	step := am.ParseArgs[AStepCompleted](e.Args).ID
	if rand.Intn(a.Config.Cook.StepCommentFreq) != 0 && a.mem.Has1(step) {
		return
	}

	// skip when some story is about to change (like StoryCookingStarted)
	if a.Mach().WillBe1(ss.StoryChanged) {
		return
	}

	schema := a.mem.Schema()
	comments := a.stepComments.Load()
	if comments == nil {
		a.Log("step comments missing")
		return
	}

	// max index
	idxMax := 0
	for name, state := range schema {
		// TODO enum
		if !strings.HasPrefix(name, "Step") {
			continue
		}
		// TODO enum
		idxMax = max(idxMax, amhelp.TagValueInt(state.Tags, "idx"))
	}

	// match the index of the step to comments
	state := schema[step]
	idx := -1
	for _, t := range state.Tags {
		if strings.HasPrefix(t, "idx:") {
			var err error
			idx, err = strconv.Atoi(t[4:])
			if err != nil {
				a.Log("invalid idx tag", "tag", t)
				return
			}
			break
		}
	}
	if idx != idxMax && idx >= len(comments.Comments) {
		a.Log("no step comment", "step", step)
		return
	}

	a.Output(comments.Comments[idx], shared.FromAssistant)
	// TODO add to the CookingStarted prompt history
}

var _ = ss.StepCommentsReady

func (a *Agent) StepCommentsReadyEnd(e *am.Event) {
	a.stepComments.Store(nil)
}

var _ = ss.JokesReady

func (a *Agent) JokesReadyEnd(e *am.Event) {
	a.jokes.Store(&sa.ResultGenJokes{})
}

var _ = ss.IngredientsReady

func (a *Agent) IngredientsReadyEnd(e *am.Event) {
	a.ingredients.Store(&[]sa.Ingredient{})
	err := a.initMem()
	a.Mach().EvAddErrState(e, ss.ErrMem, err, nil)
}

var _ = ss.ConfigUpdate

func (a *Agent) ConfigUpdateState(e *am.Event) {
	mach := a.Mach()
	ctx := mach.NewStateCtx(ss.ConfigUpdate)
	mock := mach.Is1(ss.Mock)

	// call super
	a.AgentLLM.ConfigUpdateState(e)

	// re-check stories
	mach.EvRemove(e, states.CookGroups.Stories, nil)
	mach.EvAdd1(e, ss.CheckStories, nil)
	if mock {
		mach.EvAdd1(e, ss.Mock, nil)
	}

	// save config TODO migrate to https://github.com/calico32/kdl-go?
	cfg := a.Config
	mach.Fork(ctx, e, func() {
		data, err := kdl.Marshal(cfg)
		if err != nil {
			mach.AddErr(err, nil)
			return
		}

		// format and save
		data = []byte(shared.KdlFormat(data, ConfigDefault()))
		mach.AddErr(os.WriteFile(cfg.File, data, 0644), nil)
	})
}

var _ = ss.StoryAction

func (a *Agent) StoryActionEnter(e *am.Event) bool {
	return am.ParseArgs[shared.AStoryAction](e.Args).ID != ""
}

func (a *Agent) StoryActionState(e *am.Event) {
	id := am.ParseArgs[shared.AStoryAction](e.Args).ID
	var action *shared.Action
	for _, key := range a.storiesOrder {
		s := a.stories[key]

		for i := range s.Actions {
			act := &s.Actions[i]
			if act.ID == id {
				action = act
				break
			}
		}
	}

	// TODO move to Enter
	if action == nil {
		a.Mach().EvAddErr(e, fmt.Errorf("action not found: %s", id), nil)
		return
	}

	// execute TODO fork?
	action.Action()
}

var _ = ss.UIRenderClock

func (a *Agent) UIRenderClockState(e *am.Event) {
	diff := am.ParseArgs[shared.AUIRenderClock](e.Args).ClockDiff
	a.Store().ClockDiff = diff
}

// ///// ///// /////

// ///// STORIES

// ///// ///// /////

var _ = ss.StoryWakingUp

func (a *Agent) StoryWakingUpState(e *am.Event) {
	mach := a.Mach()
	ctx := mach.NewStateCtx(ss.StoryWakingUp)
	a.preWakeupSum = mach.Time(states.CookGroups.BootGen).Sum(nil)

	// loop guards
	a.loop = amhelp.NewStateLoop(mach, ss.Loop, nil)

	// unblock and check if DB is fine
	mach.Fork(ctx, e, func() {
		<-mach.When1(ss.DBReady, ctx)

		a.Output("...", shared.FromAssistant)
		genStates := states.CookGroups.BootGen
		chans := make([]<-chan struct{}, len(genStates))
		for i, s := range genStates {
			chans[i] = mach.WhenTime1(s, 1, ctx)
		}
		err := amhelp.WaitForAny(ctx, time.Minute, chans...)
		if err != nil {
			// expiration and timeout errors only
			return
		}

		// one of Gen activated, inform the user
		a.Output("...", shared.FromAssistant)
	})
}

func (a *Agent) StoryWakingUpEnd(e *am.Event) {
	// announce only if waking up took some time (any related Gen* was triggered)
	postWakeupSum := a.Mach().Time(states.CookGroups.BootGen).Sum(nil)
	if postWakeupSum > a.preWakeupSum {
		_ = a.OutputPhrase("WokenUp")
	}
}

var _ = ss.StoryIngredientsPicking

func (a *Agent) StoryIngredientsPickingState(e *am.Event) {
	mach := a.Mach()
	ctx := mach.NewStateCtx(ss.StoryIngredientsPicking)
	llm := a.pIngredientsPicking

	params := sa.ParamsIngredientsPicking{
		MinIngredients: a.Config.Cook.MinIngredients,
	}

	// clean up
	if !a.storyIngredientsPickingCleanup(e) {
		return
	}

	_ = a.OutputPhrase("IngredientsPicking", a.Config.Cook.MinIngredients)
	a.loopIngredients = amhelp.NewStateLoop(mach, ss.StoryIngredientsPicking, func() bool {
		return a.reqLimitOk.Load()
	})

	// unblock
	mach.Fork(ctx, e, func() {
		defer a.Mach().PanicToErr(nil)

		for a.loopIngredients.Ok(nil) {

			// wait for the prompt
			mach.EvAdd1(e, ss.InputPending, nil)
			<-mach.When1(ss.Prompt, ctx)
			if ctx.Err() != nil {
				return // expired
			}
			params.Prompt = a.UserInput

			// run the prompt (checks ctx)
			res, _, err := llm.Exec(e, params, nil)
			if ctx.Err() != nil {
				return // expired
			}
			if err != nil {
				mach.EvAddErrState(e, ss.ErrAI, err, nil)
				return
			}

			// remember
			a.ingredients.Store(&res.Ingredients)

			// if enough, add ingredients to memory and finish
			if len(res.Ingredients) >= a.Config.Cook.MinIngredients {
				schema := a.mem.Schema()
				names := a.mem.StateNames()
				newNames := make([]string, len(res.Ingredients))
				for i, ing := range res.Ingredients {
					if ing.Amount <= 0 {
						mach.EvAddErr(e, fmt.Errorf("amount missing for %s", ing.Name), nil)
						continue
					}
					if len(ing.Name) < 3 {
						continue
					}

					name := "Ingredient" + shared.PascalCase(ing.Name)
					schema[name] = am.State{}
					names = append(names, name)
					newNames[i] = name
				}

				// save mem and the list
				err = a.mem.SetSchema(schema, names)
				if err != nil {
					mach.AddErrState(ss.ErrMem, err, nil)
					return
				}
				// mark the ingredients as active
				a.mem.Add(newNames, nil)
				// TODO DB save?

				// next
				mach.Add1(ss.IngredientsReady, nil)
				break
			}

			msg := fmt.Sprintf("I need at least %d ingredients to continue.", a.Config.Cook.MinIngredients)
			if res.RedoMsg == "" {
				mach.EvAddErr(e, fmt.Errorf("not enough ingredients, but redo msg empty"), nil)
			} else {
				msg = res.RedoMsg
			}
			a.Output(msg, shared.FromAssistant)

			// feed back the current list, update the UI, and go again
			params.Ingredients = res.Ingredients
		}
	})
}

func (a *Agent) StoryIngredientsPickingEnd(e *am.Event) {
	a.pIngredientsPicking.HistClean()
}

var _ = ss.StoryRecipePicking

func (a *Agent) StoryRecipePickingEnter(e *am.Event) bool {
	ing := a.ingredients.Load()
	return ing != nil && len(*ing) > 0
}

func (a *Agent) StoryRecipePickingState(e *am.Event) {
	mach := a.Mach()
	ctx := mach.NewStateCtx(ss.StoryRecipePicking)
	llm := a.pRecipePicking
	params := sa.ParamsRecipePicking{
		Amount:      a.Config.Cook.GenRecipes,
		Ingredients: *a.ingredients.Load(),
	}

	// clean up
	if !a.storyRecipePickingCleanup(e) {
		return
	}

	// merged phrase
	_ = a.Output(a.Phrase("IngredientsPickingEnd")+" "+a.Phrase("RecipePicking"), shared.FromAssistant)
	a.loopRecipe = amhelp.NewStateLoop(mach, ss.StoryRecipePicking, func() bool {
		return a.reqLimitOk.Load()
	})

	// unblock
	mach.Fork(ctx, e, func() {
		i := 1
		for a.loopRecipe.Ok(nil) {

			// run the prompt (checks ctx)
			res, _, err := llm.Exec(e, params, nil)
			if ctx.Err() != nil {
				return // expired
			}
			if err != nil {
				mach.EvAddErrState(e, ss.ErrAI, err, nil)
				return
			}

			// TODO scrape for correct ImageURL using searxng
			imgUrl := "https://example.com/image.jpg"

			// build the offer list and the msg
			lenRecipes := len(res.Recipes)
			a.OfferList = make([]string, lenRecipes+1)
			tmpl := func(r *sa.Recipe) string {
				return fmt.Sprintf("%s\n   %s", r.Name, imgUrl)
			}
			for i, rec := range res.Recipes {
				a.OfferList[i] = tmpl(&rec)
			}
			a.OfferList[lenRecipes] = tmpl(&res.ExtraRecipe)
			a.Output(res.Summary+"\n\n"+a.BuildOffer(), shared.FromAssistant)

			// ask the user
			mach.EvAdd1(e, ss.InputPending, nil)
			<-mach.When1(ss.Prompt, ctx)
			if ctx.Err() != nil {
				return // expired
			}

			// dereference the prompt TODO extract
			retOffer := make(chan *shared.OfferRef)
			mach.EvAdd1(e, ss.CheckingMenuRefs, Pass(&shared.ACheckingMenuRefs{
				Prompt:      a.UserInput,
				RetOfferRef: retOffer,
				CheckLLM:    true,
			}))
			var offerIdx int
			select {
			case ret := <-retOffer:
				if ret == nil {
					// TODO next round of recipes
					mach.Log("no offer match, round %d", i+2)
					continue
				}
				offerIdx = ret.Index
			case <-ctx.Done():
				return
			}

			// pick the recipe
			var recipe sa.Recipe
			if offerIdx == len(res.Recipes) {
				recipe = res.ExtraRecipe
			} else {
				recipe = res.Recipes[offerIdx]
			}

			a.recipe.Store(&recipe)
			mach.EvAdd1(e, ss.RecipeReady, nil)
			break
		}
	})
}

func (a *Agent) StoryRecipePickingEnd(e *am.Event) {
	a.pRecipePicking.HistClean()
}

var _ = ss.StoryCookingStarted

func (a *Agent) StoryCookingStartedEnter(e *am.Event) bool {
	return a.recipe.Load() != nil
}

func (a *Agent) StoryCookingStartedState(e *am.Event) {
	mach := a.Mach()
	ctx := mach.NewStateCtx(ss.StoryCookingStarted)
	llm := a.pCookingStarted
	params := sa.ParamsCookingStarted{
		Recipe: *a.recipe.Load(),
	}

	// clean up
	if !a.storyCookingStartedCleanup(e) {
		return
	}

	// chat
	_ = a.OutputPhrase("CookingStarted", a.recipe.Load().Name)
	a.Output(params.Recipe.Name+": "+params.Recipe.Steps, shared.FromNarrator)
	a.loopCooking = amhelp.NewStateLoop(mach, ss.StoryCookingStarted, func() bool {
		return a.reqLimitOk.Load()
	})

	// unblock
	mach.Fork(ctx, e, func() {

		// wait for related prompts TODO config
		err := amhelp.WaitForAll(ctx, 5*time.Minute,
			mach.When1(ss.StepsReady, ctx),
			mach.When1(ss.StepCommentsReady, ctx),
		)
		if ctx.Err() != nil {
			return // expired
		}
		if err != nil {
			mach.EvAddErr(e, err, nil)
			return
		}
		params.ExtractedSteps = a.mem.StateNames().FilterMatch(sa.MatchSteps)

		for a.loopCooking.Ok(nil) {
			res := &sa.ResultCookingStarted{}
			var err error

			// wait for a prompt TODO use amhelp?
			mach.EvAdd1(e, ss.InputPending, nil)
			<-mach.When1(ss.InputPending, ctx)
			<-mach.When1(ss.Prompt, ctx)
			a.runOrienting(ctx, e)

			// run the prompt (checks ctx)
			res, _, err = llm.Exec(e, params, nil)
			if ctx.Err() != nil {
				return // expired
			}
			if err != nil {
				mach.EvAddErrState(e, ss.ErrAI, err, nil)
				return
			}

			// wait for orienting to finish
			<-mach.WhenNot1(ss.Orienting, ctx)
			if ctx.Err() != nil {
				return // expired
			}
			move := a.MoveOrienting.Load()
			if move != nil {
				a.MoveOrienting.Store(nil)
				// TODO local prompt
				// a.Output(move.Answer, shared.FromAssistant)
				mach.Add1(ss.OrientingMove, Pass(&agentllm.AOrientingMove{
					Move: move,
				}))
			} else if res.Answer != "" {
				a.Output(res.Answer, shared.FromAssistant)
			}
		}
	})
}

func (a *Agent) StoryCookingStartedEnd(e *am.Event) {
	a.pCookingStarted.HistClean()
}

var _ = ss.StoryJoke

func (a *Agent) StoryJokeEnter(e *am.Event) bool {
	return a.hasJokes()
}

func (a *Agent) StoryJokeState(e *am.Event) {
	mach := a.Mach()
	ctx := mach.NewStateCtx(ss.StoryJoke)
	// deactivate via ChangeStories, not directly TODO use mach.Schedule
	mach.Fork(ctx, e, func() {
		if ctx.Err() != nil {
			return // expired
		}
		time.Sleep(3 * time.Second)
		a.StoryDeactivate(e, ss.StoryJoke)
	})

	// untick no-joke-msg
	a.jokeRefusedMsg = false

	// get the 1st joke and forget it
	jokes := a.jokes.Load()
	idx := rand.Intn(len(jokes.Jokes))
	a.Output(jokes.Jokes[idx], shared.FromAssistant)
	jokes.Jokes = slices.Delete(jokes.Jokes, idx, idx+1)
	err := a.Queries().RemoveJoke(ctx, jokes.IDs[idx])
	if err != nil {
		mach.EvAddErrState(e, ss.ErrDB, err, nil)
		return
	}

	// get more if we ran out
	if len(jokes.Jokes) < 1 {
		mach.EvAdd1(e, ss.GenJokes, nil)
	}
}

var _ = ss.StoryMealReady

func (a *Agent) StoryMealReadyState(e *am.Event) {
	_ = a.OutputPhrase(ss.StoryMealReady)
}

var _ = ss.StoryMemoryWipe

func (a *Agent) StoryMemoryWipeState(e *am.Event) {
	mach := a.Mach()
	ctx := mach.NewStateCtx(ss.StoryMemoryWipe)
	var err error

	// unblock
	mach.Fork(ctx, e, func() {
		defer a.StoryDeactivate(e, ss.StoryMemoryWipe)

		// unset DB
		a.AgentLLM.MemoryWipe(ctx, e)
		err = a.Queries().DeleteAllIngredients(ctx)
		mach.EvAddErrState(e, ss.ErrDB, err, nil)
		err = a.Queries().DeleteAllJokes(ctx)
		mach.EvAddErrState(e, ss.ErrDB, err, nil)

		// unset mem and boot again
		mach.EvRemove(e, SAdd(
			states.CookGroups.BootGenReady,
			S{ss.StepsReady, ss.StepCommentsReady, ss.RecipeReady, ss.IngredientsReady},
			// TODO tmp fix for no stories unsetting
			am.SRem(states.CookGroups.Stories, S{ss.StoryMemoryWipe}),
		), nil)
		mach.EvAdd1(e, ss.UICleanOutput, nil)
	})
}

var _ = ss.StoryStartAgain

func (a *Agent) StoryStartAgainState(e *am.Event) {
	defer a.StoryDeactivate(e, ss.StoryStartAgain)

	// clear and restart
	a.Mach().EvAdd1(e, ss.UICleanOutput, nil)
	a.Mach().EvRemove(e, S{ss.StepsReady, ss.StepCommentsReady, ss.RecipeReady, ss.IngredientsReady}, nil)
	a.StoryActivate(e, ss.StoryIngredientsPicking)
}
