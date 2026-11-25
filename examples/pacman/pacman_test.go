package pacman

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	amhelp "github.com/pancsta/asyncmachine-go/pkg/helpers"
	am "github.com/pancsta/asyncmachine-go/pkg/machine"
	ssApp "github.com/pancsta/cview/states"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sa "github.com/pancsta/secai/examples/pacman/schema"
	"github.com/pancsta/secai/examples/pacman/states"
	"github.com/pancsta/secai/shared"
	ssbase "github.com/pancsta/secai/states"
)

// ///// ///// /////

// ///// INFERENCE

// ///// ///// /////

func TestFeatureNames(t *testing.T) {
	features := FeatureNames(states.PacmanStates.Names())
	assert.Len(t, features, 896)

	for _, state := range []string{
		ss.LocPacman.Center,
		ss.LocGhost1.TopLeft,
		ss.LocGhost1.DirRight,
		ss.LocGhost2.BottomRight,
		ss.LocGhost2.DirBottom,
		ss.Row1.Col5.Ghost,
		ss.Row1.Col5.Pacman,
		ss.Row1.Col5.Reward,
		ss.Row1.Col5.Power,
		ss.Row1.Col5.Wall,
		ss.Row1.Col5.Space,
		ss.Ghost.Left,
		ss.Possible.Up,
		ss.Pellet.Up,
		ss.Reward.Left,
		ss.Ghost2FieldsAway,
		ss.CollisionAhead,
		ss.PacmanAttack,
		ss.GameOver,
		ss.GameWon,
	} {
		assert.Contains(t, features, state)
	}
	assert.False(t, slices.Contains(features, "LocGhost2Exception"))
	assert.False(t, slices.Contains(features, "LocPacmanException"))
	assert.False(t, slices.Contains(features, ss.AIPacman))
	assert.False(t, slices.Contains(features, ss.NextMove))
	assert.False(t, slices.Contains(features, ss.PacmanMove))
	assert.False(t, slices.Contains(features, ss.EventMove))
	assert.False(t, slices.Contains(features, ss.GhostTick))
	assert.False(t, slices.Contains(features, ss.Refresh))
	assert.False(t, slices.Contains(features, ss.Start))
	assert.False(t, slices.Contains(features, ss.CviewRunning))
}

func TestDatasetRoundtrip(t *testing.T) {
	ds := &Dataset{
		States: states.PacmanStates.Names(),
		Games: []GameRecord{{
			ID:     "test-1",
			Policy: PolicyGreedy,
			Seed:   1,
			Metrics: GameMetrics{
				Moves:   1,
				Rewards: 1,
				Powers:  2,
				Ghosts:  3,
				Result:  ResultWin,
			},
			Moves: []MoveRecord{{
				Move:    "L",
				Active:  []int{1, 5, 10},
				Legal:   []string{"L", "R"},
				Rewards: 1,
			}},
		}},
	}

	for _, name := range []string{"data.jsonl", "data.jsonl.gz"} {
		path := filepath.Join(t.TempDir(), name)
		require.NoError(t, WriteDataset(path, ds))
		got, err := ReadDataset(path)
		require.NoError(t, err)
		assert.Equal(t, ds.States, got.States)
		assert.Equal(t, ds.Games, got.Games)
	}
}

func TestSummarize(t *testing.T) {
	games := []GameRecord{
		{Metrics: GameMetrics{Result: ResultWin, Moves: 10, Rewards: 2}},
		{Metrics: GameMetrics{Result: ResultLoss, Moves: 5, Rewards: 1, Ghosts: 1}},
		{Metrics: GameMetrics{Result: ResultTimeout, Moves: 3}},
	}
	got := Summarize(games)
	assert.Equal(t, 3, got.Games)
	assert.Equal(t, 1, got.Wins)
	assert.Equal(t, 1, got.Losses)
	assert.Equal(t, 1, got.Timeouts)
	assert.Equal(t, 18, got.Moves)
	assert.Equal(t, 3, got.Rewards)
	assert.Equal(t, 1, got.Ghosts)
	assert.InDelta(t, 1.0/3.0, got.WinRate, 1e-9)
}

func TestPossibleMoves(t *testing.T) {
	p := newTestPacman(t)

	assert.True(t, p.mach.Is1(ss.Possible.Left))
	assert.True(t, p.mach.Is1(ss.Possible.Right))
	assert.False(t, p.mach.Is1(ss.Possible.Up))
	assert.False(t, p.mach.Is1(ss.Possible.Bottom))

	p.move(-1, 0)
	p.wait(t)
	assert.True(t, p.mach.Is1(ss.Possible.Left))
	assert.True(t, p.mach.Is1(ss.Possible.Right))
	assert.False(t, p.mach.Is1(ss.Possible.Up))
	assert.False(t, p.mach.Is1(ss.Possible.Bottom))
}

func TestPelletRewardDirections(t *testing.T) {
	p := newTestPacman(t)

	assert.True(t, p.mach.Is1(ss.Reward.Left))
	assert.True(t, p.mach.Is1(ss.Reward.Right))
	assert.False(t, p.mach.Is1(ss.Pellet.Left))
	assert.False(t, p.mach.Is1(ss.Pellet.Right))

	p.setPacman(t, 3, 4)
	p.mach.Add1(ss.EventMove, am.Pass(&AMove{Recalc: true}))
	p.wait(t)

	assert.True(t, p.mach.Is1(ss.Pellet.Left))
	assert.False(t, p.mach.Is1(ss.Pellet.Right))
	assert.False(t, p.mach.Is1(ss.Reward.Left))
	assert.False(t, p.mach.Is1(ss.Reward.Right))
}

func TestModelSimpleGroup(t *testing.T) {
	features := states.PacmanGroups.ModelSimple
	assert.Len(t, features, 56)

	for _, state := range []string{
		ss.Possible.Right,
		ss.Possible.Left,
		ss.Possible.Up,
		ss.Possible.Bottom,
		ss.Ghost.Left,
		ss.Ghost2FieldsAway,
		ss.CollisionAhead,
		ss.Pellet.Up,
		ss.Reward.Left,
		ss.LocPacman.Center,
		ss.LocGhost1.TopLeft,
		ss.LocGhost1.DirRight,
		ss.LocGhost2.DirBottom,
		ss.PacmanAttack,
		ss.GameWon,
		ss.GameOver,
	} {
		assert.Contains(t, features, state)
	}
	for _, state := range []string{
		ss.Row1.Col5.Ghost,
		ss.Row1.Col5.Reward,
		ss.Row6.Col9.Pacman,
		"LocGhost2Exception",
	} {
		assert.NotContains(t, features, state)
	}
}

// ///// ///// /////

// ///// PACMAN

// ///// ///// /////

func newTestPacman(t testing.TB) *Pacman {
	t.Helper()

	cfg := ConfigDefault()
	ctx := context.Background()
	p := New(ctx)
	p.cfg = &cfg
	APrefix = cfg.Agent.ID
	p.cells = states.Cells()

	// game-only machine, without the AgentBase IO/AI init
	mach, err := am.NewCommon(ctx, cfg.Agent.ID, states.PacmanSchema,
		states.PacmanStates.Names(), p, nil, nil)
	require.NoError(t, err)
	p.mach = mach
	mach.SetGroups(states.PacmanGroups, states.PacmanStates)
	mach.SemLogger().SetArgsMapper(amhelp.LogArgsMapper)
	res := p.addLevel()

	// the cview app isn't running in tests
	p.app = nil
	<-p.mach.WhenQueue(res)
	p.initLocations()
	t.Cleanup(p.mach.Dispose)

	return p
}

