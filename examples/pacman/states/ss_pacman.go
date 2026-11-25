package states

import (
	am "github.com/pancsta/asyncmachine-go/pkg/machine"
	. "github.com/pancsta/asyncmachine-go/pkg/states/global"
	sscview "github.com/pancsta/cview/states"

	ssbase "github.com/pancsta/secai/states"
)

// ///// ///// /////

// ///// GAME

// ///// ///// /////

const (
	Rows = 7
	Cols = 20
)

// CellStatesDef contains all the states of a single maze cell.
type CellStatesDef struct {
	*am.StatesBaseNested

	Ghost  string
	Reward string
	Power  string
	Wall   string
	Space  string
	Pacman string
}

// CellSchema represents all relations and properties of CellStates.
var CellSchema = am.Schema{
	ssC.Ghost:  {Require: S{ssC.Space}, Remove: S{ssC.Pacman}},
	ssC.Reward: {Require: S{ssC.Space}, Remove: S{ssC.Power}},
	ssC.Power:  {Require: S{ssC.Space}, Remove: S{ssC.Reward}},
	ssC.Wall:   {Remove: S{ssC.Space, ssC.Reward, ssC.Power, ssC.Pacman, ssC.Ghost}},
	ssC.Space:  {Remove: S{ssC.Wall}},
	ssC.Pacman: {Require: S{ssC.Space}, Remove: S{ssC.Reward, ssC.Power}},
}

// RowStatesDef contains all the states of a single maze row.
type RowStatesDef struct {
	*am.StatesBaseNested

	Col1  *CellStatesDef
	Col2  *CellStatesDef
	Col3  *CellStatesDef
	Col4  *CellStatesDef
	Col5  *CellStatesDef
	Col6  *CellStatesDef
	Col7  *CellStatesDef
	Col8  *CellStatesDef
	Col9  *CellStatesDef
	Col10 *CellStatesDef
	Col11 *CellStatesDef
	Col12 *CellStatesDef
	Col13 *CellStatesDef
	Col14 *CellStatesDef
	Col15 *CellStatesDef
	Col16 *CellStatesDef
	Col17 *CellStatesDef
	Col18 *CellStatesDef
	Col19 *CellStatesDef
	Col20 *CellStatesDef
}

// RowSchema represents all relations and properties of RowStates.
var RowSchema = am.Schema{}.Merge(
	ssR.Col1.Nest(CellSchema, ssC.Names()),
	ssR.Col2.Nest(CellSchema, ssC.Names()),
	ssR.Col3.Nest(CellSchema, ssC.Names()),
	ssR.Col4.Nest(CellSchema, ssC.Names()),
	ssR.Col5.Nest(CellSchema, ssC.Names()),
	ssR.Col6.Nest(CellSchema, ssC.Names()),
	ssR.Col7.Nest(CellSchema, ssC.Names()),
	ssR.Col8.Nest(CellSchema, ssC.Names()),
	ssR.Col9.Nest(CellSchema, ssC.Names()),
	ssR.Col10.Nest(CellSchema, ssC.Names()),
	ssR.Col11.Nest(CellSchema, ssC.Names()),
	ssR.Col12.Nest(CellSchema, ssC.Names()),
	ssR.Col13.Nest(CellSchema, ssC.Names()),
	ssR.Col14.Nest(CellSchema, ssC.Names()),
	ssR.Col15.Nest(CellSchema, ssC.Names()),
	ssR.Col16.Nest(CellSchema, ssC.Names()),
	ssR.Col17.Nest(CellSchema, ssC.Names()),
	ssR.Col18.Nest(CellSchema, ssC.Names()),
	ssR.Col19.Nest(CellSchema, ssC.Names()),
	ssR.Col20.Nest(CellSchema, ssC.Names()),
)

type LocationStatesDef struct {
	*am.StatesBaseNested

	Center       string
	TopLeft      string
	TopCenter    string
	TopRight     string
	Right        string
	BottomRight  string
	BottomCenter string
	BottomLeft   string
	Left         string

	// TODO Unknown
}

var LocationSchema = am.Schema{
	ssL.Center:       {Remove: ssL.Names()},
	ssL.TopLeft:      {Remove: ssL.Names()},
	ssL.TopCenter:    {Remove: ssL.Names()},
	ssL.TopRight:     {Remove: ssL.Names()},
	ssL.Right:        {Remove: ssL.Names()},
	ssL.BottomRight:  {Remove: ssL.Names()},
	ssL.BottomCenter: {Remove: ssL.Names()},
	ssL.BottomLeft:   {Remove: ssL.Names()},
	ssL.Left:         {Remove: ssL.Names()},
}

