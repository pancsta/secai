// Package pacman is a cview Pac-Man TUI backed by an asyncmachine state machine.
// The maze cells are nested states, eg Row1Col5Ghost. An AgentBase layer provides
// AI config and prompts, while EventMove drives the game.
package pacman

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	mrand "math/rand"
	"math/rand/v2"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	amhelp "github.com/pancsta/asyncmachine-go/pkg/helpers"
	am "github.com/pancsta/asyncmachine-go/pkg/machine"
	"github.com/pancsta/cview"

	"github.com/pancsta/secai"
	sa "github.com/pancsta/secai/examples/pacman/schema"
	"github.com/pancsta/secai/examples/pacman/states"
	"github.com/pancsta/secai/shared"
)

var ss = states.PacmanStates

//go:embed config.tpl.kdl
var ConfigTpl []byte

//go:embed schema/godoc.json
var schemaGodoc []byte

// ///// ///// /////

// ///// CONFIG

// ///// ///// /////

type Config struct {
	shared.Config

	Pacman ConfigPacman
}

type ConfigPacman struct {
	// Tick is the game tick interval for Pac-Man moves and ghost ticks.
	Tick time.Duration `kdl:",duration"`
	// TickModel is the game tick interval used while the local model drives
	// Pac-Man, for faster demos.
	TickModel time.Duration `kdl:",duration"`
	// AttackMoves is how many moves Pac-Man can eat ghosts after a power pellet.
	AttackMoves int
	// ExitOnEnd quits the TUI shortly after the game ends (demos).
	ExitOnEnd bool
	// DoneFile is created when the game ends (demo orchestration).
	DoneFile string
	// ModelStatesAllDir is the all-states model directory.
	ModelStatesAllDir string
	// ModelStatesSimpleDir is the simple state-only model directory.
	ModelStatesSimpleDir string
}

// defaultAttackMoves is the default number of ghost-eating moves after a power
// pellet.
const defaultAttackMoves = 10

// AutopilotMode is the CLI-selected autopilot backend.
type AutopilotMode string

const (
	AutopilotOff          AutopilotMode = ""
	AutopilotLLM          AutopilotMode = "llm"
	AutopilotSys1         AutopilotMode = "sys1"
	AutopilotStatesAll    AutopilotMode = "states-all"
	AutopilotStatesSimple AutopilotMode = "states-simple"
)

// ParseAutopilot validates a CLI autopilot mode.
func ParseAutopilot(mode string) (AutopilotMode, error) {
	switch m := AutopilotMode(mode); m {
	case AutopilotOff, AutopilotLLM, AutopilotSys1, AutopilotStatesAll,
		AutopilotStatesSimple:
		return m, nil
	}

	return "", fmt.Errorf("unknown autopilot mode %q", mode)
}

