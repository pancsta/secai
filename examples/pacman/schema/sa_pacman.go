// Package schema contains the prompts of the Pac-Man agent.
package schema

import (
	"fmt"

	"github.com/pancsta/secai/examples/pacman/states"
	"github.com/pancsta/secai/shared"
)

var ss = states.PacmanStates

// ///// ///// /////

// ///// PROMPTS

// ///// ///// /////

// Comments are automatically converted to a jsonschema_description tag.

// NEXT MOVE

const (
	nextMoveConditionsTpl = `
		- You're Pac-Man in a maze.
		- The board is %d rows by %d columns.
		- Coordinates are 0-based [row, col].
		- board.wall, board.ghost, board.pacman, board.reward, and board.power
			list cell coordinates by kind; unlisted cells are empty.
		- board.ghost_dirs lists each ghost's [row, col] and its last move
			direction (up, down, left, right, or empty when unknown).
		- attack is true while Pac-Man can eat ghosts.
		- Move legend: L left; R right; U up; D down
	`
	nextMoveSteps = `
		1. Pick a legal move for Pac-Man.
		2. Do not move into walls.
		3. If attack is true, chase ghosts; otherwise stay away from them.
		4. Use ghost_dirs to predict where ghosts move and avoid collisions.
		5. Prefer rewards and power pellets.
	`
	nextMoveResult = `
		Return exactly one move: up, down, left, or right.
	`
)

// nextMoveConditions returns the prompt conditions for a board of the given
// dimensions.
func nextMoveConditions(rows, cols int) string {
	return fmt.Sprintf(nextMoveConditionsTpl, rows, cols)
}

type PromptNextMove = shared.Prompt[ParamsNextMove, ResultNextMove]

func NewPromptNextMove(agent shared.AgentBaseAPI, rows, cols int) *PromptNextMove {
	p := shared.NewPrompt[ParamsNextMove, ResultNextMove](
		agent, ss.NextMove, nextMoveConditions(rows, cols), nextMoveSteps, nextMoveResult)

	// last 2 moves
	p.HistoryMsgLen = 4
	return p
}

type ResultNextMove struct {
	// The chosen move: up, down, left, or right.
	Move string `jsonschema:"enum=up,enum=down,enum=left,enum=right,required"`
}

// PromptNextMoveSystemOne asks the System One decision API for the next move.
// The current ParamsNextMove are sent as the request state body.
type PromptNextMoveSystemOne = shared.PromptSystemOne[ParamsNextMove]

func NewPromptNextMoveSys1(agent shared.AgentBaseAPI, rows, cols int) *PromptNextMoveSystemOne {
	return shared.NewPromptSystemOne[ParamsNextMove](
		agent, ss.NextMove, nextMoveConditions(rows, cols), nextMoveSteps, "")
}

// NextMovesQuestion is the base name of the System One choice questions.
const NextMovesQuestion = "next_moves"

const nextMovesInstructionsTpl = "Pick the best move for Pac-Man (%d options). " +
	"Avoid walls and ghosts unless attacking; collect rewards and power pellets."

// NextMovesInstructions returns the System One choice instructions for the
// given number of options.
func NextMovesInstructions(count int) string {
	return fmt.Sprintf(nextMovesInstructionsTpl, count)
}

// Board is the maze state grouped by cell kind. Coordinates are 0-based
// [row, col] pairs within a Rows x Cols board.
type Board struct {
	// Rows is the number of board rows.
	Rows int `jsonschema:"required"`
	// Cols is the number of board columns.
	Cols int `jsonschema:"required"`
	// Wall lists wall coordinates.
	Wall [][2]int `jsonschema:"required"`
	// Ghost lists ghost coordinates.
	Ghost [][2]int `jsonschema:"required"`
	// GhostDirs lists each ghost's position and last move direction, aligned
	// with Ghost.
	GhostDirs []GhostDir `jsonschema:"required"`
	// Pacman lists Pac-Man's coordinates.
	Pacman [][2]int `jsonschema:"required"`
	// Reward lists reward coordinates.
	Reward [][2]int `jsonschema:"required"`
	// Power lists power pellet coordinates.
	Power [][2]int `jsonschema:"required"`
}

// GhostDir is a ghost's position and last move direction.
type GhostDir struct {
	// Pos is the ghost's 0-based [row, col] position.
	Pos [2]int `jsonschema:"required"`
	// Dir is the last move direction: up, down, left, right, or empty when
	// unknown.
	Dir string `jsonschema:"required"`
}

// NewBoard creates an empty board with the given dimensions.
func NewBoard(rows, cols int) Board {
	return Board{
		Rows:      rows,
		Cols:      cols,
		Wall:      make([][2]int, 0, rows*cols),
		Ghost:     make([][2]int, 0),
		GhostDirs: make([]GhostDir, 0),
		Pacman:    make([][2]int, 0, 1),
		Reward:    make([][2]int, 0, rows*cols),
		Power:     make([][2]int, 0),
	}
}

type ParamsNextMove struct {
	// Board groups the current cell coordinates by kind. Coordinates are
	// 0-based [row, col]; cells not listed are empty.
	Board Board `jsonschema:"-"`
	// Attack is true while Pac-Man can eat ghosts after a power pellet.
	Attack bool `jsonschema:"required"`
}
