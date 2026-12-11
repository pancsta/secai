package pacman

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	amhelp "github.com/pancsta/asyncmachine-go/pkg/helpers"
	am "github.com/pancsta/asyncmachine-go/pkg/machine"

	"github.com/pancsta/secai/examples/pacman/states"
)

// DatasetVersion is the version of the Pac-Man inference dataset format.
const DatasetVersion = 1

// Game results.
const (
	ResultWin     = "win"
	ResultLoss    = "loss"
	ResultTimeout = "timeout"
)

// Policies.
const (
	PolicyRandom = "random"
	PolicySys1   = "sys1"
	PolicyGreedy = "greedy"
	PolicyModel  = "model"
)

// Dataset is a reusable set of recorded Pac-Man games.
type Dataset struct {
	// States is the ordered list of all machine states, shared by all games.
	States am.S `json:"states"`
	// Games are recorded games in execution order.
	Games []GameRecord `json:"games"`
}

// GameRecord is a single recorded game.
type GameRecord struct {
	// ID is the game ID.
	ID string `json:"id"`
	// Policy is the policy which played the game.
	Policy string `json:"policy"`
	// Seed is the random seed, if any.
	Seed int64 `json:"seed"`
	// Metrics are the aggregated game metrics.
	Metrics GameMetrics `json:"metrics"`
	// Moves are recorded Pac-Man turns.
	Moves []MoveRecord `json:"moves"`
}

// GameMetrics are aggregated per-game metrics.
type GameMetrics struct {
	// Moves is the number of Pac-Man moves.
	Moves int `json:"moves"`
	// Rewards is the number of eaten rewards.
	Rewards int `json:"rewards"`
	// Powers is the number of eaten power pellets.
	Powers int `json:"powers"`
	// Ghosts is the number of eaten ghosts.
	Ghosts int `json:"ghosts"`
	// Result is one of win, loss, or timeout.
	Result string `json:"result"`
}

// MoveRecord is a single Pac-Man turn, as seen before the move.
type MoveRecord struct {
	// Move is the move letter: U, D, L, or R.
	Move string `json:"move"`
	// Active is a list of active state indexes at the decision time.
	Active []int `json:"active"`
	// Legal is a list of legal move letters at the decision time.
	Legal []string `json:"legal"`
	// Rewards is the number of rewards eaten by this move.
	Rewards int `json:"rewards,omitempty"`
	// Powers is the number of power pellets eaten by this move.
	Powers int `json:"powers,omitempty"`
	// Ghosts is the number of ghosts eaten by this move.
	Ghosts int `json:"ghosts,omitempty"`
}

type datasetHeader struct {
	Kind    string `json:"kind"`
	Version int    `json:"version"`
	States  am.S   `json:"states"`
}

type datasetGame struct {
	Kind string     `json:"kind"`
	Game GameRecord `json:"game"`
}

