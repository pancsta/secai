// Package script is a minimal CLI agent with a single reply prompt.
package script

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"runtime/debug"
	"time"

	amhelp "github.com/pancsta/asyncmachine-go/pkg/helpers"
	am "github.com/pancsta/asyncmachine-go/pkg/machine"
	"github.com/pancsta/secai"
	sa "github.com/pancsta/secai/examples/script/schema"
	"github.com/pancsta/secai/examples/script/states"
	"github.com/pancsta/secai/shared"
)

var ss = states.ScriptStates

type S = am.S

//go:embed config.tpl.kdl
var ConfigTpl []byte

// ///// ///// /////

// ///// CONFIG

// ///// ///// /////

type Config struct {
	shared.Config

	Script ConfigScript
}

type ConfigScript struct {
	// Idle time after which the agent exits.
	SessionTimeout time.Duration `kdl:",duration"`
}

func ConfigDefault() Config {
	cfg := Config{
		Config: shared.ConfigDefault(),
		Script: ConfigScript{
			SessionTimeout: time.Hour,
		},
	}
	cfg.Agent.ID = "script"
	cfg.Agent.Label = "secai script"
	cfg.Agent.Dir = "tmp-script"

	// no web UI, TUI, nor debug tools
	cfg.Web.Addr = "-1"
	cfg.Web.DBPort = -1
	cfg.Web.LogPort = -1
	cfg.TUI.PortSSH = -1
	cfg.TUI.PortWeb = -1
	cfg.Debug.REPL = false
	cfg.Debug.DBGAddr = ""

	return cfg
}

// ///// ///// /////

// ///// AGENT

// ///// ///// /////

type Agent struct {
	// inherit from AgentBase
	*secai.AgentBase

	// public

	Config *Config

	// prompts

	pReply *sa.PromptReply
}

var _ shared.AgentAPI = &Agent{}

// NewScript returns a preconfigured instance of Agent.
func NewScript(ctx context.Context, cfg *Config) (*Agent, error) {
	a := New(ctx)
	if err := a.Init(cfg); err != nil {
		return nil, err
	}

	return a, nil
}

// New returns a custom instance of Agent.
func New(ctx context.Context) *Agent {
	return &Agent{
		AgentBase: secai.NewAgent(ctx, ss.Names(), states.ScriptSchema),
	}
}

func (a *Agent) Init(cfg *Config) error {
	APrefix = cfg.Agent.ID
	a.Config = cfg

	// call super
	err := a.AgentBase.Init(a, &a.Config.Config, amhelp.LogArgsMapper,
		states.ScriptGroups, states.ScriptStates, nil)
	if err != nil {
		return err
	}

	// prompts
	a.pReply = sa.NewPromptReply(a)

	return nil
}

// HistoryStates returns a list of states to track in the history.
func (a *Agent) HistoryStates() S {
	return S{ss.ScriptReply, ss.Reply}
}

func (a *Agent) Splash() string {
	cfg := a.Config
	version := "devel"
	if info, ok := debug.ReadBuildInfo(); ok {
		version = info.Main.Version
	}

	return fmt.Sprintf(`%s %s

Dir:    %s
Log:    %s
Config: %s

`, cfg.Agent.Label, version, cfg.Agent.Dir, cfg.Agent.LogPath(false), cfg.File)
}

// ///// ///// /////

// ///// API STUBS

// ///// ///// /////

// Script has no UI stories, actions, nor a memory machine.

func (a *Agent) Msgs() []*shared.Msg {
	return nil
}

func (a *Agent) MachSchema() (am.Schema, S) {
	return a.Mach().Schema(), a.Mach().StateNames()
}

func (a *Agent) Actions() []shared.ActionInfo {
	return nil
}

func (a *Agent) Stories() []shared.StoryInfo {
	return nil
}

func (a *Agent) Story(string) *shared.Story {
	return nil
}

func (a *Agent) DBAgent() *sql.DB {
	return a.DbConn
}

func (a *Agent) MachMem() *am.Machine {
	return nil
}

func (a *Agent) OrientingMoves() map[string]string {
	return nil
}

// ///// ///// /////

// ///// ARGS

// ///// ///// /////

// APrefix is the args prefix, set from config.
var APrefix = "script"

type Args struct {
	am.ArgsBase
}

func (Args) ArgsPrefix() string {
	return APrefix
}

// -----

type AReply struct {
	Args

	// The reply text.
	Text string `log:"text"`
}

func (AReply) ArgsState() string {
	return ss.Reply
}
