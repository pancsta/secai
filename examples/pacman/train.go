package pacman

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	am "github.com/pancsta/asyncmachine-go/pkg/machine"
	"github.com/pancsta/go-deep"

	"github.com/pancsta/secai/examples/pacman/states"
	"github.com/pancsta/secai/inference"
)

// ModelVersion is the version of the saved Pac-Man model.
const ModelVersion = 5

// derivedPerMove is the number of derived features per move.
const derivedPerMove = 6

// ModelMoves is the move order used by the model.
var ModelMoves = []string{"U", "D", "L", "R"}

// TrainOpts are training options.
type TrainOpts struct {
	// Features are the state names used as inputs. Default: FeatureNames.
	Features []string
	// FeatureSet is states-all (default) or states-simple.
	FeatureSet string
	// Policies are the game policies used as expert demos. Default: greedy.
	Policies []string
	// Hidden is the hidden layer size. Default: inputs/4.
	Hidden int
	// Iterations is the number of training iterations. Default: 300.
	Iterations int
	// Seed is the random seed. Default: 1.
	Seed int64
}

// TrainStats are model training statistics.
type TrainStats struct {
	Samples       int
	TrainAccuracy float64
	ValSamples    int
	ValAccuracy   float64
}

// Model is a local Pac-Man move value model.
type Model struct {
	Network *deep.Neural
	Meta    ModelMeta
}

// ModelMeta is the saved model metadata.
type ModelMeta struct {
	Version  int
	Features []string
	Moves    []string
	// Derived enables per-move board features.
	Derived    bool
	Inputs     int
	Hidden     int
	Iterations int
	Seed       int64
	Stats      TrainStats
}

// TrainModel trains a binary value model from a dataset.
func TrainModel(ds *Dataset, opts TrainOpts) (*Model, error) {
	features := opts.Features
	derived := true
	switch opts.FeatureSet {
	case "", "states-all":
		if len(features) == 0 {
			features = FeatureNames(ds.States)
		}
	case "states-simple":
		if len(features) == 0 {
			features = states.PacmanGroups.ModelSimple
		}
		derived = false
	default:
		return nil, fmt.Errorf("unknown feature set %q", opts.FeatureSet)
	}
	if len(features) == 0 {
		return nil, fmt.Errorf("no feature states")
	}
	inputs := len(features)
	if derived {
		inputs += len(ModelMoves) * derivedPerMove
	}
	hidden := opts.Hidden
	if hidden == 0 {
		hidden = max(8, inputs/4)
	}
	iterations := opts.Iterations
	if iterations == 0 {
		iterations = 300
	}
	seed := opts.Seed
	if seed == 0 {
		seed = 1
	}
	policies := opts.Policies
	if len(policies) == 0 {
		policies = []string{PolicyGreedy}
	}

	// split by game to keep validation samples independent
	games := filterGames(ds.Games, policies)
	if len(games) == 0 {
		return nil, fmt.Errorf("no games for policies %v", policies)
	}
	split := len(games) * 4 / 5
	if split == 0 || split == len(games) {
		split = len(games)
	}
	augment := opts.FeatureSet == "states-simple"
	train, err := datasetSamples(ds, features, games[:split], derived, augment)
	if err != nil {
		return nil, err
	}
	if len(train) == 0 {
		return nil, fmt.Errorf("no training samples")
	}
	val, err := datasetSamples(ds, features, games[split:], derived, augment)
	if err != nil {
		return nil, err
	}

	network, err := inference.NewMultiClassNetwork(
		inputs, len(ModelMoves), hidden, seed)
	if err != nil {
		return nil, err
	}
	err = inference.TrainMultiClass(network, ModelMoves, train, iterations, seed)
	if err != nil {
		return nil, err
	}

	stats := TrainStats{
		Samples:    len(train),
		ValSamples: len(val),
	}
	stats.TrainAccuracy, err = accuracy(network, train)
	if err != nil {
		return nil, err
	}
	if len(val) > 0 {
		stats.ValAccuracy, err = accuracy(network, val)
		if err != nil {
			return nil, err
		}
	}

	return &Model{
		Network: network,
		Meta: ModelMeta{
			Version:    ModelVersion,
			Features:   slices.Clone(features),
			Moves:      slices.Clone(ModelMoves),
			Derived:    derived,
			Inputs:     inputs,
			Hidden:     hidden,
			Iterations: iterations,
			Seed:       seed,
			Stats:      stats,
		},
	}, nil
}