type DirectionsStatesDef struct {
	*am.StatesBaseNested

	Up     string
	Right  string
	Bottom string
	Left   string
}

var DirectionsSchema = am.Schema{
	ssD.Up:     {},
	ssD.Left:   {},
	ssD.Right:  {},
	ssD.Bottom: {},
}

// TODO not useful?
// var DirectionsMutexSchema = am.Schema{
// 	ssD.Up:     {Remove: ssD.Names()},
// 	ssD.Left:   {Remove: ssD.Names()},
// 	ssD.Right:  {Remove: ssD.Names()},
// 	ssD.Bottom: {Remove: ssD.Names()},
// }

// LocationDirectionStatesDef are the last-move directions of a location group.
type LocationDirectionStatesDef struct {
	*am.StatesBaseNested

	DirUp     string
	DirRight  string
	DirBottom string
	DirLeft   string
}

var LocationDirectionSchema = am.Schema{
	ssLD.DirUp:     {Remove: ssLD.Names()},
	ssLD.DirRight:  {Remove: ssLD.Names()},
	ssLD.DirBottom: {Remove: ssLD.Names()},
	ssLD.DirLeft:   {Remove: ssLD.Names()},
}

// LocationMovesStatesDef is needed for am.NewStates
type LocationMovesStatesDef struct {
	*am.StatesBaseNested

	*LocationStatesDef
	*LocationDirectionStatesDef
}

// PacmanStatesDef contains all the states of the Pac-Man state machine.
type PacmanStatesDef struct {
	*am.StatesBase

	// maze

	Row1 *RowStatesDef
	Row2 *RowStatesDef
	Row3 *RowStatesDef
	Row4 *RowStatesDef
	Row5 *RowStatesDef
	Row6 *RowStatesDef
	Row7 *RowStatesDef

	// flow

	// PacmanMove moves Pac-Man by the passed direction.
	PacmanMove string
	// EventMove moves Pac-Man and the ghosts and recomputes all derived states.
	EventMove string
	// GhostTick moves the ghosts by one step.
	GhostTick string
	// PacmanAttack lets Pac-Man eat ghosts after a power pellet.
	PacmanAttack string
	// Refresh refreshes the cview table.
	Refresh string
	// GameOver stops the game.
	GameOver string
	// GameWon stops the game after all rewards are eaten.
	GameWon string
	// TODO add GhostEaten

	// ghost proximity

	// a ghost is two fields away from Pac-Man, assuming Pac-Man stays put
	Ghost2FieldsAway string
	// CollisionAhead is set when Pac-Man and a ghost, both continuing in their
	// last move directions, would collide within two moves.
	CollisionAhead string
	// Ghost is the direction of the nearest ghost.
	Ghost     *DirectionsStatesDef
	LocPacman *LocationStatesDef
	LocGhost1 *LocationMovesStatesDef
	LocGhost2 *LocationMovesStatesDef

	// TODO add RightPossible, LeftPossible, TopPossible, BottomPossible

	// possible moves

	// Possible is the direction of a legal move.
	Possible *DirectionsStatesDef
	// Pellet is the direction of an adjacent power pellet.
	Pellet *DirectionsStatesDef
	// Reward is the direction of an adjacent reward.
	Reward *DirectionsStatesDef

	// ai

	// AIPacman enables AI autopilot for Pac-Man.
	AIPacman string
	// NextMove asks the LLM for Pac-Man's next move.
	// TODO rename to PacmanMove
	NextMove string

	// inherit from AgentBase (includes Basic, Disposed, StateSource)
	*ssbase.AgentBaseStatesDef

	// inherit from cview application states
	*sscview.CviewStatesDef
}

// PacmanGroupsDef contains all the state groups of the Pac-Man state machine.
type PacmanGroupsDef struct {
	// Flow is the game flow.
	Flow S
	// MovesPossible are the legal one-step directions.
	MovesPossible S
	// ModelSimple are the states used by the states-simple model.
	ModelSimple S
}

