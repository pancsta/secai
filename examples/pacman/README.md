# Pac-Man

A cview Pac-Man TUI backed by an asyncmachine state machine. Pac-Man, ghosts,
walls, rewards, power pellets, locations, and legal moves are all states.

- arrows: move
- `a`: toggle autopilot
- `q`: quit

![](https://pancsta.github.io/assets/secai/pacman-autopilot-demo.gif)

## Quick start

```bash
cd examples/pacman

# creates config.kdl from config.tpl.kdl when missing
task run
```

Configure an AI provider in the `AI` section of `config.kdl` to use LLM or
System One autopilot.

## Tasks

All modes are available from `examples/pacman`:

```bash
task fetch-models    # fetch models + teacher data from the assets repo

task run             # manual TUI
task play-llm        # TUI + LLM autopilot
task play-sys1       # TUI + System One autopilot
task play-states-all     # TUI + states-all model
task play-states-simple  # TUI + states-simple model

task sim-random      # record random games
task sim-sys1        # record System One games
task sim-greedy      # record greedy teacher games
task sim-greedy2     # record additional greedy teacher games
task sim-states-all     # evaluate states-all model
task sim-states-simple  # evaluate states-simple model

task train-states-all     # train states-all model
task train-states-simple  # train states-simple model
task eval                 # short states-all model evaluation

task autopilot-demo        # run all 4 autopilots side by side in tmux
task autopilot-demo-record # record the 4 autopilots to a GIF
```

Tasks accept overrides, for example:

```bash
task sim-states-all GAMES=12 WORKERS=12 MAX_MOVES=400 SEED=100
task autopilot-demo-record MAX_SECS=15
```

The TUI autopilot is selected on the command line:

```bash
go run ./cmd --autopilot states-all
go run ./cmd --autopilot states-simple
go run ./cmd --autopilot sys1
go run ./cmd --autopilot llm
```

## Autopilot demo

`task autopilot-demo` runs the four autopilots side by side in a tmux session.
Each pane plays one game and shows its model and average move time:

- `llm` — provider tagged `llm`
- `sys1` — provider tagged `sys1`
- `states-all` — local all-states model
- `states-simple` — local simple model

`task autopilot-demo-record` records up to 30 seconds (`MAX_SECS`) and writes
`assets/secai/pacman-autopilot-demo.gif` (assets is a local symlink). Each pane
uses its own agent dir under `tmp-pacman-demo/`.

Requirements: `tmux` and `asciinema`; `agg` is downloaded automatically.

## State machine

The game is a single machine with nested cell schemas:

- `RowNColM{Wall,Reward,Power,Space,Pacman,Ghost}`
- `LocPacman*`, `LocGhost1*`, `LocGhost2*`
- `Ghost{Up,Right,Bottom,Left}`, `Ghost2FieldsAway`
- `CollisionAhead`
- `Possible{Up,Right,Bottom,Left}`
- `Pellet{Up,Right,Bottom,Left}`
- `Reward{Up,Right,Bottom,Left}`
- `LocGhost*Dir{Up,Right,Bottom,Left}`
- `PacmanAttack`, `GameOver`, `GameWon`

`EventMove` updates locations, ghost proximity, collision prediction, legal
moves, and adjacent pellet/reward directions after every turn, all in one
state. A single `EventMove` moves Pac-Man and the ghosts together.

`CollisionAhead` is set when Pac-Man and a ghost, both continuing in their last
move directions, would occupy the same cell or swap cells within two moves. When
it is active and the AI picks the move towards the adjacent `Ghost.*` direction,
the move is redirected to the only remaining legal move (unless `PacmanAttack`
is active, so ghosts can still be eaten).

## Models

Two local models are trained from the same greedy-teacher data. Model files and
teacher data are large, so they live in the assets repo and are fetched with
`task fetch-models` (model/data tasks do this automatically).

| | States-all model | States-simple model |
|---|---|---|
| Directory | `testdata/inference/states-all` | `testdata/inference/states-simple` |
| Task | `task play-states-all` | `task play-states-simple` |
| Inputs | 920 | 56 |
| State features | 896 | 56 |
| Derived per-move features | 24 | 0 |
| Cell states (`Row*`) | yes | no |
| Hidden layer | 128 | 64 |
| Iterations | 100 | 80 |
| Training samples | 75,336 | 75,336 |
| Validation samples | 18,161 | 18,161 |
| Train accuracy | 0.925 | 0.885 |
| Validation accuracy | 0.910 | 0.878 |

The states-all model sees all game states: every cell kind (wall, space, reward,
power, Pac-Man, ghost), all location and direction groups, legal moves,
pellet/reward directions, ghost proximity, collision prediction, attack, and
terminal states. New game states are picked up automatically, while flow, AI
control, agent, and UI states are excluded. The states-simple model only sees
sector locations, adjacent pellet/reward directions, ghost proximity, collision
prediction, and legal moves.

## Benchmarks

Environment: Go 1.27.4, `GOEXPERIMENT=simd`, 12-core systemd CPU quota, AMD
Ryzen AI 9 HX 370.

### Inference

Measured with:

```bash
GOEXPERIMENT=simd go test ./examples/pacman \
  -run '^$' -bench 'BenchmarkStates' -benchmem -count=3 -cpu=12
```

| Model | Operation | ns/op | allocs/op |
|---|---:|---:|---:|
| States-all | `Predict` | 1,090,000 | 12,578 |
| States-all | `BestMove` | 1,140,000 | 12,591 |
| States-simple | `Predict` | 73,000 | 890 |
| States-simple | `BestMove` | 95,000 | 903 |

The states-all model is roughly 15x slower per decision because it evaluates 896
state features plus 24 derived board features. The states-simple model is compact
enough for a much cheaper forward pass.

### Training

Measured with `GOEXPERIMENT=simd` and a 12-core systemd CPU quota. Times are
wall clock; RSS is the maximum resident set.

| Model | Wall time | Max RSS | Model file |
|---|---:|---:|---:|
| States-all | 283 s | 955 MB | 2.3 MB |
| States-simple | 46 s | 525 MB | 75 KB |

Reproduce:

```bash
task fetch-models
GOEXPERIMENT=simd go build -o /tmp/pacman-train ./cmd/train

GOEXPERIMENT=simd /tmp/pacman-train --policies greedy \
  --features states-all \
  --data testdata/inference/greedy.jsonl.gz,testdata/inference/greedy2.jsonl.gz \
  --hidden 128 --iterations 100 \
  --out /tmp/model-states-all

GOEXPERIMENT=simd /tmp/pacman-train --policies greedy --features states-simple \
  --data testdata/inference/greedy.jsonl.gz,testdata/inference/greedy2.jsonl.gz \
  --hidden 64 --iterations 80 \
  --out /tmp/model-states-simple
```

### End-to-end evaluation

12 games per model, seed 100, 12 workers, max 400 moves:

```bash
task sim-states-all GAMES=12 WORKERS=12 MAX_MOVES=400 SEED=100
task sim-states-simple GAMES=12 WORKERS=12 MAX_MOVES=400 SEED=100
```

| Model | Wins | Losses | Timeouts | Win rate | Moves | Rewards | Powers | Ghosts |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| States-all | 6 | 4 | 2 | 50% | 855 | 482 | 18 | 6 |
| States-simple | 5 | 6 | 1 | 42% | 1006 | 542 | 20 | 6 |

The states-all model wins more games and needs fewer moves per win. The
states-simple model now collects most rewards but gets caught more often and
times out on long routes.

## Training data

Recorded games are gzipped JSONL in `testdata/inference/` (the two greedy files
are fetched from the assets repo):

| File | Games | Description |
|---|---:|---|
| `random.jsonl.gz` | 40 | random-move exploration |
| `sys1.jsonl.gz` | 10 | System One decisions |
| `greedy.jsonl.gz` | 500 | greedy safety teacher |
| `greedy2.jsonl.gz` | 500 | additional greedy teacher games |

Each game record stores moves, legal moves, active state indexes, immediate
gains, and aggregate metrics: move count, rewards eaten, powers eaten, ghosts
eaten, and result. The data is reusable for later models. Teacher games are
recorded with the move-based power pellets (10 attack moves).

`random.jsonl.gz` and `sys1.jsonl.gz` predate the single-turn `EventMove`
recordings and use an older state list; training uses the two greedy files.

## Notes

- `config.kdl` is local and gitignored; it is created from `config.tpl.kdl` on
  first run.
- The states-all model is the default for `task play-states-all`,
  `task sim-states-all`, and `task train-states-all`.
- The states-simple model is selected with `task play-states-simple`,
  `task sim-states-simple`, and `task train-states-simple`.
- Model demos run faster: `Pacman.TickModel` (default `0.1s`) is used while the
  local model drives Pac-Man, while LLM and System One autopilots use
  `Pacman.Tick` (default `500ms`). One `EventMove` state moves Pac-Man and the
  ghosts and recomputes all derived states.
- Training uses sparse inputs and the `GOEXPERIMENT=simd` path from the
  Taskfile.