// WriteDataset writes games as a versioned JSONL file. Paths ending in .gz
// are compressed.
func WriteDataset(path string, ds *Dataset) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	var out io.Writer = f
	var gz *gzip.Writer
	if strings.HasSuffix(path, ".gz") {
		gz = gzip.NewWriter(f)
		out = gz
	}
	w := bufio.NewWriter(out)
	enc := json.NewEncoder(w)
	if err := enc.Encode(datasetHeader{
		Kind:    "header",
		Version: DatasetVersion,
		States:  ds.States,
	}); err != nil {
		return err
	}
	for _, game := range ds.Games {
		if err := enc.Encode(datasetGame{Kind: "game", Game: game}); err != nil {
			return err
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if gz != nil {
		return gz.Close()
	}

	return nil
}

// ReadDataset reads a versioned JSONL dataset. Gzipped files are detected by
// the .gz suffix.
func ReadDataset(path string) (*Dataset, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var in io.Reader = f
	if strings.HasSuffix(path, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		in = gz
	}

	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	ds := &Dataset{}
	line := 0
	for scanner.Scan() {
		line++
		var kind struct {
			Kind string `json:"kind"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &kind); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		switch kind.Kind {
		case "header":
			var h datasetHeader
			if err := json.Unmarshal(scanner.Bytes(), &h); err != nil {
				return nil, fmt.Errorf("%s:%d: %w", path, line, err)
			}
			if h.Version != DatasetVersion {
				return nil, fmt.Errorf("%s: unsupported dataset version %d",
					path, h.Version)
			}
			ds.States = h.States
		case "game":
			var g datasetGame
			if err := json.Unmarshal(scanner.Bytes(), &g); err != nil {
				return nil, fmt.Errorf("%s:%d: %w", path, line, err)
			}
			ds.Games = append(ds.Games, g.Game)
		default:
			return nil, fmt.Errorf("%s:%d: unknown record kind %q", path, line,
				kind.Kind)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(ds.States) == 0 {
		return nil, fmt.Errorf("%s: missing header", path)
	}

	return ds, nil
}

// ReadDatasets reads and merges multiple JSONL datasets with the same states.
func ReadDatasets(paths ...string) (*Dataset, error) {
	ds := &Dataset{}
	for _, path := range paths {
		part, err := ReadDataset(path)
		if err != nil {
			return nil, err
		}
		if len(ds.States) == 0 {
			ds.States = part.States
		} else if !slices.Equal(ds.States, part.States) {
			return nil, fmt.Errorf("%s: state list differs from the first dataset",
				path)
		}
		ds.Games = append(ds.Games, part.Games...)
	}

	return ds, nil
}

// recordTracer records Pac-Man turns and metrics from machine transitions.
type recordTracer struct {
	am.TracerNoOp

	p  *Pacman
	mu sync.Mutex
	// rec is the currently recorded game.
	rec *GameRecord
	// pending is the last recorded move awaiting its turn outcome.
	pending *MoveRecord
	// turnRewards, turnPowers, and turnGhosts accumulate the current turn.
	turnRewards int
	turnPowers  int
	turnGhosts  int
	// idx maps state names to their indexes.
	idx map[string]int
	// rewardIdx, powerIdx, and ghostIdx are the cell state indexes per kind.
	rewardIdx []int
	powerIdx  []int
	ghostIdx  []int
}

func newRecordTracer(p *Pacman) *recordTracer {
	t := &recordTracer{
		TracerNoOp: am.TracerNoOp{Id: "pacman-record"},
		p:          p,
	}
	t.refresh()
	return t
}

// refresh rebuilds the state indexes after the machine is initialized.
func (t *recordTracer) refresh() {
	names := t.p.mach.StateNames()
	t.idx = make(map[string]int, len(names))
	for i, name := range names {
		t.idx[name] = i
	}

	t.rewardIdx = t.rewardIdx[:0]
	t.powerIdx = t.powerIdx[:0]
	t.ghostIdx = t.ghostIdx[:0]
	for _, row := range t.p.cells {
		for _, cell := range row {
			t.rewardIdx = append(t.rewardIdx, t.idx[cell.Reward])
			t.powerIdx = append(t.powerIdx, t.idx[cell.Power])
			t.ghostIdx = append(t.ghostIdx, t.idx[cell.Ghost])
		}
	}
}

func (t *recordTracer) start(policy string, seed int64, id string) *GameRecord {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.rec = &GameRecord{
		ID:      id,
		Policy:  policy,
		Seed:    seed,
		Metrics: GameMetrics{Result: ResultTimeout},
	}
	t.pending = nil
	t.turnRewards, t.turnPowers, t.turnGhosts = 0, 0, 0

	return t.rec
}

func (t *recordTracer) finish() GameRecord {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.finalizeTurn()
	rec := *t.rec
	rec.Metrics.Moves = len(rec.Moves)

	return rec
}

// finalizeTurn applies the accumulated deltas to the pending move.
func (t *recordTracer) finalizeTurn() {
	if t.pending == nil {
		return
	}
	t.pending.Rewards += t.turnRewards
	t.pending.Powers += t.turnPowers
	t.pending.Ghosts += t.turnGhosts
	t.pending = nil
	t.turnRewards, t.turnPowers, t.turnGhosts = 0, 0, 0
}

func (t *recordTracer) moveCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()

	return len(t.rec.Moves)
}

func (t *recordTracer) ended() bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.rec.Metrics.Result != ResultTimeout
}

func (t *recordTracer) TransitionEnd(tx *am.Transition) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.rec == nil {
		return
	}

	added, _ := tx.TimeIndexDiff()
	switch {
	case added.Is1(ss.GameWon):
		t.rec.Metrics.Result = ResultWin
	case added.Is1(ss.GameOver):
		t.rec.Metrics.Result = ResultLoss
	}

	// net changes of the current turn, positive means eaten
	rewards := activeCount(tx.TimeBefore, t.rewardIdx) -
		activeCount(tx.TimeAfter, t.rewardIdx)
	powers := activeCount(tx.TimeBefore, t.powerIdx) -
		activeCount(tx.TimeAfter, t.powerIdx)
	ghosts := activeCount(tx.TimeBefore, t.ghostIdx) -
		activeCount(tx.TimeAfter, t.ghostIdx)
	t.rec.Metrics.Rewards += rewards
	t.rec.Metrics.Powers += powers
	t.rec.Metrics.Ghosts += ghosts
	t.turnRewards += rewards
	t.turnPowers += powers
	t.turnGhosts += ghosts

	if tx.Type() != am.MutationAdd ||
		!slices.Contains(tx.CalledStates(), ss.EventMove) {
		return
	}

	t.finalizeTurn()
	args := am.ParseArgs[AMove](tx.Args())
	move := ""
	if args != nil {
		move = dirLetter(args.DX, args.DY)
	}
	active := activeIndexes(tx.TimeBefore)
	legal := t.p.legalMovesBy(func(state string) bool {
		idx, ok := t.idx[state]
		return ok && am.IsActiveTick(tx.TimeBefore.Tick(idx))
	})
	t.rec.Moves = append(t.rec.Moves, MoveRecord{
		Move:   move,
		Active: active,
		Legal:  legal,
	})
	t.pending = &t.rec.Moves[len(t.rec.Moves)-1]
}

func activeCount(t am.Time, idxs []int) int {
	n := 0
	for _, idx := range idxs {
		if am.IsActiveTick(t.Tick(idx)) {
			n++
		}
	}

	return n
}

func activeIndexes(t am.Time) []int {
	var active []int
	for i := range t {
		if am.IsActiveTick(t.Tick(i)) {
			active = append(active, i)
		}
	}

	return active
}

func dirLetter(dx, dy int) string {
	for _, d := range moveDefs {
		if d.dx == dx && d.dy == dy {
			return string(d.char)
		}
	}

	return ""
}

func moveDelta(letter string) (int, int, bool) {
	for _, d := range moveDefs {
		if string(d.char) == letter {
			return d.dx, d.dy, true
		}
	}

	return 0, 0, false
}

// Sim drives headless Pac-Man games.
type Sim struct {
	p      *Pacman
	tracer *recordTracer
	ctx    context.Context
}

// NewBareSim creates a game-only simulation without the agent layer.
func NewBareSim(ctx context.Context) (*Sim, error) {
	cfg := ConfigDefault()
	p := &Pacman{
		ctx:       ctx,
		cfg:       &cfg,
		cells:     states.Cells(),
		intN:      rand.Intn,
		ghostIDs:  map[string]int{},
		ghostDirs: map[int]point{},
		headless:  true,
	}
	tracer := &recordTracer{
		TracerNoOp: am.TracerNoOp{Id: "pacman-record"},
		p:          p,
	}
	mach, err := am.NewCommon(ctx, "pacman-sim", states.PacmanSchema,
		states.PacmanStates.Names(), p, nil, &am.Opts{
			DontLogId: true,
			Tracers:   []am.Tracer{tracer},
		})
	if err != nil {
		return nil, err
	}
	p.mach = mach
	mach.SetGroups(states.PacmanGroups, states.PacmanStates)
	res := p.addLevel()
	<-mach.WhenQueue(res)
	p.initLocations()
	tracer.refresh()

	return &Sim{p: p, tracer: tracer, ctx: ctx}, nil
}

// NewSys1Sim creates a headless agent and waits until it's ready to play.
func NewSys1Sim(ctx context.Context, cfg *Config, timeout time.Duration) (*Sim, error) {
	p, err := NewHeadless(ctx, cfg, AutopilotSys1)
	if err != nil {
		return nil, err
	}
	tracer := newRecordTracer(p)
	if _, err := p.mach.TracerBind(tracer); err != nil {
		return nil, err
	}

	p.AgentBase.Start()
	err = amhelp.WaitForErrAll(ctx, timeout, p.mach,
		p.mach.When1(ss.Ready, nil))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}

	return &Sim{p: p, tracer: tracer, ctx: ctx}, nil
}

// Dispose disposes the simulation machine.
func (s *Sim) Dispose() {
	if s.p.AgentBase != nil {
		amhelp.Dispose(s.p.mach)
	} else {
		s.p.mach.Dispose()
	}
	<-s.p.mach.WhenDisposed()
}

// SetAttackMoves sets the number of ghost-eating moves for subsequent games.
func (s *Sim) SetAttackMoves(n int) {
	s.p.cfg.Pacman.AttackMoves = n
}

// waitTurn drains the whole turn because the Move handler queues board,
// location, and proximity mutations. WhenQueue would observe a stale board.
func (s *Sim) waitTurn() {
	<-s.p.mach.WhenQueueEnds()
}

// Pacman returns the simulated Pac-Man.
func (s *Sim) Pacman() *Pacman {
	return s.p
}

// States returns the machine state names in index order.
func (s *Sim) States() am.S {
	return s.p.mach.StateNames()
}

// PlayRandom plays a game with random legal moves.
func (s *Sim) PlayRandom(seed int64, maxMoves int) (GameRecord, error) {
	rng := rand.New(rand.NewSource(seed))
	s.p.intN = rng.Intn
	s.p.resetGame()
	s.tracer.start(PolicyRandom, seed, fmt.Sprintf("random-%d", seed))

	for s.tracer.moveCount() < maxMoves && !s.tracer.ended() {
		moves := s.p.legalMoves()
		if len(moves) == 0 {
			break
		}
		dx, dy, ok := moveDelta(moves[rng.Intn(len(moves))])
		if !ok {
			return GameRecord{}, fmt.Errorf("unknown move %q", moves[0])
		}
		s.p.mach.Add1(ss.EventMove, am.Pass(&AMove{DX: dx, DY: dy}))
		s.waitTurn()
	}

	return s.tracer.finish(), nil
}

// PlayGreedy plays a game with the training-only greedy safety teacher.
func (s *Sim) PlayGreedy(seed int64, maxMoves int) (GameRecord, error) {
	rng := rand.New(rand.NewSource(seed))
	s.p.intN = rng.Intn
	s.p.resetGame()
	s.tracer.start(PolicyGreedy, seed, fmt.Sprintf("greedy-%d", seed))

	for s.tracer.moveCount() < maxMoves && !s.tracer.ended() {
		move, ok := s.p.greedyMove(rng)
		if !ok {
			break
		}
		dx, dy, ok := moveDelta(move)
		if !ok {
			return GameRecord{}, fmt.Errorf("unknown move %q", move)
		}
		res := s.p.mach.Add1(ss.EventMove, am.Pass(&AMove{DX: dx, DY: dy}))
		if res == am.Canceled {
			break
		}
		s.waitTurn()
	}

	return s.tracer.finish(), nil
}

// greedyMove picks a safe reward-seeking move for training data generation.
func (p *Pacman) greedyMove(rng *rand.Rand) (string, bool) {
	r, c, ok := p.pacmanCell()
	if !ok {
		return "", false
	}
	moves := p.legalMoves()
	if len(moves) == 0 {
		return "", false
	}
	attack := p.mach.Is1(ss.PacmanAttack)
	ghosts := p.ghostCells()

	best := ""
	bestScore := -1 << 30
	var tied []string
	for _, move := range moves {
		dx, dy, ok := moveDelta(move)
		if !ok {
			continue
		}
		nr, nc := r+dy, c+dx
		cell := p.cellAt(nr, nc)
		if cell == nil {
			continue
		}

		ghostDist := 1 << 20
		for _, g := range ghosts {
			d := absDiff(nr, g.r) + absDiff(nc, g.c)
			ghostDist = min(ghostDist, d)
		}
		rewardDist := p.rewardDistance(nr, nc)

		score := -ghostDist * 12
		score -= rewardDist
		if p.mach.Is1(cell.Power) {
			score += 80
		} else if p.mach.Is1(cell.Reward) {
			score += 40
		}
		if attack {
			if p.mach.Is1(cell.Ghost) {
				score += 500
			}
			score += (8 - ghostDist) * 6
		} else if ghostDist <= 1 {
			// avoid walking next to a ghost
			score -= 500
		}

		switch {
		case score > bestScore:
			best, bestScore = move, score
			tied = []string{move}
		case score == bestScore:
			tied = append(tied, move)
		}
	}
	if len(tied) > 1 {
		best = tied[rng.Intn(len(tied))]
	}

	return best, best != ""
}

// rewardDistance returns the Manhattan distance to the nearest reward/power.
func (p *Pacman) rewardDistance(r, c int) int {
	best := 1 << 20
	for rr, row := range p.cells {
		for cc, cell := range row {
			if !p.mach.Is1(cell.Reward) && !p.mach.Is1(cell.Power) {
				continue
			}
			best = min(best, absDiff(rr, r)+absDiff(cc, c))
		}
	}

	return best
}

// PlaySys1 plays a game with the System One autopilot.
func (s *Sim) PlaySys1(id string, seed int64, maxMoves int,
	timeout time.Duration,
) (GameRecord, error) {
	s.p.intN = rand.New(rand.NewSource(seed)).Intn
	s.p.resetGame()
	s.tracer.start(PolicySys1, seed, id)

	s.p.mach.Add1(ss.AIPacman, nil)
	s.p.mach.Add1(ss.NextMove, nil)

	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	defer cancel()
	won := s.p.mach.When1(ss.GameWon, ctx)
	lost := s.p.mach.When1(ss.GameOver, ctx)
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-won:
			s.waitTurn()
			return s.tracer.finish(), nil
		case <-lost:
			s.waitTurn()
			return s.tracer.finish(), nil
		case <-ctx.Done():
			if s.ctx.Err() != nil {
				return s.tracer.finish(), s.ctx.Err()
			}
			return s.tracer.finish(), nil
		case <-ticker.C:
			if s.tracer.moveCount() >= maxMoves {
				return s.tracer.finish(), nil
			}
			if s.p.mach.Not1(ss.NextMove) {
				s.p.mach.Add1(ss.NextMove, nil)
			}
		}
	}
}

// PlayModel plays a game with the local model policy.
func (s *Sim) PlayModel(model *Model, seed int64,
	maxMoves int,
) (GameRecord, error) {
	rng := rand.New(rand.NewSource(seed))
	s.p.intN = rng.Intn
	s.p.resetGame()
	s.tracer.start(PolicyModel, seed, fmt.Sprintf("model-%d", seed))

	for s.tracer.moveCount() < maxMoves && !s.tracer.ended() {
		moves := s.p.legalMoves()
		if len(moves) == 0 {
			break
		}
		move, err := model.BestMove(s.p.mach, moves, rng)
		if err != nil {
			return GameRecord{}, err
		}
		dx, dy, ok := moveDelta(move)
		if !ok {
			return GameRecord{}, fmt.Errorf("unknown move %q", move)
		}
		s.p.mach.Add1(ss.EventMove, am.Pass(&AMove{DX: dx, DY: dy}))
		s.waitTurn()
	}

	return s.tracer.finish(), nil
}

// Summary aggregates a game list.
type Summary struct {
	Games    int     `json:"games"`
	Wins     int     `json:"wins"`
	Losses   int     `json:"losses"`
	Timeouts int     `json:"timeouts"`
	Moves    int     `json:"moves"`
	Rewards  int     `json:"rewards"`
	Powers   int     `json:"powers"`
	Ghosts   int     `json:"ghosts"`
	WinRate  float64 `json:"win_rate"`
}

// Summarize aggregates metrics of games.
func Summarize(games []GameRecord) Summary {
	sum := Summary{Games: len(games)}
	for _, game := range games {
		switch game.Metrics.Result {
		case ResultWin:
			sum.Wins++
		case ResultLoss:
			sum.Losses++
		default:
			sum.Timeouts++
		}
		sum.Moves += game.Metrics.Moves
		sum.Rewards += game.Metrics.Rewards
		sum.Powers += game.Metrics.Powers
		sum.Ghosts += game.Metrics.Ghosts
	}
	if sum.Games > 0 {
		sum.WinRate = float64(sum.Wins) / float64(sum.Games)
	}

	return sum
}

// FeatureNames returns all Pac-Man game state names used as model inputs. All
// current and future game states are included; flow, AI-control, agent, and UI
// states are excluded.
func FeatureNames(statesAll am.S) am.S {
	nonGame := states.NonGameStates()
	exclude := am.S{ss.AIPacman, ss.NextMove, ss.PacmanMove, ss.EventMove,
		ss.GhostTick, ss.Refresh}

	seen := make(map[string]bool, len(statesAll))
	var features am.S
	for _, name := range statesAll {
		if seen[name] ||
			strings.HasSuffix(name, "Exception") ||
			slices.Contains(nonGame, name) ||
			slices.Contains(exclude, name) {
			continue
		}
		seen[name] = true
		features = append(features, name)
	}

	return features
}

// absDiff returns the absolute difference of two ints.
func absDiff(a, b int) int {
	d := a - b
	if d < 0 {
		return -d
	}
	return d
}
