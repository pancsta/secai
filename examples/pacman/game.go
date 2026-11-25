package pacman

import (
	"strings"
	"time"

	am "github.com/pancsta/asyncmachine-go/pkg/machine"

	sa "github.com/pancsta/secai/examples/pacman/schema"
	"github.com/pancsta/secai/examples/pacman/states"
)

const (
	wallChar       = '#'
	attackWallChar = '!'
	dotChar        = '.'
	pelletChar     = 'o'
	emptyChar      = ' '
	pacmanChar     = 'P'
	attackChar     = 'A'
	ghostChar      = 'G'
	deadChar       = 'X'

	// ghostsNum is the number of stable ghosts, matching LocGhost1/2.
	ghostsNum = 2
)

// level is the Berkeley CS188 smallClassic layout from pacman_game.gif, with
// all walls using the same sign. P is Pac-Man, G are the two ghosts.
var level = []string{
	"####################",
	"#......#G  G#......#",
	"#.##...##  ##...##.#",
	"#.#o.#........#.o#.#",
	"#.##.#.######.#.##.#",
	"#........P.........#",
	"####################",
}

type point struct {
	x int
	y int
}

type moveDef struct {
	char byte
	dx   int
	dy   int
}

var moveDefs = [...]moveDef{
	{'U', 0, -1},
	{'D', 0, 1},
	{'L', -1, 0},
	{'R', 1, 0},
}

type ghostCell struct {
	id   int
	r    int
	c    int
	cell *states.CellStatesDef
}

// APrefix is the args prefix, set from config.
var APrefix = "pacman"

// Args is shared args for all Pac-Man states.
type Args struct {
	am.ArgsBase
}

func (Args) ArgsPrefix() string {
	return APrefix
}

type ADir struct {
	Args

	DX int `log:"dx"`
	DY int `log:"dy"`
}

func (ADir) ArgsState() string {
	return ss.PacmanMove
}

// AMove is the args of a full turn, moving Pac-Man and the ghosts.
type AMove struct {
	Args

	DX int `log:"dx"`
	DY int `log:"dy"`
	// Recalc only recomputes derived states without moving the actors.
	Recalc bool
}

func (AMove) ArgsState() string {
	return ss.EventMove
}

// addLevel adds the initial cell states for the hardcoded level.
func (p *Pacman) addLevel() am.Result {
	p.ghostIDs = map[string]int{}
	p.ghostDirs = map[int]point{}
	p.pacDir = point{}
	var added am.S
	var ghostID int

	for r, row := range level {
		for c, ch := range row {
			cell := p.cells[r][c]
			switch ch {
			case wallChar:
				added = append(added, cell.Wall)
			case dotChar:
				added = append(added, cell.Space, cell.Reward)
			case pelletChar:
				added = append(added, cell.Space, cell.Power)
			case pacmanChar:
				added = append(added, cell.Space, cell.Pacman)
			case ghostChar:
				ghostID++
				p.ghostIDs[cell.Prefix()] = ghostID
				added = append(added, cell.Space, cell.Ghost)
			default:
				added = append(added, cell.Space)
			}
		}
	}

	return p.mach.Add(added, nil)
}

// initLocations calculates the initial locations, proximity, and possible
// moves via a zero-direction EventMove.
func (p *Pacman) initLocations() {
	p.mach.Add1(ss.EventMove, am.Pass(&AMove{Recalc: true}))
	<-p.mach.WhenQueueEnds()
}

// cellAt returns the cell at the 0-based row and column.
func (p *Pacman) cellAt(r, c int) *states.CellStatesDef {
	if r < 0 || r >= len(p.cells) || c < 0 || c >= len(p.cells[r]) {
		return nil
	}

	return p.cells[r][c]
}

// pacmanCell returns the 0-based position of Pac-Man.
func (p *Pacman) pacmanCell() (int, int, bool) {
	for r, row := range p.cells {
		for c, cell := range row {
			if p.mach.Is1(cell.Pacman) {
				return r, c, true
			}
		}
	}

	return 0, 0, false
}

// legalMoves returns the legal one-step Pac-Man moves.
func (p *Pacman) legalMoves() []string {
	return p.legalMovesBy(p.mach.Is1)
}

// legalMovesBy returns the legal one-step Pac-Man moves for a state predicate.
func (p *Pacman) legalMovesBy(isActive func(string) bool) []string {
	var r, c int
	var ok bool
	for row, cells := range p.cells {
		for col, cell := range cells {
			if isActive(cell.Pacman) {
				r, c, ok = row, col, true
				break
			}
		}
		if ok {
			break
		}
	}
	if !ok {
		return nil
	}
	attack := isActive(ss.PacmanAttack)

	var moves []string
	for _, d := range moveDefs {
		target := p.cellAt(r+d.dy, c+d.dx)
		if target == nil || isActive(target.Wall) {
			continue
		}
		if !attack && isActive(target.Ghost) {
			continue
		}
		moves = append(moves, string(d.char))
	}

	return moves
}