// filterGames returns games matching the policies.
func filterGames(games []GameRecord, policies []string) []GameRecord {
	var out []GameRecord
	for _, game := range games {
		if slices.Contains(policies, game.Policy) {
			out = append(out, game)
		}
	}

	return out
}

// datasetSamples builds multi-class samples from games.
func datasetSamples(ds *Dataset, features []string,
	games []GameRecord, derived, augment bool,
) ([]inference.LabeledSample, error) {
	var samples []inference.LabeledSample
	for _, game := range games {
		prevMove := ""
		for _, move := range game.Moves {
			if move.Move == "" {
				continue
			}
			samples = append(samples, inference.LabeledSample{
				Sparse: modelInput(ds.States, move.Active, features, derived,
					augment, prevMove),
				Label: move.Move,
			})
			prevMove = move.Move
		}
	}

	return samples, nil
}

// modelInput builds the sparse input of a move: the indexes of the active
// one-hot features, followed by the per-move board features. Only the active
// features are stored, so the first layer skips the zeroed ones.
func modelInput(statesAll am.S, active []int, features []string,
	derived, augment bool, prevMove string,
) *deep.Sparse {
	activeNames := make(map[string]bool, len(active))
	for _, idx := range active {
		if idx < len(statesAll) {
			activeNames[statesAll[idx]] = true
		}
	}
	if augment {
		augmentSimpleStates(activeNames, prevMove)
	}

	sp := &deep.Sparse{}
	for i, name := range features {
		if activeNames[name] {
			sp.Idx = append(sp.Idx, int32(i))
			sp.Val = append(sp.Val, 1)
		}
	}
	if derived {
		base := int32(len(features))
		for k, v := range derivedFeatures(activeNames) {
			if v != 0 {
				sp.Idx = append(sp.Idx, base+int32(k))
				sp.Val = append(sp.Val, v)
			}
		}
	}

	return sp
}

// augmentSimpleStates derives simple-model states from board states in older
// datasets. prevMove is Pac-Man's previous move, which is also his heading.
func augmentSimpleStates(active map[string]bool, prevMove string) {
	var legacy []string
	for state := range active {
		if normalized := legacyStateName(state); normalized != state {
			legacy = append(legacy, normalized)
		}
	}
	for _, state := range legacy {
		active[state] = true
	}

	pacR, pacC, ok := findCell(active, "Pacman")
	if !ok {
		return
	}

	walls := map[[2]int]bool{}
	ghostCells := map[[2]int]bool{}
	powerCells := map[[2]int]bool{}
	rewardCells := map[[2]int]bool{}
	var ghosts [][2]int
	for state := range active {
		if r, c, ok := parseCell(state, "Wall"); ok {
			walls[[2]int{r, c}] = true
		} else if r, c, ok := parseCell(state, "Ghost"); ok {
			ghostCells[[2]int{r, c}] = true
			ghosts = append(ghosts, [2]int{r, c})
		} else if r, c, ok := parseCell(state, "Power"); ok {
			powerCells[[2]int{r, c}] = true
		} else if r, c, ok := parseCell(state, "Reward"); ok {
			rewardCells[[2]int{r, c}] = true
		}
	}

	attack := active[ss.PacmanAttack]
	for _, move := range ModelMoves {
		dx, dy, ok := moveDelta(move)
		if !ok {
			continue
		}
		r, c := pacR+dy, pacC+dx
		if walls[[2]int{r, c}] {
			continue
		}
		if !attack && ghostCells[[2]int{r, c}] {
			continue
		}
		active[directionState(ss.Possible, move)] = true
		if powerCells[[2]int{r, c}] {
			active[directionState(ss.Pellet, move)] = true
		}
		if rewardCells[[2]int{r, c}] {
			active[directionState(ss.Reward, move)] = true
		}
	}

	for _, g := range ghosts {
		dr, dc := g[0]-pacR, g[1]-pacC
		switch {
		case dr == 0 && dc == -1:
			active[ss.Ghost.Left] = true
		case dr == 0 && dc == 1:
			active[ss.Ghost.Right] = true
		case dr == -1 && dc == 0:
			active[ss.Ghost.Up] = true
		case dr == 1 && dc == 0:
			active[ss.Ghost.Bottom] = true
		}
		if absDiff(dr, 0)+absDiff(dc, 0) == 2 {
			active[ss.Ghost2FieldsAway] = true
		}
	}

	augmentCollisionAhead(active, pacR, pacC, ghosts, walls, prevMove)
}

