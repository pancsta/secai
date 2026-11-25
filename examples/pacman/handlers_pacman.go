package pacman

import (
	"context"
	"fmt"
	"os"
	"slices"
	"time"

	am "github.com/pancsta/asyncmachine-go/pkg/machine"
	"github.com/pancsta/cview"

	"github.com/gdamore/tcell/v2"

	sa "github.com/pancsta/secai/examples/pacman/schema"
	"github.com/pancsta/secai/examples/pacman/states"
	"github.com/pancsta/secai/shared"
)

var _ = ss.Start

// StartState builds the maze and starts the ghost ticker.
func (p *Pacman) StartState(e *am.Event) {
	// call the agent base handler
	p.AgentBase.StartState(e)

	if p.headless {
		return
	}

	p.table = cview.NewTable()
	p.table.SetBorders(false)
	p.table.SetSelectable(false, false)
	for y, row := range p.renderRows() {
		p.table.SetCell(y, 0, cview.NewTableCell(row))
	}

	p.subtitle = cview.NewTextView()
	p.subtitle.SetTextAlign(cview.AlignCenter)
	p.subtitle.SetText(p.subtitleText())

	p.app.SetInputCapture(p.onKey)
	p.app.SetRoot(p.layout(), true)

	ctx, cancel := context.WithCancel(p.mach.NewStateCtx(ss.Start))
	p.tickCancel = cancel
	go p.turnLoop(ctx)
}

// layout centers the 20x7 maze between a title and a help line.
func (p *Pacman) layout() cview.Primitive {
	title := cview.NewTextView()
	title.SetTextAlign(cview.AlignCenter)
	title.SetText("Pac-Man")

	p.help = cview.NewTextView()
	p.help.SetTextAlign(cview.AlignCenter)
	p.updateStatus()

	grid := cview.NewGrid()
	grid.SetBorders(false)
	grid.SetRows(0, 1, states.Rows, 2, 1, 0)
	grid.SetColumns(0, states.Cols, 0)
	grid.AddItem(title, 1, 0, 1, 3, 0, 0, false)
	grid.AddItem(p.table, 2, 1, 1, 1, 0, 0, true)
	grid.AddItem(p.subtitle, 3, 0, 1, 3, 0, 0, false)
	grid.AddItem(p.help, 4, 0, 1, 3, 0, 0, false)

	return grid
}

func (p *Pacman) onKey(e *tcell.EventKey) *tcell.EventKey {
	switch e.Key() {
	case tcell.KeyCtrlC:
		if p.app != nil {
			p.app.Stop()
		}
		return nil
	case tcell.KeyRune:
		if e.Rune() == 'q' || e.Rune() == 'Q' {
			if p.app != nil {
				p.app.Stop()
			}
			return nil
		}
	}
	if p.mach.Is1(ss.GameOver) || p.mach.Is1(ss.GameWon) {
		return nil
	}
	if e.Key() == tcell.KeyRune && (e.Rune() == 'a' || e.Rune() == 'A') {
		p.toggleAI()
		return nil
	}

	var dx, dy int
	var arrow string
	switch e.Key() {
	case tcell.KeyUp:
		arrow, dy = "↑", -1
	case tcell.KeyDown:
		arrow, dy = "↓", 1
	case tcell.KeyLeft:
		arrow, dx = "←", -1
	case tcell.KeyRight:
		arrow, dx = "→", 1
	default:
		return e
	}

	// save the direction for the next game tick
	p.inputMu.Lock()
	p.pendingArrow = arrow
	p.pendingDir = point{x: dx, y: dy}
	p.inputSeq++
	p.inputMu.Unlock()

	p.updateStatus()
	if p.app != nil {
		p.app.Draw(p.help)
	}

	return nil
}

// statusText returns the help line with the pending human move and AI mode.
func (p *Pacman) statusText() string {
	p.inputMu.Lock()
	next := p.pendingArrow
	p.inputMu.Unlock()

	aiState, action := "off", "enable AI"
	if p.mach.Is1(ss.AIPacman) {
		aiState, action = "on", "disable AI"
	}
	return fmt.Sprintf("Next: %s   AI: %s   Arrows: move   a: %s   q: quit",
		next, aiState, action)
}

func (p *Pacman) updateStatus() {
	if p.help == nil || p.mach.Is1(ss.GameOver) || p.mach.Is1(ss.GameWon) {
		return
	}
	if p.mach.Is1(ss.AIPacman) {
		p.help.SetTextColor(tcell.ColorYellow)
	} else {
		p.help.SetTextColor(tcell.ColorDefault)
	}
	p.help.SetText(p.statusText())
}