// gameStateNames returns all game states which need to be reset between games.
func (p *Pacman) gameStateNames() am.S {
	var names am.S
	for _, row := range p.cells {
		for _, cell := range row {
			names = append(names, cell.Wall, cell.Space, cell.Reward, cell.Power,
				cell.Pacman, cell.Ghost)
		}
	}
	names = append(names, ss.LocPacman.Names()...)
	names = append(names, ss.LocGhost1.Names()...)
	names = append(names, ss.LocGhost2.Names()...)
	names = append(names, ss.Ghost.Names()...)
	names = append(names, ss.Possible.Names()...)
	names = append(names, ss.Pellet.Names()...)
	names = append(names, ss.Reward.Names()...)
	names = append(names, ss.Ghost2FieldsAway)
	names = append(names, ss.CollisionAhead)
	names = append(names, ss.PacmanMove, ss.EventMove, ss.GhostTick, ss.Refresh,
		ss.GameOver, ss.GameWon, ss.PacmanAttack, ss.NextMove, ss.AIPacman)

	return names
}

// resetGame clears the board and all game states for a new game.
func (p *Pacman) resetGame() {
	p.attackMoves = 0
	p.deathCell = point{}
	p.deathSet = false

	res := p.mach.Remove(p.gameStateNames(), nil)
	<-p.mach.WhenQueue(res)

	p.inputMu.Lock()
	p.pendingArrow = ""
	p.pendingDir = point{}
	p.inputSeq++
	p.inputMu.Unlock()

	res = p.addLevel()
	<-p.mach.WhenQueue(res)
	p.initLocations()
}

// legalPaths returns all legal Pac-Man move sequences of the given length.
// Walls are always excluded. Ghost cells are excluded unless Pac-Man is
// attacking.
func (p *Pacman) legalPaths(steps int) []string {
	r, c, ok := p.pacmanCell()
	if !ok {
		return nil
	}
	attack := p.mach.Is1(ss.PacmanAttack)

	var paths []string
	var walk func(r, c, depth int, path []byte)
	walk = func(r, c, depth int, path []byte) {
		if depth == steps {
			paths = append(paths, string(path))
			return
		}

		for _, d := range moveDefs {
			nr, nc := r+d.dy, c+d.dx
			cell := p.cellAt(nr, nc)
			if cell == nil || p.mach.Is1(cell.Wall) {
				continue
			}
			if !attack && p.mach.Is1(cell.Ghost) {
				continue
			}
			walk(nr, nc, depth+1, append(path, d.char))
		}
	}
	walk(r, c, 0, nil)

	return paths
}

// moveWord maps a sequence letter to the prompt's full move name.
func moveWord(ch byte) (string, bool) {
	switch ch {
	case 'U':
		return "up", true
	case 'D':
		return "down", true
	case 'L':
		return "left", true
	case 'R':
		return "right", true
	}

	return "", false
}

// splitMoves splits a move sequence into individual letters.
func splitMoves(seq string) []string {
	moves := make([]string, len(seq))
	for i := range seq {
		moves[i] = string(seq[i])
	}

	return moves
}

// ghostCells returns all cells with an active ghost.
func (p *Pacman) ghostCells() []ghostCell {
	var ghosts []ghostCell

	for r, row := range p.cells {
		for c, cell := range row {
			if p.mach.Is1(cell.Ghost) {
				ghosts = append(ghosts, ghostCell{
					id:   p.ghostIDs[cell.Prefix()],
					r:    r,
					c:    c,
					cell: cell,
				})
			}
		}
	}

	return ghosts
}

// ghostMoves returns the walkable neighbours of a ghost, optionally excluding
// the reverse of its current direction. occupied blocks other ghosts, but not
// Pac-Man, so a ghost can catch him.
func (p *Pacman) ghostMoves(
	r, c int, dir point, excludeReverse bool, occupied map[point]bool,
) []point {
	dirs := [...]point{{0, -1}, {0, 1}, {-1, 0}, {1, 0}}
	reverse := point{x: -dir.x, y: -dir.y}
	moves := make([]point, 0, len(dirs))

	for _, d := range dirs {
		if excludeReverse && dir != (point{}) && d == reverse {
			continue
		}
		nr, nc := r+d.y, c+d.x
		target := p.cellAt(nr, nc)
		if target == nil || p.mach.Is1(target.Wall) {
			continue
		}
		next := point{x: nc, y: nr}
		if occupied[next] {
			continue
		}
		moves = append(moves, next)
	}

	return moves
}