func (p *Pacman) wait(t *testing.T) {
	t.Helper()
	// full turn: move handlers queue relation, EventMove, and proximity states
	<-p.mach.WhenQueueEnds()
}

func (p *Pacman) move(dx, dy int) {
	p.mach.Add1(ss.PacmanMove, am.Pass(&ADir{DX: dx, DY: dy}))
}

func (p *Pacman) setPacman(t *testing.T, r, c int) {
	t.Helper()
	if or, oc, ok := p.pacmanCell(); ok {
		p.mach.Remove1(p.cells[or][oc].Pacman, nil)
	}
	p.mach.Add1(p.cells[r][c].Pacman, nil)
	p.wait(t)
}

func (p *Pacman) setGhost(t *testing.T, fromR, fromC, r, c int) {
	t.Helper()
	from := p.cells[fromR][fromC]
	to := p.cells[r][c]
	id := p.ghostIDs[from.Prefix()]
	p.mach.Remove1(from.Ghost, nil)
	p.mach.Add1(to.Ghost, nil)
	p.wait(t)
	delete(p.ghostIDs, from.Prefix())
	p.ghostIDs[to.Prefix()] = id
}

func countActive(mach *am.Machine, states ...string) int {
	n := 0
	for _, state := range states {
		if mach.Is1(state) {
			n++
		}
	}
	return n
}

func countPacman(p *Pacman) int {
	n := 0
	for _, row := range p.cells {
		for _, cell := range row {
			if p.mach.Is1(cell.Pacman) {
				n++
			}
		}
	}
	return n
}

func countGhosts(p *Pacman) int {
	n := 0
	for _, row := range p.cells {
		for _, cell := range row {
			if p.mach.Is1(cell.Ghost) {
				n++
			}
		}
	}
	return n
}

func ghostOccupied(p *Pacman) map[point]bool {
	occupied := map[point]bool{}
	for _, g := range p.ghostCells() {
		occupied[point{x: g.c, y: g.r}] = true
	}

	return occupied
}

func TestSchema(t *testing.T) {
	assert.Equal(t, "Row1Col5Ghost", ss.Row1.Col5.Ghost)
	assert.Equal(t, "Row1Col5Reward", ss.Row1.Col5.Reward)
	assert.Equal(t, "Row1Col5Power", ss.Row1.Col5.Power)
	assert.Equal(t, "Row1Col5Wall", ss.Row1.Col5.Wall)
	assert.Equal(t, "Row1Col5Space", ss.Row1.Col5.Space)
	assert.Equal(t, "Row1Col5Pacman", ss.Row1.Col5.Pacman)

	require.Contains(t, states.PacmanSchema, "Row1Col5Ghost")
	require.Contains(t, states.PacmanSchema, "Row7Col20Pacman")
	require.NoError(t, amhelp.Implements(states.PacmanStates.Names(),
		states.PacmanSchema.Names()))
	require.NoError(t, amhelp.Implements(states.PacmanStates.Names(),
		ssApp.AppStates.Names()))
	require.NoError(t, amhelp.Implements(states.PacmanStates.Names(),
		ssbase.AgentBaseStates.Names()))

	// prompt state + Ready override
	assert.Contains(t, states.PacmanSchema[ss.NextMove].Tags, ssbase.TagPrompt)
	assert.True(t, states.PacmanSchema[ss.Ready].Auto)
	assert.Contains(t, states.PacmanSchema[ss.Ready].Require, ss.Start)
	assert.Contains(t, states.PacmanSchema[ss.Ready].Require, ss.BaseDBReady)

	// inherited AI config validation is disabled
	cfgValidating := states.PacmanSchema[ss.ConfigValidating]
	assert.False(t, cfgValidating.Auto)
	assert.Empty(t, cfgValidating.Require)

	// the inherited ssh auto state would retry forever without UIMode
	webSSH := states.PacmanSchema[ss.WebSSHReady]
	assert.False(t, webSSH.Auto)
	assert.Empty(t, webSSH.Require)

	// one Multi state moves Pac-Man and the ghosts
	assert.True(t, states.PacmanSchema[ss.EventMove].Multi)
}

func TestParseAutopilot(t *testing.T) {
	tests := []struct {
		in   string
		want AutopilotMode
		err  bool
	}{
		{"", AutopilotOff, false},
		{"llm", AutopilotLLM, false},
		{"sys1", AutopilotSys1, false},
		{"states-all", AutopilotStatesAll, false},
		{"states-simple", AutopilotStatesSimple, false},
		{"model", "", true},
		{"LLM", "", true},
	}
	for _, tt := range tests {
		got, err := ParseAutopilot(tt.in)
		assert.Equal(t, tt.err, err != nil, tt.in)
		assert.Equal(t, tt.want, got, tt.in)
	}
}

func TestNextMoveNoPrompt(t *testing.T) {
	p := newTestPacman(t)
	p.mach.Add1(ss.NextMove, nil)
	p.wait(t)
	assert.False(t, p.mach.Is1(ss.NextMove))
}

func TestNextMoveModel(t *testing.T) {
	const dir = "testdata/inference/states-all"
	if _, err := os.Stat(dir); err != nil {
		t.Skip("model assets missing, run task fetch-models")
	}
	p := newTestPacman(t)
	model, err := LoadModel(dir)
	require.NoError(t, err)
	p.model = model

	move, err := p.nextMove(nil, sa.ParamsNextMove{})
	require.NoError(t, err)
	assert.Contains(t, []string{"up", "down", "left", "right"}, move)
}

func TestPromptNextMove(t *testing.T) {
	p := sa.NewPromptNextMove(nil, states.Rows, states.Cols)
	assert.Equal(t, ss.NextMove, p.State)
	assert.Equal(t, 4, p.HistoryMsgLen) // last 2 moves
	assert.Contains(t, p.Conditions, fmt.Sprintf("%d rows by %d columns", states.Rows, states.Cols))
	assert.Contains(t, p.Conditions, "[row, col]")
	assert.Contains(t, p.Conditions, "ghost_dirs")

	p.SetGodoc(map[string]string{"k": "v"})
	assert.Equal(t, "v", p.Godoc["k"])

	field, ok := reflect.TypeOf(sa.ResultNextMove{}).FieldByName("Move")
	require.True(t, ok)
	tag := field.Tag.Get("jsonschema")
	assert.Contains(t, tag, "enum=up")
	assert.Contains(t, tag, "enum=down")
	assert.Contains(t, tag, "enum=left")
	assert.Contains(t, tag, "enum=right")
	assert.Contains(t, tag, "required")
}