func (p *Pacman) refreshStatus() {
	if p.app == nil {
		return
	}
	p.updateStatus()
	go p.app.Draw(p.help)
}

// subtitleText returns the autopilot model and its average move time.
func (p *Pacman) subtitleText() string {
	return fmt.Sprintf("Model: %s\nAvg move: %s", p.modelLabel(), p.avgMove())
}

// modelLabel returns a display name for the active autopilot.
func (p *Pacman) modelLabel() string {
	switch p.autopilot {
	case AutopilotLLM:
		return p.providerModel("llm")
	case AutopilotSys1:
		return p.providerModel("sys1")
	case AutopilotStatesAll:
		return "go-deep states-all"
	case AutopilotStatesSimple:
		return "go-deep states-simple"
	}
	if p.model != nil {
		return "go-deep"
	}
	return "manual"
}

// providerModel returns the model of the first enabled provider with the tag.
func (p *Pacman) providerModel(tag string) string {
	for _, c := range p.AIs() {
		if c.Cfg().IsEnabled() && slices.Contains(c.Cfg().Tags, tag) {
			return c.Model()
		}
	}
	return "n/a"
}

// avgMove returns the average autopilot move time.
func (p *Pacman) avgMove() string {
	p.statsMu.Lock()
	defer p.statsMu.Unlock()
	if p.moveCount == 0 {
		return "n/a"
	}
	return fmt.Sprintf("%.3fs", p.moveTotal.Seconds()/float64(p.moveCount))
}

// recordMove records an autopilot move time and refreshes the subtitle.
func (p *Pacman) recordMove(d time.Duration) {
	p.statsMu.Lock()
	p.moveCount++
	p.moveTotal += d
	p.statsMu.Unlock()
	if p.app == nil || p.subtitle == nil {
		return
	}
	p.subtitle.SetText(p.subtitleText())
	go p.app.Draw(p.subtitle)
}

var _ = ss.AIPacman

// AIPacmanState refreshes the status bar when AI is enabled.
func (p *Pacman) AIPacmanState(e *am.Event) {
	p.refreshStatus()
}

// AIPacmanEnd refreshes the status bar when AI is disabled.
func (p *Pacman) AIPacmanEnd(e *am.Event) {
	p.refreshStatus()
}

// toggleAI enables or disables the LLM autopilot.
func (p *Pacman) toggleAI() {
	if p.mach.Is1(ss.AIPacman) {
		p.inputMu.Lock()
		p.pendingDir = point{}
		p.pendingArrow = ""
		p.inputMu.Unlock()
		p.mach.Remove1(ss.AIPacman, nil)
		p.mach.Remove1(ss.NextMove, nil)
		p.prependRedraw()
		return
	}
	if p.mach.Not1(ss.Ready) {
		// AI config not validated yet
		return
	}

	p.mach.Add1(ss.AIPacman, nil)
	p.prependRedraw()
}

// prependRedraw prepends a UI redraw so the status updates before queued game
// work.
func (p *Pacman) prependRedraw() {
	p.mach.PrependMut(&am.Mutation{
		Type:   am.MutationAdd,
		Called: p.mach.Index(am.S{ss.Refresh}),
	})
}

var _ = ss.Ready

// ReadyState starts the AI autopilot when configured.
func (p *Pacman) ReadyState(e *am.Event) {
	if p.autopilot == AutopilotOff || p.mach.Is1(ss.GameOver) ||
		p.mach.Is1(ss.GameWon) {
		return
	}
	// AutoPilot enables AIPacman on Init; respect a manual disable.
	if p.mach.Not1(ss.AIPacman) {
		return
	}

	if p.model == nil {
		if p.autopilot == AutopilotSys1 && p.pNextMoveS1 == nil {
			return
		}
		if p.autopilot != AutopilotSys1 && p.pNextMove == nil {
			return
		}
	}
}

var _ = ss.PacmanMove

// PacmanMoveState moves Pac-Man by one cell (tests and manual play).
func (p *Pacman) PacmanMoveState(e *am.Event) {
	defer p.mach.EvRemove1(e, ss.PacmanMove, nil)
	if p.mach.Is1(ss.GameOver) || p.mach.Is1(ss.GameWon) {
		return
	}
	args := am.ParseArgs[ADir](e.Args)
	if args == nil {
		return
	}
	p.eventMove(e, args.DX, args.DY, false)
	p.attackTurn(e)
}