// augmentCollisionAhead derives CollisionAhead for older datasets from the
// board cells, ghost direction states, and Pac-Man's previous move.
func augmentCollisionAhead(active map[string]bool, pacR, pacC int,
	ghosts [][2]int, walls map[[2]int]bool, prevMove string,
) {
	dx, dy, ok := moveDelta(prevMove)
	if !ok || (dx == 0 && dy == 0) {
		return
	}
	// newer datasets record the state themselves
	if active[ss.CollisionAhead] {
		return
	}
	pacDir := point{x: dx, y: dy}
	step := func(r, c int, dir point) (int, int) {
		nr, nc := r+dir.y, c+dir.x
		if nr < 1 || nr > states.Rows || nc < 1 || nc > states.Cols {
			return r, c
		}
		if walls[[2]int{nr, nc}] {
			return r, c
		}
		return nr, nc
	}
	directions := ghostDirections(active, ghosts)

	for _, g := range ghosts {
		dir, ok := directions[g]
		if !ok {
			continue
		}
		pr, pc, gr, gc := pacR, pacC, g[0], g[1]
		for range 2 {
			npr, npc := step(pr, pc, pacDir)
			ngr, ngc := step(gr, gc, dir)
			switch {
			case npr == ngr && npc == ngc:
				active[ss.CollisionAhead] = true
				return
			case npr == gr && npc == gc && ngr == pr && ngc == pc:
				active[ss.CollisionAhead] = true
				return
			}
			pr, pc, gr, gc = npr, npc, ngr, ngc
		}
	}
}

// ghostDirections recovers each ghost's last move direction from the location
// direction states of older datasets.
func ghostDirections(active map[string]bool, ghosts [][2]int) map[[2]int]point {
	dirs := make(map[[2]int]point, len(ghosts))
	locs := []*states.LocationMovesStatesDef{ss.LocGhost1, ss.LocGhost2}
	used := map[int]bool{}

	for _, g := range ghosts {
		for i, loc := range locs {
			if used[i] {
				continue
			}
			// board cells are 1-based, location sectors are 0-based
			if !active[locState(loc.LocationStatesDef, g[0]-1, g[1]-1)] {
				continue
			}
			dir, ok := locDirection(loc, active)
			if !ok {
				continue
			}
			used[i] = true
			dirs[g] = dir
			break
		}
	}

	return dirs
}

// locDirection reads the active direction state of a ghost location group.
func locDirection(
	loc *states.LocationMovesStatesDef, active map[string]bool,
) (point, bool) {
	switch {
	case active[loc.Prefix()+states.LocationDirectionStates.DirUp]:
		return point{x: 0, y: -1}, true
	case active[loc.Prefix()+states.LocationDirectionStates.DirRight]:
		return point{x: 1, y: 0}, true
	case active[loc.Prefix()+states.LocationDirectionStates.DirBottom]:
		return point{x: 0, y: 1}, true
	case active[loc.Prefix()+states.LocationDirectionStates.DirLeft]:
		return point{x: -1, y: 0}, true
	}

	return point{}, false
}