func TestPromptNextMoveSystemOne(t *testing.T) {
	p := sa.NewPromptNextMoveSys1(nil, states.Rows, states.Cols)
	assert.Equal(t, ss.NextMove, p.State)
	assert.Contains(t, p.Conditions, fmt.Sprintf("%d rows by %d columns", states.Rows, states.Cols))
	assert.Contains(t, p.Conditions, "[row, col]")
	// the LLM move result doesn't apply to sys1 choice questions
	assert.Empty(t, p.Result)

	questions := nextMoveQuestions([]string{"LLD", "RRR"})
	require.Len(t, questions, 1)
	q, ok := questions[sa.NextMovesQuestion]
	require.True(t, ok)
	require.NoError(t, q.Validate())
	assert.Equal(t, sa.NextMovesQuestion, q.Name)
	assert.Equal(t, shared.SystemOneKindChoice, q.Kind)
	assert.Contains(t, q.Instructions, "Pick the best move")
	assert.Contains(t, q.Choice, "LLD")
	assert.Contains(t, q.Choice, "RRR")

	// the handler sets the output instruction per request
	p.Result = sa.NextMovesInstructions(2)
	sys := p.GenSysPrompt()
	assert.Contains(t, sys, "# OUTPUT INSTRUCTIONS")
	assert.Contains(t, sys, "Pick the best move for Pac-Man (2 options)")
	assert.NotContains(t, sys, "Return exactly one move")
}

func TestNextMoveParamsBoard(t *testing.T) {
	p := newTestPacman(t)
	params := p.nextMoveParams()

	assert.Equal(t, states.Rows, params.Board.Rows)
	assert.Equal(t, states.Cols, params.Board.Cols)
	assert.Contains(t, params.Board.Wall, [2]int{0, 0})
	assert.Contains(t, params.Board.Ghost, [2]int{1, 8})
	assert.Contains(t, params.Board.Ghost, [2]int{1, 11})
	require.Len(t, params.Board.GhostDirs, 2)
	assert.Equal(t, sa.GhostDir{Pos: [2]int{1, 8}}, params.Board.GhostDirs[0])
	assert.Equal(t, sa.GhostDir{Pos: [2]int{1, 11}}, params.Board.GhostDirs[1])
	assert.Equal(t, [][2]int{{5, 9}}, params.Board.Pacman)
	assert.Contains(t, params.Board.Reward, [2]int{1, 1})
	assert.Contains(t, params.Board.Power, [2]int{3, 3})
	assert.False(t, params.Attack)

	// ghost directions come from the identity registry
	p.ghostDirs[1] = point{x: 1}
	p.ghostDirs[2] = point{y: -1}
	params = p.nextMoveParams()
	assert.Equal(t, "right", params.Board.GhostDirs[0].Dir)
	assert.Equal(t, "up", params.Board.GhostDirs[1].Dir)

	p.mach.Add1(ss.PacmanAttack, nil)
	p.wait(t)
	assert.True(t, p.nextMoveParams().Attack)
}

func TestNextMoveDebug(t *testing.T) {
	p := newTestPacman(t)
	debug := p.nextMoveDebug()
	assert.Equal(t, p.renderRows(), debug["ascii_board"])
}

func TestNextMoveSchema(t *testing.T) {
	p := sa.NewPromptNextMoveSys1(nil, states.Rows, states.Cols)
	sys := p.GenSysPrompt()

	idx := strings.Index(sys, "# INPUT SCHEMA")
	require.NotEqual(t, -1, idx)
	schema := sys[idx:]

	assert.NotContains(t, schema, `"Board"`)
	assert.NotContains(t, schema, `"Wall"`)
	assert.NotContains(t, schema, `"Rows"`)
	assert.Contains(t, schema, `"Attack"`)
}