// PacmanSchema represents all relations and properties of PacmanStates.
var PacmanSchema = Schema{}.Merge(
	// inherited
	ssbase.AgentSchema,
	sscview.CviewSchema,
	// nested
	ssP.Row1.Nest(RowSchema, ssR.Names()),
	ssP.Row2.Nest(RowSchema, ssR.Names()),
	ssP.Row3.Nest(RowSchema, ssR.Names()),
	ssP.Row4.Nest(RowSchema, ssR.Names()),
	ssP.Row5.Nest(RowSchema, ssR.Names()),
	ssP.Row6.Nest(RowSchema, ssR.Names()),
	ssP.Row7.Nest(RowSchema, ssR.Names()),
	ssP.LocPacman.Nest(LocationSchema, ssL.Names()),
	ssP.LocGhost1.Nest(
		LocationSchema.Merge(LocationDirectionSchema),
		ssL.Names().Add(ssLD.Names())),
	ssP.LocGhost2.Nest(
		LocationSchema.Merge(LocationDirectionSchema),
		ssL.Names().Add(ssLD.Names())),
	ssP.Ghost.Nest(DirectionsSchema, ssD.Names()),
	ssP.Possible.Nest(DirectionsSchema, ssD.Names()),
	ssP.Pellet.Nest(DirectionsSchema, ssD.Names()),
	ssP.Reward.Nest(DirectionsSchema, ssD.Names()),
	// self
	am.Schema{
		ssP.PacmanMove: {},
		ssP.EventMove:  {Multi: true},
		ssP.GhostTick:  {},
		ssP.Refresh:    {Multi: true},
		ssP.GameOver: {
			Remove: S{ssP.PacmanMove, ssP.GhostTick, ssP.NextMove,
				ssP.AIPacman, ssP.PacmanAttack, ssP.GameWon, ssP.CollisionAhead,
				ssP.Ghost2FieldsAway}.Add(ssP.Ghost.Names(),
				ssP.Possible.Names(), ssP.Pellet.Names(), ssP.Reward.Names()),
		},
		ssP.GameWon: {
			Remove: S{ssP.PacmanMove, ssP.GhostTick, ssP.NextMove,
				ssP.AIPacman, ssP.PacmanAttack, ssP.GameOver, ssP.CollisionAhead,
				ssP.Ghost2FieldsAway}.Add(ssP.Ghost.Names(),
				ssP.Possible.Names(), ssP.Pellet.Names(), ssP.Reward.Names()),
		},
		ssP.PacmanAttack:     {},
		ssP.Ghost2FieldsAway: {},
		ssP.CollisionAhead:   {},
		// disable the inherited auto state; without UIMode it retries
		// forever and starves the game loop
		ssP.WebSSHReady: {},
		ssP.NextMove:    {Tags: S{ssbase.TagPrompt}},
		ssP.AIPacman:    {},

		// ready once started and the base DB is ready; no AI bootstrap
		ssP.Ready: {
			Auto:    true,
			Require: S{ssP.Start, ssP.BaseDBReady},
		},
		// disable the inherited AI config validation
		ssP.ConfigValidating: {},
	})

// EXPORTS AND GROUPS

// NonGameStates returns inherited agent and UI state names, which are not part
// of the game observation.
func NonGameStates() S {
	var out S
	for name := range ssbase.AgentSchema {
		out = append(out, name)
	}
	for name := range sscview.CviewSchema {
		out = append(out, name)
	}

	return out
}

var (
	ssP  = am.NewStates(PacmanStatesDef{})
	ssR  = am.NewStates(RowStatesDef{})
	ssC  = am.NewStates(CellStatesDef{})
	ssL  = am.NewStates(LocationStatesDef{})
	ssLD = am.NewStates(LocationDirectionStatesDef{})
	ssD  = am.NewStates(DirectionsStatesDef{})

	sgP = am.NewStateGroups(PacmanGroupsDef{
		Flow:          S{ssP.EventMove, ssP.PacmanMove, ssP.GhostTick, ssP.Refresh, ssP.GameOver, ssP.GameWon},
		MovesPossible: ssP.Possible.Names(),
		ModelSimple: S{ssP.Ghost2FieldsAway, ssP.CollisionAhead,
			ssP.PacmanAttack, ssP.GameWon, ssP.GameOver}.Add(
			ssP.Possible.Names(),
			ssP.Ghost.Names(),
			ssP.Pellet.Names(),
			ssP.Reward.Names(),
			ssP.LocPacman.Names(),
			ssP.LocGhost1.Names(),
			ssP.LocGhost2.Names(),
		),
	}, ssbase.AgentBaseGroups)

	// PacmanStates contains all the states for the Pac-Man machine.
	PacmanStates = ssP
	// DirectionsStates contains the nested direction states.
	DirectionsStates = ssD
	// LocationDirectionStates contains the nested ghost move direction states.
	LocationDirectionStates = ssLD
	// PacmanGroups contains all the state groups for the Pac-Man machine.
	PacmanGroups = sgP
)