var _ = ss.EventMove

// EventMoveState moves Pac-Man and the ghosts and recomputes all derived
// states in a single state.
func (p *Pacman) EventMoveState(e *am.Event) {
	if p.mach.Is1(ss.GameOver) || p.mach.Is1(ss.GameWon) {
		return
	}
	args := am.ParseArgs[AMove](e.Args)
	dx, dy := 0, 0
	if args != nil {
		dx, dy = args.DX, args.DY
		if args.Recalc {
			p.eventMove(e, 0, 0, false)
			return
		}
	}
	p.eventMove(e, dx, dy, true)
	p.attackTurn(e)
}

var _ = ss.GhostTick

// GhostTickState moves only the ghosts (tests and manual play).
func (p *Pacman) GhostTickState(e *am.Event) {
	defer p.mach.EvRemove1(e, ss.GhostTick, nil)
	if p.mach.Is1(ss.GameOver) || p.mach.Is1(ss.GameWon) {
		return
	}
	p.eventMove(e, 0, 0, true)
}

// ghostStep is a projected ghost move for one event.
type ghostStep struct {
	old  ghostCell
	pos  point
	dir  point
	gone bool
}

// eventMove projects actor moves, recomputes all derived states, then writes
// all actor cells with one remove and one add mutation.
func (p *Pacman) eventMove(e *am.Event, dx, dy int, moveGhosts bool) {
	r, c, ok := p.pacmanCell()
	pacAlive := ok

	pacFrom := point{x: c, y: r}
	pacTo := pacFrom
	deathCell := pacFrom
	atePower := false
	gameOver := false
	eaten := map[point]bool{}

	if pacAlive && (dx != 0 || dy != 0) {
		target := p.cellAt(r+dy, c+dx)
		if target != nil && p.mach.Not1(target.Wall) {
			if p.mach.Is1(target.Ghost) && p.mach.Not1(ss.PacmanAttack) {
				gameOver = true
			} else {
				pacTo = point{x: c + dx, y: r + dy}
				atePower = p.mach.Is1(target.Power)
				if p.mach.Is1(target.Ghost) {
					eaten[pacTo] = true
				}
			}
		}
	}

	steps := p.projectGhosts(eaten, moveGhosts)
	attack := p.mach.Is1(ss.PacmanAttack) || atePower
	pacCaught := false

	// resolve collisions from the projected positions
	if pacAlive {
		for i := range steps {
			g := &steps[i]
			if g.gone {
				continue
			}
			sameCell := g.pos == pacTo
			swap := g.old.r == pacTo.y && g.old.c == pacTo.x &&
				g.pos == pacFrom
			if !sameCell && !swap {
				continue
			}
			if attack {
				g.gone = true
			} else {
				gameOver = true
				deathCell = pacTo
				if sameCell {
					pacCaught = true
				}
			}
		}
	}

	// keep only ghosts which remain on the board
	var alive []ghostStep
	for _, g := range steps {
		if !g.gone {
			alive = append(alive, g)
		}
	}

	pacDir := point{}
	if pacTo != pacFrom {
		pacDir = point{x: dx, y: dy}
		p.pacDir = pacDir
	}
	derivedDir := pacDir
	if derivedDir == (point{}) {
		derivedDir = p.pacDir
	}
	derivedAdd, derivedRemove := p.derivedSets(pacTo, alive, attack,
		derivedDir, pacAlive && !pacCaught)

	// remove all actor cells first, then add the projected ones
	remove := p.activeActorCells().Add(derivedRemove)
	add := am.S{}
	if pacAlive && !pacCaught {
		add = append(add, p.cells[pacTo.y][pacTo.x].Pacman)
	}
	for _, g := range alive {
		add = append(add, p.cells[g.pos.y][g.pos.x].Ghost)
	}
	add = add.Add(derivedAdd).Add1(ss.Refresh)

	if len(remove) > 0 {
		p.mach.EvRemove(e, remove, nil)
	}
	p.mach.EvAdd(e, add, nil)

	// update registries for the next event
	if pacDir != (point{}) {
		p.pacDir = pacDir
	}
	ids := make(map[string]int, len(alive))
	dirs := make(map[int]point, len(alive))
	for _, g := range alive {
		cell := p.cells[g.pos.y][g.pos.x]
		ids[cell.Prefix()] = g.old.id
		dirs[g.old.id] = g.dir
	}
	p.ghostIDs = ids
	p.ghostDirs = dirs

	if atePower {
		p.startAttack(e)
	}
	if gameOver {
		p.deathCell = deathCell
		p.deathSet = true
		p.mach.EvAdd1(e, ss.GameOver, nil)
	}
}