// directionState maps a move letter to a nested direction state.
func directionState(group *states.DirectionsStatesDef, move string) string {
	switch move {
	case "U":
		return group.Up
	case "R":
		return group.Right
	case "D":
		return group.Bottom
	case "L":
		return group.Left
	}
	return ""
}

// legacyStateName maps old Moving* location states to direction states.
func legacyStateName(name string) string {
	return strings.NewReplacer(
		"MovingRight", "DirRight",
		"MovingLeft", "DirLeft",
		"MovingTop", "DirUp",
		"MovingBottom", "DirBottom",
	).Replace(name)
}

// derivedFeatures builds per-move board features used by the teacher policy.
func derivedFeatures(active map[string]bool) []float64 {
	pacR, pacC, ok := findCell(active, "Pacman")
	if !ok {
		return make([]float64, len(ModelMoves)*derivedPerMove)
	}

	var ghosts, rewards, walls [][2]int
	for state := range active {
		if _, _, ok := parseCell(state, "Ghost"); ok {
			r, c, _ := parseCell(state, "Ghost")
			ghosts = append(ghosts, [2]int{r, c})
		} else if r, c, ok := parseCell(state, "Reward"); ok {
			rewards = append(rewards, [2]int{r, c})
		} else if r, c, ok := parseCell(state, "Power"); ok {
			rewards = append(rewards, [2]int{r, c})
		} else if r, c, ok := parseCell(state, "Wall"); ok {
			walls = append(walls, [2]int{r, c})
		}
	}

	out := make([]float64, 0, len(ModelMoves)*derivedPerMove)
	for _, move := range ModelMoves {
		dx, dy, ok := moveDelta(move)
		if !ok {
			out = append(out, make([]float64, derivedPerMove)...)
			continue
		}
		r, c := pacR+dy, pacC+dx
		wall, reward, power, ghost := 0.0, 0.0, 0.0, 0.0
		for _, cell := range walls {
			if cell[0] == r && cell[1] == c {
				wall = 1
			}
		}
		for _, cell := range rewards {
			if cell[0] == r && cell[1] == c {
				reward = 1
			}
		}
		for state := range active {
			if rr, cc, ok := parseCell(state, "Power"); ok && rr == r && cc == c {
				power = 1
			}
		}
		for _, cell := range ghosts {
			if cell[0] == r && cell[1] == c {
				ghost = 1
			}
		}

		ghostDist := 20.0
		for _, cell := range ghosts {
			ghostDist = min(ghostDist, float64(absDiff(r, cell[0])+absDiff(c, cell[1])))
		}
		rewardDist := 30.0
		for _, cell := range rewards {
			rewardDist = min(rewardDist, float64(absDiff(r, cell[0])+absDiff(c, cell[1])))
		}

		out = append(out, wall, reward, power, ghost, ghostDist/20, rewardDist/30)
	}

	return out
}

// findCell returns the coordinates of the first active state with the suffix.
func findCell(active map[string]bool, suffix string) (int, int, bool) {
	for state := range active {
		if r, c, ok := parseCell(state, suffix); ok {
			return r, c, true
		}
	}

	return 0, 0, false
}

// parseCell parses a RowNColMSuffix state name.
func parseCell(state, suffix string) (int, int, bool) {
	if !strings.HasPrefix(state, "Row") || !strings.HasSuffix(state, suffix) {
		return 0, 0, false
	}
	mid := strings.TrimSuffix(strings.TrimPrefix(state, "Row"), suffix)
	parts := strings.Split(mid, "Col")
	if len(parts) != 2 {
		return 0, 0, false
	}
	r, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, false
	}
	c, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, false
	}

	return r, c, true
}