// Cells returns the nested cell states in row-major order. TODO dynamic loop
func Cells() [Rows][Cols]*CellStatesDef {
	return [Rows][Cols]*CellStatesDef{
		{
			ssP.Row1.Col1, ssP.Row1.Col2, ssP.Row1.Col3, ssP.Row1.Col4,
			ssP.Row1.Col5, ssP.Row1.Col6, ssP.Row1.Col7, ssP.Row1.Col8,
			ssP.Row1.Col9, ssP.Row1.Col10, ssP.Row1.Col11, ssP.Row1.Col12,
			ssP.Row1.Col13, ssP.Row1.Col14, ssP.Row1.Col15, ssP.Row1.Col16,
			ssP.Row1.Col17, ssP.Row1.Col18, ssP.Row1.Col19, ssP.Row1.Col20,
		},
		{
			ssP.Row2.Col1, ssP.Row2.Col2, ssP.Row2.Col3, ssP.Row2.Col4,
			ssP.Row2.Col5, ssP.Row2.Col6, ssP.Row2.Col7, ssP.Row2.Col8,
			ssP.Row2.Col9, ssP.Row2.Col10, ssP.Row2.Col11, ssP.Row2.Col12,
			ssP.Row2.Col13, ssP.Row2.Col14, ssP.Row2.Col15, ssP.Row2.Col16,
			ssP.Row2.Col17, ssP.Row2.Col18, ssP.Row2.Col19, ssP.Row2.Col20,
		},
		{
			ssP.Row3.Col1, ssP.Row3.Col2, ssP.Row3.Col3, ssP.Row3.Col4,
			ssP.Row3.Col5, ssP.Row3.Col6, ssP.Row3.Col7, ssP.Row3.Col8,
			ssP.Row3.Col9, ssP.Row3.Col10, ssP.Row3.Col11, ssP.Row3.Col12,
			ssP.Row3.Col13, ssP.Row3.Col14, ssP.Row3.Col15, ssP.Row3.Col16,
			ssP.Row3.Col17, ssP.Row3.Col18, ssP.Row3.Col19, ssP.Row3.Col20,
		},
		{
			ssP.Row4.Col1, ssP.Row4.Col2, ssP.Row4.Col3, ssP.Row4.Col4,
			ssP.Row4.Col5, ssP.Row4.Col6, ssP.Row4.Col7, ssP.Row4.Col8,
			ssP.Row4.Col9, ssP.Row4.Col10, ssP.Row4.Col11, ssP.Row4.Col12,
			ssP.Row4.Col13, ssP.Row4.Col14, ssP.Row4.Col15, ssP.Row4.Col16,
			ssP.Row4.Col17, ssP.Row4.Col18, ssP.Row4.Col19, ssP.Row4.Col20,
		},
		{
			ssP.Row5.Col1, ssP.Row5.Col2, ssP.Row5.Col3, ssP.Row5.Col4,
			ssP.Row5.Col5, ssP.Row5.Col6, ssP.Row5.Col7, ssP.Row5.Col8,
			ssP.Row5.Col9, ssP.Row5.Col10, ssP.Row5.Col11, ssP.Row5.Col12,
			ssP.Row5.Col13, ssP.Row5.Col14, ssP.Row5.Col15, ssP.Row5.Col16,
			ssP.Row5.Col17, ssP.Row5.Col18, ssP.Row5.Col19, ssP.Row5.Col20,
		},
		{
			ssP.Row6.Col1, ssP.Row6.Col2, ssP.Row6.Col3, ssP.Row6.Col4,
			ssP.Row6.Col5, ssP.Row6.Col6, ssP.Row6.Col7, ssP.Row6.Col8,
			ssP.Row6.Col9, ssP.Row6.Col10, ssP.Row6.Col11, ssP.Row6.Col12,
			ssP.Row6.Col13, ssP.Row6.Col14, ssP.Row6.Col15, ssP.Row6.Col16,
			ssP.Row6.Col17, ssP.Row6.Col18, ssP.Row6.Col19, ssP.Row6.Col20,
		},
		{
			ssP.Row7.Col1, ssP.Row7.Col2, ssP.Row7.Col3, ssP.Row7.Col4,
			ssP.Row7.Col5, ssP.Row7.Col6, ssP.Row7.Col7, ssP.Row7.Col8,
			ssP.Row7.Col9, ssP.Row7.Col10, ssP.Row7.Col11, ssP.Row7.Col12,
			ssP.Row7.Col13, ssP.Row7.Col14, ssP.Row7.Col15, ssP.Row7.Col16,
			ssP.Row7.Col17, ssP.Row7.Col18, ssP.Row7.Col19, ssP.Row7.Col20,
		},
	}
}