// projectGhosts projects one ghost step from the pre-move board.
func (p *Pacman) projectGhosts(
	eaten map[point]bool, move bool,
) []ghostStep {
	ghosts := p.ghostCells()

	// repair missing IDs, so manually placed ghosts are never dropped
	used := make(map[int]bool, len(ghosts))
	for _, g := range ghosts {
		if g.id != 0 {
			used[g.id] = true
		}
	}
	nextID := 1
	for i := range ghosts {
		if ghosts[i].id != 0 {
			continue
		}
		for used[nextID] {
			nextID++
		}
		ghosts[i].id = nextID
		used[nextID] = true
	}

	occupied := make(map[point]bool, len(ghosts))
	byID := make(map[int]ghostCell, len(ghosts))
	for _, g := range ghosts {
		pos := point{x: g.c, y: g.r}
		if eaten[pos] {
			continue
		}
		occupied[pos] = true
		byID[g.id] = g
	}

	steps := make([]ghostStep, 0, len(byID))
	for id := 1; id <= ghostsNum; id++ {
		g, ok := byID[id]
		if !ok {
			continue
		}
		pos := point{x: g.c, y: g.r}
		dir := p.ghostDirs[id]
		if move {
			moves := p.ghostMoves(g.r, g.c, dir, true, occupied)
			if len(moves) == 0 {
				// dead end, reversing is the only option
				moves = p.ghostMoves(g.r, g.c, dir, false, occupied)
			}
			if len(moves) > 0 {
				next := moves[p.intN(len(moves))]
				dir = point{x: next.x - g.c, y: next.y - g.r}
				delete(occupied, pos)
				occupied[next] = true
				pos = next
			}
		}
		steps = append(steps, ghostStep{old: g, pos: pos, dir: dir})
	}

	return steps
}

// derivedSets computes the desired derived states from projected positions.
func (p *Pacman) derivedSets(
	pac point, ghosts []ghostStep, attack bool, pacDir point, pacAlive bool,
) (am.S, am.S) {
	var add, remove am.S
	collect := func(group, desired am.S) {
		add = add.Add(desired)
		remove = remove.Add(group.Sub(desired))
	}

	var pacLoc am.S
	if pacAlive {
		pacLoc = am.S{locState(ss.LocPacman, pac.y, pac.x)}
	}
	collect(ss.LocPacman.Names(), pacLoc)

	byID := make(map[int]ghostStep, len(ghosts))
	for _, g := range ghosts {
		byID[g.old.id] = g
	}
	locs := []*states.LocationMovesStatesDef{ss.LocGhost1, ss.LocGhost2}
	for i, loc := range locs {
		var desired am.S
		if g, ok := byID[i+1]; ok {
			desired = append(desired,
				locState(loc.LocationStatesDef, g.pos.y, g.pos.x))
			if suffix := locDirSuffix(g.dir); suffix != "" {
				desired = append(desired, loc.Prefix()+suffix)
			}
		}
		collect(loc.Names(), desired)
	}

	var proximity, possible, pellets, rewards, collision am.S
	if pacAlive {
		for _, g := range ghosts {
			dr, dc := g.pos.y-pac.y, g.pos.x-pac.x
			switch {
			case dr == 0 && dc == -1:
				proximity = append(proximity, ss.Ghost.Left)
			case dr == 0 && dc == 1:
				proximity = append(proximity, ss.Ghost.Right)
			case dr == -1 && dc == 0:
				proximity = append(proximity, ss.Ghost.Up)
			case dr == 1 && dc == 0:
				proximity = append(proximity, ss.Ghost.Bottom)
			}
			if absInt(dr)+absInt(dc) == 2 {
				proximity = append(proximity, ss.Ghost2FieldsAway)
			}
		}

		ghostSet := make(map[point]bool, len(ghosts))
		for _, g := range ghosts {
			ghostSet[g.pos] = true
		}
		possible = p.movesPossibleAt(pac, attack, ghostSet)

		for _, d := range moveDefs {
			target := p.cellAt(pac.y+d.dy, pac.x+d.dx)
			if target == nil {
				continue
			}
			suffix := dirSuffix(point{x: d.dx, y: d.dy})
			if suffix == "" {
				continue
			}
			if p.mach.Is1(target.Power) {
				pellets = append(pellets, ss.Pellet.Prefix()+suffix)
			}
			if p.mach.Is1(target.Reward) {
				rewards = append(rewards, ss.Reward.Prefix()+suffix)
			}
		}

		if pacDir != (point{}) {
			for _, g := range ghosts {
				if g.dir == (point{}) {
					continue
				}
				if p.collidesIn(pac, pacDir, g.pos, g.dir) {
					collision = am.S{ss.CollisionAhead}
					break
				}
			}
		}
	}

	collect(ss.Ghost.Names().Add1(ss.Ghost2FieldsAway), proximity)
	collect(ss.Possible.Names(), possible)
	collect(ss.Pellet.Names(), pellets)
	collect(ss.Reward.Names(), rewards)
	collect(am.S{ss.CollisionAhead}, collision)

	return add, remove
}