// renderRows renders the maze from the cell states.
func (p *Pacman) renderRows() []string {
	rows := make([]string, len(p.cells))
	attack := p.mach.Is1(ss.PacmanAttack)
	dead := p.mach.Is1(ss.GameOver) && p.deathSet
	pac := byte(pacmanChar)
	if attack {
		pac = attackChar
	}

	for r, row := range p.cells {
		b := make([]byte, len(row))
		for c, cell := range row {
			switch {
			case dead && r == p.deathCell.y && c == p.deathCell.x:
				b[c] = deadChar
			case p.mach.Is1(cell.Pacman):
				b[c] = pac
			case p.mach.Is1(cell.Ghost):
				b[c] = ghostChar
			case p.mach.Is1(cell.Wall):
				if attack && (r == 0 || r == len(p.cells)-1 ||
					c == 0 || c == len(row)-1) {
					b[c] = attackWallChar
				} else {
					b[c] = wallChar
				}
			case p.mach.Is1(cell.Power):
				b[c] = pelletChar
			case p.mach.Is1(cell.Reward):
				b[c] = dotChar
			default:
				b[c] = emptyChar
			}
		}
		rows[r] = string(b)
	}

	return rows
}

// board returns the current board locations grouped by kind.
func (p *Pacman) board() sa.Board {
	b := sa.NewBoard(states.Rows, states.Cols)
	for r, row := range p.cells {
		for c, cell := range row {
			switch {
			case p.mach.Is1(cell.Pacman):
				b.Pacman = append(b.Pacman, [2]int{r, c})
			case p.mach.Is1(cell.Ghost):
				b.Ghost = append(b.Ghost, [2]int{r, c})
				dir := ""
				if id, ok := p.ghostIDs[cell.Prefix()]; ok {
					dir = dirWord(p.ghostDirs[id])
				}
				b.GhostDirs = append(b.GhostDirs, sa.GhostDir{
					Pos: [2]int{r, c},
					Dir: dir,
				})
			case p.mach.Is1(cell.Wall):
				b.Wall = append(b.Wall, [2]int{r, c})
			case p.mach.Is1(cell.Power):
				b.Power = append(b.Power, [2]int{r, c})
			case p.mach.Is1(cell.Reward):
				b.Reward = append(b.Reward, [2]int{r, c})
			}
		}
	}
	return b
}

// dirWord maps a direction to a prompt word.
func dirWord(dir point) string {
	switch {
	case dir.y == -1:
		return "up"
	case dir.y == 1:
		return "down"
	case dir.x == 1:
		return "right"
	case dir.x == -1:
		return "left"
	}

	return ""
}

// rewardsLeft reports whether any rewards or power pellets remain.
func (p *Pacman) rewardsLeft() bool {
	for _, row := range p.cells {
		for _, cell := range row {
			if p.mach.Is1(cell.Reward) || p.mach.Is1(cell.Power) {
				return true
			}
		}
	}
	return false
}

// gameWon is true when all rewards are gone or all ghosts are eaten.
func (p *Pacman) gameWon() bool {
	return !p.rewardsLeft() || len(p.ghostCells()) == 0
}

// absInt returns the absolute value of n.
func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// ghostDelay returns the remaining ghost interval after deducting the AI
// request time.
func ghostDelay(interval, reqTime time.Duration) time.Duration {
	if reqTime >= interval {
		return 0
	}
	return interval - reqTime
}

// locState maps a 0-based cell position to one of the 9 board sectors.
func locState(loc *states.LocationStatesDef, r, c int) string {
	sectors := [3][3]string{
		{loc.TopLeft, loc.TopCenter, loc.TopRight},
		{loc.Left, loc.Center, loc.Right},
		{loc.BottomLeft, loc.BottomCenter, loc.BottomRight},
	}
	return sectors[r*3/states.Rows][c*3/states.Cols]
}

// locationNames returns the 9 sector states of a location group, excluding
// direction states.
func locationNames(loc am.States) am.S {
	return loc.Names().Sub(locDirectionNames(loc))
}

// ghostPositions returns stable ghost IDs mapped to their current cell
// positions, based on the identity registry.
func (p *Pacman) ghostPositions() map[int]point {
	positions := make(map[int]point, len(p.ghostIDs))
	for r, row := range p.cells {
		for c, cell := range row {
			if id, ok := p.ghostIDs[cell.Prefix()]; ok {
				positions[id] = point{x: c, y: r}
			}
		}
	}
	return positions
}

// parseNextMove maps a prompt result to a Pac-Man direction.
func parseNextMove(move string) (dx, dy int, ok bool) {
	switch strings.ToLower(strings.TrimSpace(move)) {
	case "up":
		return 0, -1, true
	case "down":
		return 0, 1, true
	case "left":
		return -1, 0, true
	case "right":
		return 1, 0, true
	}
	return 0, 0, false
}