func TestNextMoveParamsJSON(t *testing.T) {
	p := newTestPacman(t)
	params := p.nextMoveParams()

	data, err := json.Marshal(params)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"Board"`)
	assert.Contains(t, string(data), `"Wall"`)
	assert.Contains(t, string(data), `"GhostDirs"`)
	assert.Contains(t, string(data), `"Attack"`)
}

func TestNextMoveCriteriaContainsAllPaths(t *testing.T) {
	p := newTestPacman(t)
	paths := p.legalPaths(3)
	require.NotEmpty(t, paths)

	questions := nextMoveQuestions(paths)
	got := map[string]bool{}
	for _, q := range questions {
		for move := range q.Choice {
			got[move] = true
		}
	}

	assert.Len(t, got, len(paths))
	for _, path := range paths {
		assert.True(t, got[path], path)
	}
}

func TestLegalPaths(t *testing.T) {
	p := newTestPacman(t)

	paths := p.legalPaths(3)
	require.Len(t, paths, 8)
	for _, seq := range []string{
		"LLL", "LLR", "LRL", "LRR",
		"RLL", "RLR", "RRL", "RRR",
	} {
		assert.Contains(t, paths, seq)
	}
}

func TestLegalPathsAttack(t *testing.T) {
	p := newTestPacman(t)
	p.setPacman(t, 1, 10)

	assert.NotContains(t, p.legalPaths(1), "R")

	p.mach.Add1(ss.PacmanAttack, nil)
	p.wait(t)
	assert.Contains(t, p.legalPaths(1), "R")
}

func TestNextMoveChoiceChunks(t *testing.T) {
	moves := make([]string, 27)
	for i := range moves {
		moves[i] = fmt.Sprintf("M%d", i)
	}

	questions := nextMoveQuestions(moves)
	require.Len(t, questions, 2)

	first := questions[sa.NextMovesQuestion]
	require.NoError(t, first.Validate())
	assert.Len(t, first.Choice, 25)

	second := questions[sa.NextMovesQuestion+"_1"]
	require.NoError(t, second.Validate())
	assert.Len(t, second.Choice, 2)

	all := map[string]bool{}
	for _, q := range questions {
		for move := range q.Choice {
			all[move] = true
		}
	}
	assert.Len(t, all, len(moves))
	for _, move := range moves {
		assert.True(t, all[move], move)
	}
}

func TestBestChoiceSequence(t *testing.T) {
	answers := map[string]shared.SystemOneAnswer{
		"a": {
			Choice:        "LLD",
			Probabilities: map[string]float64{"LLD": 0.4, "RRR": 0.6},
		},
		"b": {
			Choice:        "UUD",
			Probabilities: map[string]float64{"UUD": 0.7, "DDD": 0.3},
		},
	}

	seq, ok := bestChoiceSequence(answers)
	require.True(t, ok)
	assert.Equal(t, "UUD", seq)
}

func TestNextMoveParse(t *testing.T) {
	cases := map[string]point{
		"up":    {x: 0, y: -1},
		"down":  {x: 0, y: 1},
		"left":  {x: -1, y: 0},
		"right": {x: 1, y: 0},
	}
	for move, want := range cases {
		dx, dy, ok := parseNextMove(move)
		require.True(t, ok, move)
		assert.Equal(t, want, point{x: dx, y: dy}, move)
	}

	_, _, ok := parseNextMove("nope")
	assert.False(t, ok)
}

func TestCells(t *testing.T) {
	cells := states.Cells()
	require.Len(t, cells, states.Rows)
	require.Len(t, cells[0], states.Cols)

	assert.Same(t, states.PacmanStates.Row1.Col5, cells[0][4])
	assert.Same(t, states.PacmanStates.Row7.Col20, cells[6][19])
	assert.Equal(t, "Row1Col5Ghost", cells[0][4].Ghost)
	assert.Equal(t, "Row7Col20Pacman", cells[6][19].Pacman)
}

func TestLocState(t *testing.T) {
	tests := []struct {
		r, c int
		want string
	}{
		{0, 0, ss.LocPacman.TopLeft},
		{0, 9, ss.LocPacman.TopCenter},
		{0, 19, ss.LocPacman.TopRight},
		{3, 0, ss.LocPacman.Left},
		{3, 9, ss.LocPacman.Center},
		{3, 19, ss.LocPacman.Right},
		{6, 0, ss.LocPacman.BottomLeft},
		{6, 9, ss.LocPacman.BottomCenter},
		{6, 19, ss.LocPacman.BottomRight},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, locState(ss.LocPacman, tt.r, tt.c),
			"r=%d c=%d", tt.r, tt.c)
	}
}

func TestLocations(t *testing.T) {
	p := newTestPacman(t)
	p.intN = func(int) int { return 0 }

	assert.True(t, p.mach.Is1(ss.LocPacman.BottomCenter))
	assert.True(t, p.mach.Is1(ss.LocGhost1.TopCenter))
	assert.True(t, p.mach.Is1(ss.LocGhost2.TopCenter))
	assert.Equal(t, 1, countActive(p.mach, locationNames(ss.LocPacman)...))
	assert.Equal(t, 1, countActive(p.mach, locationNames(ss.LocGhost1)...))
	assert.Equal(t, 1, countActive(p.mach, locationNames(ss.LocGhost2)...))

	p.mach.Add1(ss.GhostTick, nil)
	p.wait(t)

	assert.True(t, p.mach.Is1(ss.LocPacman.BottomCenter))
	assert.True(t, p.mach.Is1(ss.LocGhost1.TopCenter))
	assert.True(t, p.mach.Is1(ss.LocGhost2.TopCenter))
	assert.Equal(t, 1, countActive(p.mach, locationNames(ss.LocPacman)...))
	assert.Equal(t, 1, countActive(p.mach, locationNames(ss.LocGhost1)...))
	assert.Equal(t, 1, countActive(p.mach, locationNames(ss.LocGhost2)...))
	assert.True(t, p.mach.Is1(ss.EventMove))

	// Pac-Man moved
	p.setPacman(t, 3, 3)
	p.mach.Add1(ss.EventMove, am.Pass(&AMove{Recalc: true}))
	p.wait(t)
	assert.True(t, p.mach.Is1(ss.LocPacman.Left))

	// Ghost1 keeps its ID after moving
	p.setGhost(t, 1, 9, 5, 1)
	p.mach.Add1(ss.EventMove, am.Pass(&AMove{Recalc: true}))
	p.wait(t)
	assert.Equal(t, 1, p.ghostIDs[p.cells[5][1].Prefix()])
	assert.True(t, p.mach.Is1(ss.LocGhost1.BottomLeft))
	assert.True(t, p.mach.Is1(ss.LocGhost2.TopCenter))

	// Pac-Man gone
	if r, c, ok := p.pacmanCell(); ok {
		p.mach.Remove1(p.cells[r][c].Pacman, nil)
	}
	p.wait(t)
	p.mach.Add1(ss.EventMove, am.Pass(&AMove{Recalc: true}))
	p.wait(t)
	assert.Equal(t, 0, countActive(p.mach, locationNames(ss.LocPacman)...))
}

func TestGhostProximity(t *testing.T) {
	proxStates := []string{
		ss.Ghost.Left, ss.Ghost.Right, ss.Ghost.Up, ss.Ghost.Bottom,
		ss.Ghost2FieldsAway,
	}
	assertOnly := func(p *Pacman, want string) {
		for _, state := range proxStates {
			assert.Equal(t, state == want, p.mach.Is1(state), state)
		}
	}

	clearGhosts := func(p *Pacman) {
		for _, g := range p.ghostCells() {
			p.mach.Remove1(g.cell.Ghost, nil)
			delete(p.ghostIDs, g.cell.Prefix())
			delete(p.ghostDirs, g.id)
		}
		p.wait(t)
	}

	t.Run("initial", func(t *testing.T) {
		p := newTestPacman(t)
		assertOnly(p, "")
	})

	tests := []struct {
		name      string
		pacR      int
		pacC      int
		ghostR    int
		ghostC    int
		wantState string
	}{
		{"left", 3, 9, 3, 8, ss.Ghost.Left},
		{"right", 3, 9, 3, 10, ss.Ghost.Right},
		{"up", 2, 9, 1, 9, ss.Ghost.Up},
		{"down", 1, 9, 2, 9, ss.Ghost.Bottom},
		{"two fields", 3, 9, 3, 7, ss.Ghost2FieldsAway},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newTestPacman(t)
			p.setPacman(t, tt.pacR, tt.pacC)
			clearGhosts(p)
			p.mach.Add1(p.cells[tt.ghostR][tt.ghostC].Ghost, nil)
			p.wait(t)

			p.mach.Add1(ss.EventMove, am.Pass(&AMove{Recalc: true}))
			p.wait(t)
			assertOnly(p, tt.wantState)
		})
	}

	t.Run("removed", func(t *testing.T) {
		p := newTestPacman(t)
		p.setPacman(t, 3, 9)
		clearGhosts(p)
		p.mach.Add1(p.cells[3][8].Ghost, nil)
		p.wait(t)
		p.mach.Add1(ss.EventMove, am.Pass(&AMove{Recalc: true}))
		p.wait(t)
		assertOnly(p, ss.Ghost.Left)

		clearGhosts(p)
		p.mach.Add1(ss.EventMove, am.Pass(&AMove{Recalc: true}))
		p.wait(t)
		assertOnly(p, "")
	})

	t.Run("pacman move", func(t *testing.T) {
		p := newTestPacman(t)
		p.setPacman(t, 3, 9)
		clearGhosts(p)
		p.mach.Add1(p.cells[3][8].Ghost, nil)
		p.wait(t)
		p.mach.Add1(ss.EventMove, am.Pass(&AMove{Recalc: true}))
		p.wait(t)
		assertOnly(p, ss.Ghost.Left)

		p.move(1, 0)
		p.wait(t)
		assertOnly(p, ss.Ghost2FieldsAway)
	})
}

func TestCollisionAhead(t *testing.T) {
	setup := func(t *testing.T, pacR, pacC int, pacDir point,
		ghostR, ghostC int, ghostDir point,
	) *Pacman {
		t.Helper()
		p := newTestPacman(t)
		p.setGhost(t, 1, 8, ghostR, ghostC)
		p.setPacman(t, pacR, pacC)
		p.pacDir = pacDir
		p.ghostDirs[1] = ghostDir
		p.mach.Add1(ss.EventMove, am.Pass(&AMove{Recalc: true}))
		p.wait(t)

		return p
	}

	t.Run("head on in one move", func(t *testing.T) {
		p := setup(t, 3, 9, point{x: 1}, 3, 10, point{x: -1})
		assert.True(t, p.mach.Is1(ss.CollisionAhead))
	})

	t.Run("same cell in two moves", func(t *testing.T) {
		p := setup(t, 3, 7, point{x: 1}, 3, 11, point{x: -1})
		assert.True(t, p.mach.Is1(ss.CollisionAhead))
	})

	t.Run("same direction", func(t *testing.T) {
		p := setup(t, 3, 7, point{x: 1}, 3, 11, point{x: 1})
		assert.False(t, p.mach.Is1(ss.CollisionAhead))
	})

	t.Run("moving apart", func(t *testing.T) {
		p := setup(t, 3, 9, point{x: -1}, 3, 11, point{x: 1})
		assert.False(t, p.mach.Is1(ss.CollisionAhead))
	})

	t.Run("cleared", func(t *testing.T) {
		p := setup(t, 3, 9, point{x: 1}, 3, 10, point{x: -1})
		require.True(t, p.mach.Is1(ss.CollisionAhead))

		p.ghostDirs[1] = point{x: 1}
		p.mach.Add1(ss.EventMove, am.Pass(&AMove{Recalc: true}))
		p.wait(t)
		assert.False(t, p.mach.Is1(ss.CollisionAhead))
	})
}

func TestAvoidCollision(t *testing.T) {
	// Pac-Man at [3,7] moving right, a ghost right next to him moving left
	setup := func(t *testing.T) *Pacman {
		t.Helper()
		p := newTestPacman(t)
		p.setGhost(t, 1, 8, 3, 8)
		p.setPacman(t, 3, 7)
		p.pacDir = point{x: 1}
		p.ghostDirs[1] = point{x: -1}
		p.mach.Add1(ss.EventMove, am.Pass(&AMove{Recalc: true}))
		p.wait(t)

		return p
	}

	t.Run("redirects to the only alternative", func(t *testing.T) {
		p := setup(t)
		require.True(t, p.mach.Is1(ss.CollisionAhead))
		require.True(t, p.mach.Is1(ss.Ghost.Right))
		assert.Equal(t, "left", p.avoidCollision("right"))
	})

	t.Run("keeps other moves", func(t *testing.T) {
		p := setup(t)
		assert.Equal(t, "left", p.avoidCollision("left"))
	})

	t.Run("attacking keeps the ghost move", func(t *testing.T) {
		p := setup(t)
		p.mach.Add1(ss.PacmanAttack, nil)
		p.wait(t)
		assert.Equal(t, "right", p.avoidCollision("right"))
	})
}

func TestAugmentCollisionAhead(t *testing.T) {
	p := newTestPacman(t)
	active := map[string]bool{}
	for _, row := range p.cells {
		for _, cell := range row {
			if p.mach.Is1(cell.Wall) {
				active[cell.Prefix()+"Wall"] = true
			}
		}
	}
	// Pac-Man at [3,7] moving right, ghost 1 at [3,11] moving left
	active[p.cells[3][7].Prefix()+"Pacman"] = true
	active[p.cells[3][11].Prefix()+"Ghost"] = true
	active[locState(ss.LocGhost1.LocationStatesDef, 3, 11)] = true
	active[ss.LocGhost1.Prefix()+states.LocationDirectionStates.DirLeft] = true

	augmentSimpleStates(active, "R")
	assert.True(t, active[ss.CollisionAhead])

	// a ghost moving away breaks the prediction
	delete(active, ss.CollisionAhead)
	delete(active, ss.LocGhost1.Prefix()+states.LocationDirectionStates.DirLeft)
	active[ss.LocGhost1.Prefix()+states.LocationDirectionStates.DirRight] = true
	augmentSimpleStates(active, "R")
	assert.False(t, active[ss.CollisionAhead])
}

func TestInitial(t *testing.T) {
	p := newTestPacman(t)

	r, c, ok := p.pacmanCell()
	require.True(t, ok)
	assert.Equal(t, 5, r)
	assert.Equal(t, 9, c)

	ghosts := p.ghostCells()
	require.Len(t, ghosts, 2)
	assert.ElementsMatch(t, []point{{x: 8, y: 1}, {x: 11, y: 1}},
		[]point{
			{x: ghosts[0].c, y: ghosts[0].r},
			{x: ghosts[1].c, y: ghosts[1].r},
		})

	assert.Equal(t, 1, p.ghostIDs[p.cells[1][8].Prefix()])
	assert.Equal(t, 2, p.ghostIDs[p.cells[1][11].Prefix()])

	assert.True(t, p.mach.Is1(ss.Row6.Col10.Pacman))
	assert.True(t, p.mach.Is1(ss.Row2.Col9.Ghost))
	assert.True(t, p.mach.Is1(ss.Row2.Col12.Ghost))
	assert.True(t, p.mach.Is1(ss.Row1.Col5.Wall))
	assert.True(t, p.mach.Is1(ss.Row4.Col4.Power))
	assert.True(t, p.mach.Is1(ss.Row4.Col17.Power))
	assert.True(t, p.mach.Is1(ss.Row6.Col9.Reward))

	rows := p.renderRows()
	require.Len(t, rows, 7)
	for _, row := range rows {
		require.Len(t, row, 20)
	}
	assert.Equal(t, "####################", rows[0])
	assert.Equal(t, "#......#G  G#......#", rows[1])
	assert.Equal(t, "#.#o.#........#.o#.#", rows[3])
	assert.Equal(t, "#........P.........#", rows[5])
	assert.Equal(t, "####################", rows[6])
}

func TestMove(t *testing.T) {
	p := newTestPacman(t)

	// walls block
	p.move(0, -1)
	p.wait(t)
	assert.True(t, p.mach.Is1(ss.Row6.Col10.Pacman))
	p.move(0, 1)
	p.wait(t)
	assert.True(t, p.mach.Is1(ss.Row6.Col10.Pacman))

	// left eats a dot
	p.move(-1, 0)
	p.wait(t)
	assert.True(t, p.mach.Is1(ss.Row6.Col9.Pacman))
	assert.False(t, p.mach.Is1(ss.Row6.Col10.Pacman))
	assert.False(t, p.mach.Is1(ss.Row6.Col9.Reward))
	assert.True(t, p.mach.Is1(ss.Row6.Col9.Space))

	// consecutive moves are driven by the ticker, not throttled here
	p.move(-1, 0)
	p.wait(t)
	assert.True(t, p.mach.Is1(ss.Row6.Col8.Pacman))

	// a blocked move leaves Pac-Man in place
	p.move(0, -1)
	p.wait(t)
	assert.True(t, p.mach.Is1(ss.Row6.Col8.Pacman))
	p.move(-1, 0)
	p.wait(t)
	assert.True(t, p.mach.Is1(ss.Row6.Col7.Pacman))
}

func TestMoveBothActors(t *testing.T) {
	p := newTestPacman(t)
	p.intN = func(int) int { return 0 }

	beforeR, beforeC, ok := p.pacmanCell()
	require.True(t, ok)
	beforeGhosts := p.ghostCells()
	require.NotEmpty(t, beforeGhosts)
	moves := p.legalMoves()
	require.NotEmpty(t, moves)
	dx, dy, ok := moveDelta(moves[0])
	require.True(t, ok)

	p.mach.Add1(ss.EventMove, am.Pass(&AMove{DX: dx, DY: dy}))
	p.wait(t)

	afterR, afterC, ok := p.pacmanCell()
	require.True(t, ok)
	assert.NotEqual(t, [2]int{beforeR, beforeC}, [2]int{afterR, afterC})

	afterGhosts := p.ghostCells()
	moved := false
	for _, before := range beforeGhosts {
		found := false
		for _, after := range afterGhosts {
			if before.id == after.id && before.r == after.r &&
				before.c == after.c {
				found = true
				break
			}
		}
		if !found {
			moved = true
			break
		}
	}
	assert.True(t, moved, "a ghost should move in the same transition")
}

func TestEventMoveSingleActor(t *testing.T) {
	p := newTestPacman(t)

	// plant a duplicate Pac-Man on an empty cell
	var pacStates []string
	for r, row := range p.cells {
		for c, cell := range row {
			pacStates = append(pacStates, cell.Pacman)
			if r == 1 && c == 1 && p.mach.Is1(cell.Space) {
				p.mach.Add1(cell.Pacman, nil)
			}
		}
	}
	p.wait(t)
	require.Greater(t, countActive(p.mach, pacStates...), 1)

	p.mach.Add1(ss.EventMove, am.Pass(&AMove{DX: 1, DY: 0}))
	p.wait(t)

	assert.Equal(t, 1, countActive(p.mach, pacStates...))
	assert.Len(t, p.ghostCells(), 2)
}

func TestGhostTick(t *testing.T) {
	p := newTestPacman(t)
	p.intN = func(int) int { return 0 }
	moving := func(loc am.States, suffix string) string {
		return loc.Prefix() + suffix
	}

	p.mach.Add1(ss.GhostTick, nil)
	p.wait(t)
	assert.True(t, p.mach.Is1(ss.Row2.Col10.Ghost))
	assert.True(t, p.mach.Is1(ss.Row2.Col11.Ghost))
	assert.False(t, p.mach.Is1(ss.Row2.Col9.Ghost))
	assert.False(t, p.mach.Is1(ss.Row2.Col12.Ghost))
	assert.False(t, p.mach.Is1(ss.GameOver))
	assert.True(t, p.mach.Is1(moving(ss.LocGhost1, states.LocationDirectionStates.DirRight)))
	assert.True(t, p.mach.Is1(moving(ss.LocGhost2, states.LocationDirectionStates.DirLeft)))

	p.mach.Add1(ss.GhostTick, nil)
	p.wait(t)
	assert.True(t, p.mach.Is1(ss.Row3.Col10.Ghost))
	assert.True(t, p.mach.Is1(ss.Row3.Col11.Ghost))
	assert.False(t, p.mach.Is1(ss.Row2.Col10.Ghost))
	assert.False(t, p.mach.Is1(ss.Row2.Col11.Ghost))
	assert.Equal(t, point{x: 0, y: 1}, p.ghostDirs[1])
	assert.Equal(t, point{x: 0, y: 1}, p.ghostDirs[2])
	assert.Equal(t, 1, p.ghostIDs[p.cells[2][9].Prefix()])
	assert.Equal(t, 2, p.ghostIDs[p.cells[2][10].Prefix()])
	assert.True(t, p.mach.Is1(moving(ss.LocGhost1, states.LocationDirectionStates.DirBottom)))
	assert.True(t, p.mach.Is1(moving(ss.LocGhost2, states.LocationDirectionStates.DirBottom)))
	assert.False(t, p.mach.Is1(moving(ss.LocGhost1, states.LocationDirectionStates.DirRight)))
	assert.False(t, p.mach.Is1(moving(ss.LocGhost2, states.LocationDirectionStates.DirLeft)))
}

func TestGhostMovingClearedOnEat(t *testing.T) {
	p := newTestPacman(t)
	p.intN = func(int) int { return 0 }

	// ghost 1 moves right, ghost 2 moves left
	p.mach.Add1(ss.GhostTick, nil)
	p.wait(t)
	moving := func(loc am.States, suffix string) string {
		return loc.Prefix() + suffix
	}
	require.True(t, p.mach.Is1(moving(ss.LocGhost1, states.LocationDirectionStates.DirRight)))
	require.True(t, p.mach.Is1(moving(ss.LocGhost2, states.LocationDirectionStates.DirLeft)))

	p.mach.Add1(ss.PacmanAttack, nil)
	p.setPacman(t, 2, 9)
	p.move(0, -1) // eat ghost 1 at [1,9]
	p.wait(t)

	assert.False(t, p.mach.Is1(moving(ss.LocGhost1, states.LocationDirectionStates.DirRight)))
	assert.True(t, p.mach.Is1(moving(ss.LocGhost2, states.LocationDirectionStates.DirLeft)))
}

func TestGhostMoves(t *testing.T) {
	t.Run("junction", func(t *testing.T) {
		p := newTestPacman(t)
		p.setGhost(t, 1, 8, 1, 9)
		occupied := ghostOccupied(p)

		moves := p.ghostMoves(1, 9, point{x: 1, y: 0}, true, occupied)
		assert.ElementsMatch(t, []point{{x: 9, y: 2}, {x: 10, y: 1}}, moves)
	})

	t.Run("no reverse", func(t *testing.T) {
		p := newTestPacman(t)
		p.setGhost(t, 1, 8, 1, 9)
		p.setGhost(t, 1, 11, 1, 10)
		occupied := ghostOccupied(p)

		moves := p.ghostMoves(1, 9, point{x: 1, y: 0}, true, occupied)
		assert.Equal(t, []point{{x: 9, y: 2}}, moves)
	})

	t.Run("forced reverse", func(t *testing.T) {
		p := newTestPacman(t)
		occupied := ghostOccupied(p)

		assert.Empty(t, p.ghostMoves(1, 8, point{x: -1, y: 0}, true, occupied))
		assert.Equal(t, []point{{x: 9, y: 1}},
			p.ghostMoves(1, 8, point{x: -1, y: 0}, false, occupied))
	})

	t.Run("corridor", func(t *testing.T) {
		p := newTestPacman(t)
		p.setGhost(t, 1, 8, 5, 8)
		occupied := ghostOccupied(p)

		moves := p.ghostMoves(5, 8, point{x: 1, y: 0}, true, occupied)
		assert.Equal(t, []point{{x: 9, y: 5}}, moves)
	})
}

func TestGhostDelay(t *testing.T) {
	tests := map[string]struct {
		req  time.Duration
		want time.Duration
	}{
		"within": {300 * time.Millisecond, 700 * time.Millisecond},
		"exact":  {time.Second, 0},
		"over":   {1200 * time.Millisecond, 0},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, ghostDelay(time.Second, tc.req))
		})
	}
}

func TestGhostCatch(t *testing.T) {
	p := newTestPacman(t)
	p.intN = func(int) int { return 0 }
	p.setPacman(t, 1, 9)

	p.mach.Add1(ss.GhostTick, nil)
	p.wait(t)

	assert.True(t, p.mach.Is1(ss.GameOver))
	assert.True(t, p.mach.Is1(ss.Row2.Col10.Ghost))
	assert.False(t, p.mach.Is1(ss.Row2.Col10.Pacman))
	assert.Equal(t, byte(deadChar), p.renderRows()[1][9])
	// ghost 2 also moves on the same tick
	assert.True(t, p.mach.Is1(ss.Row2.Col11.Ghost))
	assert.False(t, p.mach.Is1(ss.Row2.Col12.Ghost))
	assert.False(t, p.mach.Is1(ss.GhostTick))
	assert.Equal(t, 0, countActive(p.mach, locationNames(ss.LocPacman)...))
	assert.True(t, p.mach.Is1(ss.LocGhost1.TopCenter))
}

func TestPacmanIntoGhost(t *testing.T) {
	p := newTestPacman(t)
	p.setPacman(t, 1, 10)

	p.move(1, 0)
	p.wait(t)

	assert.True(t, p.mach.Is1(ss.GameOver))
	assert.True(t, p.mach.Is1(ss.Row2.Col11.Pacman))
	assert.True(t, p.mach.Is1(ss.Row2.Col12.Ghost))
	assert.False(t, p.mach.Is1(ss.PacmanMove))
	// the death field is marked with an X
	assert.Equal(t, byte(deadChar), p.renderRows()[1][10])
}

func TestTrappedPacman(t *testing.T) {
	p := newTestPacman(t)
	p.intN = func(int) int { return 0 }

	// [3,3] is the power pellet alcove, walls on three sides
	p.setPacman(t, 3, 3)
	p.setGhost(t, 1, 8, 3, 4)
	require.Empty(t, p.legalMoves())

	// a zero-direction turn lets the ghosts move instead of freezing
	before := p.ghostCells()
	res := p.mach.Add1(ss.EventMove, am.Pass(&AMove{}))
	<-p.mach.WhenQueue(res)
	p.wait(t)

	if p.mach.Is1(ss.GameOver) {
		return
	}
	assert.NotEqual(t, before, p.ghostCells())
	assert.NotEmpty(t, p.legalMoves())
}

func TestNextMoveNoLegalMoves(t *testing.T) {
	p := newTestPacman(t)
	p.intN = func(int) int { return 0 }
	p.autopilot = AutopilotSys1
	p.pNextMoveS1 = sa.NewPromptNextMoveSys1(nil, states.Rows, states.Cols)

	p.setPacman(t, 3, 3)
	p.setGhost(t, 1, 8, 3, 4)
	require.Empty(t, p.legalMoves())

	before := p.ghostCells()
	p.mach.Add1(ss.NextMove, nil)
	p.wait(t)

	assert.False(t, p.mach.Is1(ss.NextMove))
	assert.True(t, p.mach.Is1(ss.GameOver) || !reflect.DeepEqual(before, p.ghostCells()))
}

func TestGameOverFreezes(t *testing.T) {
	p := newTestPacman(t)

	p.mach.Add1(ss.GameOver, nil)
	p.wait(t)
	require.True(t, p.mach.Is1(ss.GameOver))
	assert.False(t, p.mach.Is1(ss.PacmanMove))
	assert.False(t, p.mach.Is1(ss.GhostTick))

	p.move(1, 0)
	p.wait(t)
	assert.True(t, p.mach.Is1(ss.Row6.Col10.Pacman))

	before := p.ghostCells()
	p.mach.Add1(ss.GhostTick, nil)
	p.wait(t)
	assert.Equal(t, before, p.ghostCells())
}

func TestConfigDefaults(t *testing.T) {
	cfg := ConfigDefault()
	assert.Equal(t, 100*time.Millisecond, cfg.Pacman.Tick)
	assert.Equal(t, 100*time.Millisecond, cfg.Pacman.TickModel)
	assert.False(t, cfg.Pacman.ExitOnEnd)
	assert.Equal(t, defaultAttackMoves, cfg.Pacman.AttackMoves)
	assert.Equal(t, "testdata/inference/states-all", cfg.Pacman.ModelStatesAllDir)
	assert.Equal(t, "testdata/inference/states-simple", cfg.Pacman.ModelStatesSimpleDir)
}

func TestTickInterval(t *testing.T) {
	p := newTestPacman(t)
	assert.Equal(t, 100*time.Millisecond, p.tickInterval())

	const dir = "testdata/inference/states-simple"
	if _, err := os.Stat(dir); err != nil {
		t.Skip("model assets missing, run task fetch-models")
	}
	model, err := LoadModel(dir)
	require.NoError(t, err)
	p.model = model
	assert.Equal(t, 100*time.Millisecond, p.tickInterval())

	// no model tick falls back to the game tick
	p.cfg.Pacman.Tick = 500 * time.Millisecond
	p.cfg.Pacman.TickModel = 0
	assert.Equal(t, 500*time.Millisecond, p.tickInterval())
}

func TestNextArrowStatus(t *testing.T) {
	p := newTestPacman(t)
	assert.Contains(t, p.statusText(), "Next:    AI: off")

	p.onKey(tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone))
	assert.Equal(t, "↑", p.pendingArrow)
	assert.Contains(t, p.statusText(), "Next: ↑")

	p.inputMu.Lock()
	dir := p.pendingDir
	p.inputMu.Unlock()
	assert.Equal(t, point{y: -1}, dir)
}

func TestAIModeStatus(t *testing.T) {
	p := newTestPacman(t)
	assert.Contains(t, p.statusText(), "AI: off")
	assert.Contains(t, p.statusText(), "a: enable AI")

	p.mach.Add1(ss.AIPacman, nil)
	p.wait(t)
	assert.Contains(t, p.statusText(), "AI: on")
	assert.Contains(t, p.statusText(), "a: disable AI")

	p.mach.Remove1(ss.AIPacman, nil)
	p.wait(t)
	assert.Contains(t, p.statusText(), "AI: off")
	assert.Contains(t, p.statusText(), "a: enable AI")
}

func TestToggleAIDisables(t *testing.T) {
	p := newTestPacman(t)
	p.mach.Add1(ss.AIPacman, nil)
	p.wait(t)

	p.inputMu.Lock()
	p.pendingDir = point{x: 1}
	p.pendingArrow = "→"
	p.inputMu.Unlock()

	p.toggleAI()
	p.wait(t)

	assert.False(t, p.mach.Is1(ss.AIPacman))
	assert.Contains(t, p.statusText(), "AI: off")
	assert.Contains(t, p.statusText(), "a: enable AI")
	assert.Contains(t, p.statusText(), "Next:    AI: off")

	p.inputMu.Lock()
	dir := p.pendingDir
	arrow := p.pendingArrow
	p.inputMu.Unlock()
	assert.Equal(t, point{}, dir)
	assert.Empty(t, arrow)
}

func TestTickAppliesSavedDirection(t *testing.T) {
	p := newTestPacman(t)
	p.intN = func(int) int { return 0 }

	p.onKey(tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	p.onKey(tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	assert.Equal(t, "→", p.pendingArrow)

	p.tick()
	p.wait(t)
	assert.True(t, p.mach.Is1(ss.Row6.Col11.Pacman))
	assert.Equal(t, 1, countPacman(p))
	assert.Equal(t, 1, strings.Count(strings.Join(p.renderRows(), ""), "P"))
	assert.LessOrEqual(t, countGhosts(p), ghostsNum)
	assert.Empty(t, p.pendingArrow)
	assert.Contains(t, p.statusText(), "Next:    AI: off")

	// the direction is consumed: no movement without a new press
	p.tick()
	p.wait(t)
	assert.True(t, p.mach.Is1(ss.Row6.Col11.Pacman))
	assert.Equal(t, 1, countPacman(p))
	assert.Empty(t, p.pendingArrow)

	// pressing again enables one more move
	p.onKey(tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	assert.Equal(t, "→", p.pendingArrow)
	p.tick()
	p.wait(t)
	assert.True(t, p.mach.Is1(ss.Row6.Col12.Pacman))
	assert.Equal(t, 1, countPacman(p))
	assert.Empty(t, p.pendingArrow)

	// a blocked move keeps the pending arrow visible
	p.onKey(tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone))
	p.tick()
	p.wait(t)
	assert.True(t, p.mach.Is1(ss.Row6.Col12.Pacman))
	assert.Equal(t, "↑", p.pendingArrow)
	assert.Contains(t, p.statusText(), "Next: ↑")
}

func TestAttackIcon(t *testing.T) {
	p := newTestPacman(t)

	assert.Contains(t, p.renderRows()[5], "P")
	p.mach.Add1(ss.PacmanAttack, nil)
	p.wait(t)

	rows := p.renderRows()
	assert.Contains(t, rows[5], "A")
	assert.NotContains(t, rows[5], "P")
	assert.True(t, strings.HasPrefix(rows[5], "!"))
	assert.True(t, strings.HasSuffix(rows[5], "!"))
	assert.True(t, strings.HasPrefix(rows[0], "!"))
	assert.True(t, strings.HasPrefix(rows[6], "!"))

	p.mach.Remove1(ss.PacmanAttack, nil)
	p.wait(t)
	rows = p.renderRows()
	assert.True(t, strings.HasPrefix(rows[5], "#"))
	assert.True(t, strings.HasSuffix(rows[5], "#"))
	assert.True(t, strings.HasPrefix(rows[0], "#"))
	assert.True(t, strings.HasPrefix(rows[6], "#"))
}

func TestPowerPelletAttack(t *testing.T) {
	p := newTestPacman(t)

	// [3,3] is a power pellet, approach from the right
	p.setPacman(t, 3, 4)
	p.move(-1, 0)
	p.wait(t)

	assert.True(t, p.mach.Is1(ss.PacmanAttack))
	assert.Equal(t, defaultAttackMoves-1, p.attackMoves)
	assert.False(t, p.mach.Is1(ss.Row4.Col4.Power))
	assert.Contains(t, p.renderRows()[3], "A")

	p.mach.Remove1(ss.PacmanAttack, nil)
	p.wait(t)
	assert.Contains(t, p.renderRows()[3], "P")
}

func TestAttackExpiresAfterMoves(t *testing.T) {
	p := newTestPacman(t)
	p.setPacman(t, 5, 9)
	p.mach.Add1(ss.PacmanAttack, nil)
	p.wait(t)
	require.True(t, p.mach.Is1(ss.PacmanAttack))

	// the attack lasts 10 moves: 9 more keep it active
	for i := range defaultAttackMoves - 1 {
		if i%2 == 0 {
			p.move(-1, 0)
		} else {
			p.move(1, 0)
		}
		p.wait(t)
		require.True(t, p.mach.Is1(ss.PacmanAttack), "move %d", i+1)
	}

	p.move(-1, 0)
	p.wait(t)
	assert.False(t, p.mach.Is1(ss.PacmanAttack))
}

func TestAttackRefreshesOnPellet(t *testing.T) {
	p := newTestPacman(t)

	p.setPacman(t, 3, 4)
	p.move(-1, 0) // eats the pellet at [3,3]
	p.wait(t)
	require.True(t, p.mach.Is1(ss.PacmanAttack))
	require.Equal(t, defaultAttackMoves-1, p.attackMoves)

	// eating another pellet refreshes the full window
	p.startAttack(nil)
	assert.Equal(t, defaultAttackMoves, p.attackMoves)
}

func TestAttackEatsGhost(t *testing.T) {
	p := newTestPacman(t)

	p.setPacman(t, 1, 10)
	p.mach.Add1(ss.PacmanAttack, nil)
	p.wait(t)

	p.move(1, 0) // into ghost 2 at [1,11]
	p.wait(t)

	assert.True(t, p.mach.Is1(ss.Row2.Col12.Pacman))
	assert.False(t, p.mach.Is1(ss.Row2.Col12.Ghost))
	assert.False(t, p.mach.Is1(ss.GameOver))
	assert.NotContains(t, p.ghostIDs, p.cells[1][11].Prefix())
}

func TestAttackGhostTick(t *testing.T) {
	p := newTestPacman(t)
	p.intN = func(int) int { return 0 }

	p.setPacman(t, 1, 9)
	p.mach.Add1(ss.PacmanAttack, nil)
	p.wait(t)

	p.mach.Add1(ss.GhostTick, nil)
	p.wait(t)

	assert.True(t, p.mach.Is1(ss.Row2.Col10.Pacman))
	assert.False(t, p.mach.Is1(ss.Row2.Col9.Ghost))
	assert.False(t, p.mach.Is1(ss.GameOver))
}

func TestGameWon(t *testing.T) {
	p := newTestPacman(t)

	// clear the board, then leave one reward next to Pac-Man
	var rewards am.S
	for _, row := range p.cells {
		for _, cell := range row {
			if p.mach.Is1(cell.Reward) {
				rewards = append(rewards, cell.Reward)
			}
			if p.mach.Is1(cell.Power) {
				rewards = append(rewards, cell.Power)
			}
		}
	}
	p.mach.Remove(rewards, nil)
	p.wait(t)
	p.mach.Add1(p.cells[5][8].Reward, nil)
	p.wait(t)

	p.move(-1, 0)
	p.wait(t)

	assert.True(t, p.mach.Is1(ss.GameWon))
	assert.False(t, p.mach.Is1(ss.PacmanMove))
	assert.False(t, p.mach.Is1(ss.GhostTick))
	assert.True(t, p.mach.Is1(ss.Row6.Col9.Pacman))
	assert.False(t, p.mach.Is1(ss.Row6.Col9.Reward))
}

func TestGameWonAllGhosts(t *testing.T) {
	p := newTestPacman(t)
	p.mach.Add1(ss.PacmanAttack, nil)
	p.wait(t)

	// eat ghost 2 at [1,11]
	p.setPacman(t, 1, 10)
	p.move(1, 0)
	p.wait(t)
	assert.False(t, p.mach.Is1(ss.GameWon))

	// eat ghost 1 at [1,8]
	p.setPacman(t, 1, 9)
	p.move(-1, 0)
	p.wait(t)

	assert.True(t, p.mach.Is1(ss.GameWon))
	assert.Equal(t, 0, countGhosts(p))
}

func TestGameWonFreezes(t *testing.T) {
	p := newTestPacman(t)

	p.mach.Add1(ss.GameWon, nil)
	p.wait(t)
	require.True(t, p.mach.Is1(ss.GameWon))
	assert.False(t, p.mach.Is1(ss.PacmanMove))
	assert.False(t, p.mach.Is1(ss.GhostTick))

	p.move(1, 0)
	p.wait(t)
	assert.True(t, p.mach.Is1(ss.Row6.Col10.Pacman))
}