// movesPossibleAt returns legal one-step moves from a projected Pac-Man cell.
func (p *Pacman) movesPossibleAt(
	pac point, attack bool, ghosts map[point]bool,
) am.S {
	var out am.S
	for _, d := range moveDefs {
		target := p.cellAt(pac.y+d.dy, pac.x+d.dx)
		if target == nil || p.mach.Is1(target.Wall) {
			continue
		}
		pos := point{x: pac.x + d.dx, y: pac.y + d.dy}
		if !attack && ghosts[pos] {
			continue
		}
		out = append(out, directionState(ss.Possible, string(d.char)))
	}

	return out
}

// activeActorCells returns all currently active Pac-Man and ghost cells.
func (p *Pacman) activeActorCells() am.S {
	var out am.S
	for _, row := range p.cells {
		for _, cell := range row {
			if p.mach.Is1(cell.Pacman) {
				out = append(out, cell.Pacman)
			}
			if p.mach.Is1(cell.Ghost) {
				out = append(out, cell.Ghost)
			}
		}
	}

	return out
}

var _ = ss.Refresh

// RefreshState renders the current cell states into the cview table.
func (p *Pacman) RefreshState(e *am.Event) {
	if p.mach.Not1(ss.GameOver) && p.mach.Not1(ss.GameWon) && p.gameWon() {
		p.mach.EvAdd1(e, ss.GameWon, nil)
	}
	p.updateStatus()
	p.refreshBoard()
}

func (p *Pacman) refreshBoard() {
	if p.app == nil {
		return
	}
	p.updateRows(p.renderRows())
	// coalesce draws: a pending Draw reads the latest cells when it runs
	if p.drawPending.Swap(true) {
		return
	}
	go func() {
		defer p.drawPending.Store(false)
		p.app.Draw()
	}()
}

var _ = ss.GameOver

// GameOverState stops the game and freezes the board.
func (p *Pacman) GameOverState(e *am.Event) {
	p.endGame("GAME OVER   q: quit")
}

var _ = ss.GameWon

// GameWonState stops the game after all rewards are eaten.
func (p *Pacman) GameWonState(e *am.Event) {
	p.endGame("GAME WON   q: quit")
}

func (p *Pacman) endGame(msg string) {
	if p.tickCancel != nil {
		p.tickCancel()
	}

	if p.app == nil {
		return
	}
	rows := p.renderRows()
	p.updateRows(rows)
	p.help.SetTextColor(tcell.ColorDefault)
	p.help.SetText(msg)
	go p.app.Draw()

	if p.cfg.Pacman.DoneFile != "" {
		_ = os.WriteFile(p.cfg.Pacman.DoneFile, nil, 0o644)
	}
	if p.cfg.Pacman.ExitOnEnd {
		time.AfterFunc(3*time.Second, p.app.Stop)
	}
}

var _ = ss.PacmanAttack

// PacmanAttackState seeds the remaining attack moves.
func (p *Pacman) PacmanAttackState(e *am.Event) {
	if p.attackMoves <= 0 {
		p.attackMoves = p.attackMovesMax()
	}
}

// attackMovesMax returns the configured number of ghost-eating moves.
func (p *Pacman) attackMovesMax() int {
	if p.cfg.Pacman.AttackMoves > 0 {
		return p.cfg.Pacman.AttackMoves
	}
	return defaultAttackMoves
}

// startAttack starts or refreshes Pac-Man's attack mode.
func (p *Pacman) startAttack(e *am.Event) {
	p.attackMoves = p.attackMovesMax()
	if p.mach.Not1(ss.PacmanAttack) {
		p.mach.EvAdd1(e, ss.PacmanAttack, nil)
	}
}