func accuracy(
	network *deep.Neural, samples []inference.LabeledSample,
) (float64, error) {
	correct := 0
	for _, sample := range samples {
		got, err := inference.PredictClassSparse(network, ModelMoves, sample.Sparse)
		if err != nil {
			return 0, err
		}
		if got == sample.Label {
			correct++
		}
	}

	return float64(correct) / float64(len(samples)), nil
}

// BestMove returns the highest-scoring legal move.
func (m *Model) BestMove(mach *am.Machine, legal []string,
	rng *rand.Rand,
) (string, error) {
	if len(legal) == 0 {
		return "", fmt.Errorf("no legal moves")
	}
	active := make(map[string]bool)
	for _, state := range mach.ActiveStates(nil) {
		active[state] = true
	}
	probs, err := m.Predict(active)
	if err != nil {
		return "", err
	}

	best := ""
	bestScore := -1.0
	var tied []string
	for _, move := range legal {
		moveIdx := slices.Index(m.Meta.Moves, move)
		if moveIdx == -1 || moveIdx >= len(probs) {
			return "", fmt.Errorf("unknown move %q", move)
		}
		score := probs[moveIdx]
		switch {
		case score > bestScore+1e-9:
			best, bestScore = move, score
			tied = []string{move}
		case score > bestScore-1e-9:
			tied = append(tied, move)
		}
	}
	if len(tied) > 1 {
		best = tied[rng.Intn(len(tied))]
	}

	return best, nil
}

// Predict returns move probabilities for a set of active states.
func (m *Model) Predict(active map[string]bool) ([]float64, error) {
	sp := &deep.Sparse{}
	for i, state := range m.Meta.Features {
		if active[state] || active[legacyStateName(state)] {
			sp.Idx = append(sp.Idx, int32(i))
			sp.Val = append(sp.Val, 1)
		}
	}
	if m.Meta.Derived {
		base := int32(len(m.Meta.Features))
		for k, v := range derivedFeatures(active) {
			if v != 0 {
				sp.Idx = append(sp.Idx, base+int32(k))
				sp.Val = append(sp.Val, v)
			}
		}
	}
	out, err := m.Network.PredictSparse(sp)
	if err != nil {
		return nil, err
	}
	if len(out) != len(m.Meta.Moves) {
		return nil, fmt.Errorf("unexpected model output size %d", len(out))
	}

	return out, nil
}

// Score returns the model probability of a move for a set of active states.
func (m *Model) Score(active map[string]bool, move string) (float64, error) {
	moveIdx := slices.Index(m.Meta.Moves, move)
	if moveIdx == -1 {
		return 0, fmt.Errorf("unknown move %q", move)
	}
	out, err := m.Predict(active)
	if err != nil {
		return 0, err
	}

	return out[moveIdx], nil
}

// SaveModel saves the network and metadata into a directory.
func (m *Model) SaveModel(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	network, err := m.Network.Marshal()
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "model.json"), network, 0o644); err != nil {
		return err
	}
	meta, err := json.MarshalIndent(m.Meta, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(dir, "model-meta.json"), meta, 0o644)
}

// LoadModel loads a model from a directory.
func LoadModel(dir string) (*Model, error) {
	networkJ, err := os.ReadFile(filepath.Join(dir, "model.json"))
	if err != nil {
		return nil, err
	}
	network, err := deep.Unmarshal(networkJ)
	if err != nil {
		return nil, err
	}
	metaJ, err := os.ReadFile(filepath.Join(dir, "model-meta.json"))
	if err != nil {
		return nil, err
	}
	var meta ModelMeta
	if err := json.Unmarshal(metaJ, &meta); err != nil {
		return nil, err
	}
	if meta.Version != ModelVersion {
		return nil, fmt.Errorf("unsupported model version %d", meta.Version)
	}
	wantInputs := len(meta.Features)
	if meta.Derived {
		wantInputs += len(meta.Moves) * derivedPerMove
	}
	if meta.Inputs != wantInputs {
		return nil, fmt.Errorf("model input size mismatch")
	}

	return &Model{Network: network, Meta: meta}, nil
}
