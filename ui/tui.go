package ui

import (
	"errors"
	"log/slog"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/ssh"
	"github.com/gdamore/tcell/v2"
	"github.com/gdamore/tcell/v2/terminfo"
	amhelp "github.com/pancsta/asyncmachine-go/pkg/helpers"
	am "github.com/pancsta/asyncmachine-go/pkg/machine"
	arpc "github.com/pancsta/asyncmachine-go/pkg/rpc"
	ssam "github.com/pancsta/asyncmachine-go/pkg/states"
	"github.com/pancsta/cview"

	"github.com/pancsta/secai/shared"
	ssbase "github.com/pancsta/secai/states"
	"github.com/pancsta/secai/ui/states"
)

// aliases

type S = am.S

var ss = ssbase.AgentBaseStates
var ssT = states.TUIStates

type TUIAgent struct {
	*ssam.DisposedHandlers

	// MachTUI is a mach dedicated to this UI instance (fork)
	MachTUI    *am.Machine
	ClientAddr string
	Id         string

	chat    *Chat
	clock   *Clock
	stories *Stories

	agent   *am.Machine
	logger  *slog.Logger
	app     *cview.Application
	layout  *cview.Grid
	dispose func() error
	// disposeMx guards dispose.
	disposeMx sync.Mutex
	cfg       *shared.Config
}

// theme

var (
	themeButtonBg         = tcell.ColorBlue
	themeButtonBgClicked  = tcell.ColorGreen
	themeButtonBgDisabled = tcell.ColorDarkGray
	themeBgColor          = tcell.ColorIsRGB | tcell.ColorValid | 0x242424
	clickDelay            = 500 * time.Millisecond
)

func NewTui(agent *am.Machine, logger *slog.Logger, config *shared.Config, clientAddr string) *TUIAgent {

	c := &TUIAgent{
		DisposedHandlers: &ssam.DisposedHandlers{},
		ClientAddr:       clientAddr,
		Id:               amhelp.RandId(10),

		agent:  agent,
		logger: logger,
		app:    cview.NewApplication(),
		cfg:    config,
	}

	return c
}

// ///// ///// /////

// ///// METHODS

// ///// ///// /////

func (t *TUIAgent) Init(
	screen tcell.Screen, name string, stories *Stories, clock *Clock, chat *Chat,
) error {

	t.stories = stories
	t.clock = clock
	t.chat = chat

	id := "tui-" + t.agent.Id() + "-" + name
	machTUI, err := am.NewCommon(t.agent.NewStateCtx(ss.UIMode), id, states.TUISchema, ssT.Names(), t, t.agent, nil)
	if err != nil {
		return err
	}
	machTUI.SetGroups(states.TUIGroups, states.TUIStates)
	shared.MachTelemetry(machTUI, nil)
	t.MachTUI = machTUI
	mach := t.agent
	if t.cfg.Debug.REPL {
		opts := arpc.ReplOpts{
			AddrDir: filepath.Join(t.cfg.Agent.Dir, "repl"),
		}
		if err := arpc.MachRepl(mach, "", &opts); err != nil {
			return err
		}
	}

	if err := t.stories.Init(); err != nil {
		return err
	}
	if err := t.clock.Init(); err != nil {
		return err
	}
	if err := t.chat.Init(); err != nil {
		return err
	}
	t.InitComponents()

	// WASM or test screen
	if screen != nil {
		screen.EnableMouse(tcell.MouseMotionEvents)
		// TODO enable paste?
		t.app.SetScreen(screen)
	}

	return nil
}

func (t *TUIAgent) DisposingState(e *am.Event) {
	t.DisposedHandlers.DisposingState(e)
	t.runDispose()
	t.app.Stop()
}

func (t *TUIAgent) InitComponents() {
	leftColumn := cview.NewFlex()
	leftColumn.SetDirection(cview.FlexRow)
	leftColumn.AddItem(t.clock.layout, 5, 1, false)
	leftColumn.AddItem(t.chat.layout, 0, 1, true)

	t.layout = cview.NewGrid()
	t.layout.SetBackgroundTransparent(false)
	t.layout.AddItem(leftColumn,
		0, 0, 1, 1, 0, 0, false)
	t.layout.AddItem(t.stories.layout,
		0, 1, 1, 1, 0, 0, false)

	t.app = cview.NewApplication()
	t.app.SetRoot(t.layout, true)
	t.app.EnableMouse(true)

	// catch ctrl+c
	t.app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyCtrlC {
			_ = t.Stop()
			return nil
		}

		return event
	})
}

func (t *TUIAgent) Stop() error {
	t.runDispose()
	t.app.Stop()

	return nil
}

// runDispose releases the UI's disposable resources exactly once. cview can
// stop the app on its own (finalizing the screen), which skips [Stop] and would
// otherwise leak resources like livepage HTTP servers.
func (t *TUIAgent) runDispose() {
	t.disposeMx.Lock()
	dispose := t.dispose
	t.dispose = nil
	t.disposeMx.Unlock()

	if dispose != nil {
		_ = dispose()
	}
}

func (t *TUIAgent) Redraw() {
	t.app.SetAfterDrawFunc(func(screen tcell.Screen) {
		// over-draw in cview
		t.clock.Redraw()
	})
	go t.app.QueueUpdateDraw(func() {})
}

// Start starts the UI and optionally returns the error and mutates with UIErr.
func (t *TUIAgent) Start(dispose func() error) error {
	t.disposeMx.Lock()
	t.dispose = dispose
	t.disposeMx.Unlock()

	// start the UI
	t.MachTUI.Add(S{ssT.Start, ssT.Ready}, nil)
	go t.agent.Add1(ss.UIReady, nil)

	// block on UI loop
	err := t.app.Run()

	// the app may stop on its own (cview finalizes the screen)
	t.runDispose()
	if err != nil && err.Error() != "EOF" {
		t.logger.Warn("TUI stopped", "id", t.Id, "err", err)
		t.agent.AddErrState(ss.ErrUI, err, nil)
	}

	return err
}

func (t *TUIAgent) Logger() *slog.Logger {
	return t.logger
}

// ///// ///// /////

// ///// SSH

// ///// ///// /////

func NewSessionScreen(s ssh.Session) (tcell.Screen, error) {
	pi, ch, ok := s.Pty()
	if !ok {
		return nil, errors.New("no pty requested")
	}
	ti, err := terminfo.LookupTerminfo(pi.Term)
	if err != nil {
		return nil, err
	}

	t := &tty{
		Session: s,
		ch:      ch,
	}
	t.size.Store(&pi.Window)
	screen, err := tcell.NewTerminfoScreenFromTtyTerminfo(t, ti)
	if err != nil {
		return nil, err
	}

	return screen, nil
}

type tty struct {
	ssh.Session
	size     atomic.Pointer[ssh.Window]
	ch       <-chan ssh.Window
	resizecb func()
	mu       sync.Mutex
}

func (t *tty) Start() error {
	go func() {
		for win := range t.ch {
			t.size.Store(&win)
			t.notifyResize()
		}
	}()

	return nil
}

func (t *tty) Stop() error {
	return nil
}

func (t *tty) Drain() error {
	return nil
}

func (t *tty) WindowSize() (window tcell.WindowSize, err error) {
	return tcell.WindowSize{
		Width:  t.size.Load().Width,
		Height: t.size.Load().Height,
	}, nil
}

func (t *tty) NotifyResize(cb func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.resizecb = cb
}

func (t *tty) notifyResize() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.resizecb != nil {
		t.resizecb()
	}
}