// attackTurn consumes one attack move and ends the attack when it runs out.
func (p *Pacman) attackTurn(e *am.Event) {
	if p.attackMoves <= 0 {
		return
	}
	p.attackMoves--
	if p.attackMoves > 0 {
		return
	}
	// the attack may be pending from this very turn
	if p.mach.Is1(ss.PacmanAttack) || p.mach.WillBe1(ss.PacmanAttack) {
		p.mach.EvRemove1(e, ss.PacmanAttack, nil)
	}
}

func (p *Pacman) updateRows(rows []string) {
	for y, row := range rows {
		p.table.GetCell(y, 0).SetText(row)
	}
}

// turnLoop drives every game turn at TickModel (model) or Tick (manual/AI).
// It moves Pac-Man and the ghosts together via the Move state.
func (p *Pacman) turnLoop(ctx context.Context) {
	interval := p.tickInterval()
	p.LogDebug("turn loop", "interval", interval, "autopilot", p.autopilot)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if p.mach.Any1(ss.GameOver, ss.GameWon) {
			return
		}

		if p.mach.Not1(ss.AIPacman) {
			p.manualTurn()
			continue
		}

		if p.model != nil {
			moves := p.legalMoves()
			if len(moves) == 0 {
				// trapped: stay put, but let the ghosts take their turn
				if !p.mach.WillBe1(ss.EventMove) {
					p.mach.Add1(ss.EventMove, am.Pass(&AMove{}))
				}
				continue
			}
			start := time.Now()
			letter, err := p.model.BestMove(p.mach, moves, p.modelRng)
			p.recordMove(time.Since(start))
			if err != nil || letter == "" {
				continue
			}
			dx, dy, ok := moveDelta(letter)
			if !ok || p.mach.WillBe1(ss.EventMove) {
				continue
			}
			p.mach.Add1(ss.EventMove, am.Pass(&AMove{DX: dx, DY: dy}))
			p.LogDebug("model move", "letter", letter)
			continue
		}

		// LLM / System One decision via NextMove, after the queue settles
		<-p.mach.WhenQueueEnds()
		if p.mach.Is1(ss.NextMove) {
			continue // previous request still running
		}
		p.mach.Add1(ss.NextMove, nil)
	}
}

// manualTurn moves Pac-Man by the pending direction and the ghosts.
func (p *Pacman) manualTurn() bool {
	dir, seq := p.peekDir()
	beforeR, beforeC, hadPacman := p.pacmanCell()
	res := p.mach.Add1(ss.EventMove, am.Pass(&AMove{DX: dir.x, DY: dir.y}))
	<-p.mach.WhenQueue(res)
	afterR, afterC, hasPacman := p.pacmanCell()
	if hadPacman && hasPacman && (beforeR != afterR || beforeC != afterC) {
		p.clearPending(seq)
	}

	return !p.mach.Any1(ss.GameOver, ss.GameWon)
}

// tick advances manual gameplay by one turn.
func (p *Pacman) tick() {
	p.manualTurn()
}

// peekDir returns the pending direction and its input sequence.
func (p *Pacman) peekDir() (point, int) {
	p.inputMu.Lock()
	defer p.inputMu.Unlock()
	return p.pendingDir, p.inputSeq
}

// clearPending clears the pending move if no newer input arrived.
func (p *Pacman) clearPending(seq int) {
	p.inputMu.Lock()
	defer p.inputMu.Unlock()
	if p.inputSeq != seq {
		return
	}
	p.pendingDir = point{}
	p.pendingArrow = ""
}

// dirSuffix maps a direction to its state suffix.
func dirSuffix(dir point) string {
	switch {
	case dir.x == 1:
		return states.DirectionsStates.Right
	case dir.x == -1:
		return states.DirectionsStates.Left
	case dir.y == 1:
		return states.DirectionsStates.Bottom
	case dir.y == -1:
		return states.DirectionsStates.Up
	}
	return ""
}

// locDirSuffix maps a direction to a ghost location direction suffix.
func locDirSuffix(dir point) string {
	switch {
	case dir.x == 1:
		return states.LocationDirectionStates.DirRight
	case dir.x == -1:
		return states.LocationDirectionStates.DirLeft
	case dir.y == 1:
		return states.LocationDirectionStates.DirBottom
	case dir.y == -1:
		return states.LocationDirectionStates.DirUp
	}
	return ""
}