func ConfigDefault() Config {
	cfg := Config{
		Config: shared.ConfigDefault(),
		Pacman: ConfigPacman{
			Tick:                 100 * time.Millisecond,
			TickModel:            100 * time.Millisecond,
			AttackMoves:          defaultAttackMoves,
			ModelStatesAllDir:    "testdata/inference/states-all",
			ModelStatesSimpleDir: "testdata/inference/states-simple",
		},
	}
	cfg.Agent.ID = "pacman"
	cfg.Agent.Label = "secai pacman"
	cfg.Agent.Dir = "tmp-pacman"
	cfg.Agent.Intro = "A Pac-Man TUI example with an LLM autopilot."

	// the cview app is the only UI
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

// Pacman is the Pac-Man TUI and AI application.
type Pacman struct {
	// inherit from AgentBase
	*secai.AgentBase

	mach *am.Machine
	app  *cview.Application
	cfg  *Config
	ctx  context.Context

	cells [states.Rows][states.Cols]*states.CellStatesDef
	table *cview.Table
	help  *cview.TextView
	// subtitle shows the autopilot model and avg move time in demos.
	subtitle *cview.TextView

	// statsMu guards moveCount and moveTotal.
	statsMu   sync.Mutex
	moveCount int
	moveTotal time.Duration

	// inputMu guards pendingArrow, pendingDir, and inputSeq.
	inputMu sync.Mutex
	// pendingArrow is the status glyph for the next manual move.
	pendingArrow string
	// pendingDir is the one-shot direction for the next game tick.
	pendingDir point
	// inputSeq invalidates older pending-move clears.
	inputSeq int
	// intN is replaceable for tests.
	intN func(int) int

	// tickCancel stops the turn loop on game over.
	tickCancel context.CancelFunc
	// attackMoves is the number of remaining moves Pac-Man can eat ghosts.
	attackMoves int
	// deathCell marks where Pac-Man was caught, rendered as X on game over.
	deathCell point
	// deathSet reports whether deathCell is valid.
	deathSet bool
	// headless disables the cview application for simulations.
	headless bool
	// drawPending coalesces cview redraws.
	drawPending atomic.Bool

	// ghostIDs maps a current cell prefix to a stable ghost ID (1-based).
	ghostIDs map[string]int
	// ghostDirs maps a stable ghost ID to its last movement direction.
	ghostDirs map[int]point
	// pacDir is Pac-Man's last successful move direction.
	pacDir point

	// prompts
	pNextMove         *sa.PromptNextMove
	pNextMoveS1       *sa.PromptNextMoveSystemOne
	pNextMoveS1Params shared.SystemOneParams[sa.ParamsNextMove]

	// model is an optional local inference model for NextMove.
	model *Model
	// autopilot is the CLI-selected autopilot backend.
	autopilot AutopilotMode
	// modelRng breaks model score ties.
	modelRng *mrand.Rand
}

var _ shared.AgentAPI = &Pacman{}

// New returns a custom instance of Pacman.
func New(ctx context.Context) *Pacman {
	return &Pacman{
		AgentBase: secai.NewAgent(ctx, ss.Names(), states.PacmanSchema),
		ctx:       ctx,
		intN:      rand.IntN,
		ghostIDs:  map[string]int{},
		ghostDirs: map[int]point{},
		modelRng:  mrand.New(mrand.NewSource(time.Now().UnixNano())),
	}
}

// NewPacman returns a preconfigured instance of Pacman.
func NewPacman(ctx context.Context, cfg *Config, mode AutopilotMode) (*Pacman, error) {
	p := New(ctx)
	p.autopilot = mode
	if err := p.Init(cfg); err != nil {
		return nil, err
	}

	return p, nil
}

// NewHeadless returns Pacman without the cview application, for simulations.
func NewHeadless(ctx context.Context, cfg *Config, mode AutopilotMode) (*Pacman, error) {
	p := New(ctx)
	p.headless = true
	p.autopilot = mode
	if err := p.Init(cfg); err != nil {
		return nil, err
	}

	return p, nil
}

func (p *Pacman) Init(cfg *Config) error {
	APrefix = cfg.Agent.ID
	p.cfg = cfg
	p.cells = states.Cells()

	// load the model before the machine starts, so StartState/turnLoop see it
	var err error
	switch p.autopilot {
	case AutopilotStatesAll:
		p.model, err = LoadModel(cfg.Pacman.ModelStatesAllDir)
	case AutopilotStatesSimple:
		p.model, err = LoadModel(cfg.Pacman.ModelStatesSimpleDir)
	}
	if err != nil {
		return fmt.Errorf("load model: %w", err)
	}

	// call super, this creates the state machine and binds handlers
	err = p.AgentBase.Init(p, &cfg.Config, amhelp.LogArgsMapper,
		states.PacmanGroups, states.PacmanStates, nil)
	if err != nil {
		return err
	}
	p.mach = p.Mach()
	if p.autopilot != AutopilotOff {
		// enable AI before the first board draw; NextMove starts when Ready
		p.mach.Add1(ss.AIPacman, nil)
	}

	// prompts + schema godoc
	var godoc map[string]string
	if len(schemaGodoc) > 0 {
		if err := json.Unmarshal(schemaGodoc, &godoc); err != nil {
			p.LogErr("unmarshal schema godoc", err)
		}
	}
	p.pNextMove = sa.NewPromptNextMove(p, states.Rows, states.Cols)
	p.pNextMove.SetGodoc(godoc)
	p.pNextMoveS1 = sa.NewPromptNextMoveSys1(p, states.Rows, states.Cols)
	p.pNextMoveS1.SetGodoc(godoc)

	p.LogDebug("pacman ticks", "tick", cfg.Pacman.Tick,
		"tickModel", cfg.Pacman.TickModel, "autopilot", p.autopilot,
		"model", p.model != nil)

	// the board must be ready before cview's StartState renders it
	p.addLevel()
	p.initLocations()

	if p.headless {
		return nil
	}

	app, err := cview.NewApplicationWithMach(p.mach)
	if err != nil {
		p.mach.Dispose()
		return err
	}
	p.app = app

	return nil
}

// Start runs the TUI until the user quits.
func (p *Pacman) Start() am.Result {
	res := p.AgentBase.Start()
	select {
	case <-p.mach.WhenDisposed():
	case <-p.mach.WhenNot1(ss.Start, nil):
	}
	p.mach.Dispose()

	return res
}

func (p *Pacman) Splash() string {
	cfg := p.cfg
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

func (p *Pacman) Msgs() []*shared.Msg {
	return nil
}

func (p *Pacman) MachSchema() (am.Schema, am.S) {
	return p.Mach().Schema(), p.Mach().StateNames()
}

func (p *Pacman) Actions() []shared.ActionInfo {
	return nil
}

func (p *Pacman) Stories() []shared.StoryInfo {
	return nil
}

func (p *Pacman) Story(string) *shared.Story {
	return nil
}

func (p *Pacman) DBAgent() *sql.DB {
	return p.DbConn
}

func (p *Pacman) MachMem() *am.Machine {
	return nil
}

func (p *Pacman) OrientingMoves() map[string]string {
	return nil
}

func (p *Pacman) HistoryStates() am.S {
	return am.S{ss.EventMove, ss.PacmanMove, ss.GhostTick, ss.PacmanAttack,
		ss.GameOver, ss.GameWon, ss.NextMove, ss.AIPacman}
}