// locDirectionNames returns all nested direction states for a ghost location.
func locDirectionNames(loc am.States) am.S {
	return am.S{
		loc.Prefix() + states.LocationDirectionStates.DirUp,
		loc.Prefix() + states.LocationDirectionStates.DirRight,
		loc.Prefix() + states.LocationDirectionStates.DirBottom,
		loc.Prefix() + states.LocationDirectionStates.DirLeft,
	}
}

// collidesIn reports whether Pac-Man and a ghost would occupy the same cell or
// swap cells within two moves, continuing in their current directions.
func (p *Pacman) collidesIn(
	pac, pacDir, ghost, ghostDir point,
) bool {
	for range 2 {
		nextPac := p.stepPos(pac, pacDir)
		nextGhost := p.stepPos(ghost, ghostDir)
		switch {
		case nextPac == nextGhost:
			return true
		case nextPac == ghost && nextGhost == pac:
			return true
		}
		pac, ghost = nextPac, nextGhost
	}

	return false
}

// stepPos advances a position by one cell, stopping at walls.
func (p *Pacman) stepPos(pos, dir point) point {
	next := point{x: pos.x + dir.x, y: pos.y + dir.y}
	cell := p.cellAt(next.y, next.x)
	if cell == nil || p.mach.Is1(cell.Wall) {
		return pos
	}

	return next
}

var _ = ss.NextMove

// NextMoveState asks the configured backend for Pac-Man's next move and
// forwards it to Move together with the ghosts.
func (p *Pacman) NextMoveState(e *am.Event) {
	mach := p.mach
	if p.model == nil &&
		((p.autopilot == AutopilotSys1 && p.pNextMoveS1 == nil) ||
			(p.autopilot != AutopilotSys1 && p.pNextMove == nil)) {
		mach.EvRemove1(e, ss.NextMove, nil)
		mach.EvRemove1(e, ss.AIPacman, nil)
		return
	}

	// trapped: stay put, but let the ghosts take their turn
	if len(p.legalMoves()) == 0 {
		if !mach.WillBe1(ss.EventMove) {
			mach.EvAdd1(e, ss.EventMove, am.Pass(&AMove{}))
		}
		mach.EvRemove1(e, ss.NextMove, nil)
		return
	}

	ctx := mach.NewStateCtx(ss.NextMove, e)
	params := p.nextMoveParams()

	// unblock
	mach.Fork(ctx, e, func() {
		start := time.Now()
		move, err := p.nextMove(e, params)
		elapsed := time.Since(start)
		p.recordMove(elapsed)
		p.LogDebug("next move", "req", elapsed, "tick",
			p.tickInterval(), "model", p.model != nil)
		if ctx.Err() != nil {
			return // expired
		}
		if err != nil {
			mach.EvAddErrState(e, ss.ErrAI, err, nil)
			mach.EvRemove1(e, ss.NextMove, nil)
			return
		}

		move = p.avoidCollision(move)

		dx, dy, ok := parseNextMove(move)
		if !ok || p.mach.WillBe1(ss.EventMove) {
			mach.EvRemove1(e, ss.NextMove, nil)
			return
		}
		mach.EvAdd1(e, ss.EventMove, am.Pass(&AMove{DX: dx, DY: dy}))
		mach.EvRemove1(e, ss.NextMove, nil)
	})
}

// tickInterval returns the game tick interval, using TickModel while the local
// model drives Pac-Man.
func (p *Pacman) tickInterval() time.Duration {
	if p.model != nil && p.cfg.Pacman.TickModel > 0 {
		return p.cfg.Pacman.TickModel
	}

	return p.cfg.Pacman.Tick
}

const maxNextMoveOptions = 26

// nextMoveQuestions chunks all legal moves into choice questions.
func nextMoveQuestions(moves []string) map[string]shared.SystemOneQuestion {
	questions := make(map[string]shared.SystemOneQuestion)
	for i, chunk := 0, 0; i < len(moves); chunk++ {
		end := i + maxNextMoveOptions
		if end > len(moves) {
			end = len(moves)
		}
		// keep at least two options in the final question
		if len(moves)-end == 1 {
			end--
		}

		name := sa.NextMovesQuestion
		if chunk > 0 {
			name = fmt.Sprintf("%s_%d", sa.NextMovesQuestion, chunk)
		}
		options := make(map[string]*string, end-i)
		for _, move := range moves[i:end] {
			options[move] = nil
		}
		questions[name] = shared.NewSystemOneChoice(name,
			sa.NextMovesInstructions(end-i), options)
		i = end
	}

	return questions
}

// nextMoveDebug returns DB-only debug data for the System One prompt.
func (p *Pacman) nextMoveDebug() map[string]any {
	return map[string]any{"ascii_board": p.renderRows()}
}

// avoidCollision redirects a move into an adjacent ghost when a collision is
// predicted ahead and there is exactly one other legal move.
func (p *Pacman) avoidCollision(move string) string {
	if p.mach.Is1(ss.PacmanAttack) || p.mach.Not1(ss.CollisionAhead) {
		return move
	}
	dx, dy, ok := parseNextMove(move)
	if !ok {
		return move
	}
	chosen := dirLetter(dx, dy)
	ghostDir := directionState(ss.Ghost, chosen)
	if ghostDir == "" || p.mach.Not1(ghostDir) {
		return move
	}

	// the chosen move may leave the board towards a ghost, so only the
	// alternatives come from the legal set
	var alternatives []string
	for _, other := range p.legalMoves() {
		if other != chosen {
			alternatives = append(alternatives, other)
		}
	}
	if len(alternatives) != 1 {
		return move
	}
	word, ok := moveWord(alternatives[0][0])
	if !ok {
		return move
	}

	return word
}

// nextMove returns the next move from the configured prompt backend. The
// System One prompt receives the current params as its request state.
func (p *Pacman) nextMove(e *am.Event, params sa.ParamsNextMove) (string, error) {
	if p.model != nil {
		letter, err := p.model.BestMove(p.mach, p.legalMoves(), p.modelRng)
		if err != nil {
			return "", err
		}
		if letter == "" {
			return "", fmt.Errorf("%w: no model move", shared.ErrAI)
		}
		word, ok := moveWord(letter[0])
		if !ok {
			return "", fmt.Errorf("%w: invalid model move %q", shared.ErrAI,
				letter)
		}

		return word, nil
	}

	if p.autopilot == AutopilotSys1 {
		// request a single move every turn
		moves := p.legalMoves()
		if len(moves) == 0 {
			return "", fmt.Errorf("%w: no legal moves", shared.ErrAI)
		}
		if len(moves) == 1 {
			word, ok := moveWord(moves[0][0])
			if !ok {
				return "", fmt.Errorf("%w: invalid move %q", shared.ErrAI, moves[0])
			}
			return word, nil
		}

		p.pNextMoveS1Params.State = params
		p.pNextMoveS1Params.Debug = p.nextMoveDebug()
		p.pNextMoveS1Params.Questions = nextMoveQuestions(moves)
		// sys1 answers choice questions, so its output instruction is the
		// move-choice instruction instead of the LLM move result
		p.pNextMoveS1.Result = sa.NextMovesInstructions(len(moves))
		res, _, err := p.pNextMoveS1.Exec(e, p.pNextMoveS1Params, shared.PromptOpts{
			// TODO automate via TagSys1
			RequiredTags: []string{"sys1"},
		})
		if err != nil {
			return "", err
		}

		seq, ok := bestChoiceSequence(res.Answers)
		if !ok {
			return "", fmt.Errorf("%w: no move choice", shared.ErrAI)
		}
		word, ok := moveWord(seq[0])
		if !ok {
			return "", fmt.Errorf("%w: invalid move %q", shared.ErrAI, seq)
		}

		return word, nil
	}

	res, _, err := p.pNextMove.Exec(e, params, nil, shared.PromptOpts{
		RequiredTags: []string{"llm"},
	})
	if err != nil {
		return "", err
	}

	return res.Move, nil
}

// bestChoiceSequence returns the most probable move sequence across all choice
// questions.
func bestChoiceSequence(answers map[string]shared.SystemOneAnswer) (string, bool) {
	best := ""
	bestProb := -1.0

	for _, answer := range answers {
		for choice, prob := range answer.Probabilities {
			if prob > bestProb {
				best, bestProb = choice, prob
			}
		}
		if bestProb < 0 && answer.Choice != "" {
			best, bestProb = answer.Choice, 0
		}
	}

	return best, best != ""
}

// nextMoveParams builds the prompt params from the current board locations.
func (p *Pacman) nextMoveParams() sa.ParamsNextMove {
	return sa.ParamsNextMove{
		Board:  p.board(),
		Attack: p.mach.Is1(ss.PacmanAttack),
	}
}
