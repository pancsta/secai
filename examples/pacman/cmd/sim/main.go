// Command sim records headless Pac-Man games for model training.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"sync"
	"syscall"
	"time"

	"dario.cat/mergo"
	"github.com/alexflint/go-arg"
	"github.com/joho/godotenv"
	"github.com/sblinch/kdl-go"

	"github.com/pancsta/secai/examples/pacman"
	"github.com/pancsta/secai/shared"
)

func init() {
	if os.Getenv(shared.EnvNoDotEnv) == "" {
		_ = godotenv.Load()
	}
}

type CLI struct {
	Policy      string `arg:"--policy" default:"random" help:"random, sys1, or model"`
	Games       int    `arg:"-g,--games" help:"number of games (default per policy)"`
	Seed        int64  `arg:"--seed" default:"1"`
	MaxMoves    int    `arg:"--max-moves" default:"300"`
	AttackMoves int    `arg:"--attack-moves" default:"10"`
	Timeout     int    `arg:"--timeout" default:"120" help:"per-game sys1 timeout in seconds"`
	Out         string `arg:"--out" help:"output JSONL dataset"`
	Model       string `arg:"--model" help:"model directory for --policy=model"`
	Config      string `arg:"-c,--config,env:SECAI_CONFIG" default:"config.kdl"`
	Workers     int    `arg:"--workers" help:"parallel games for random/model (default 4)"`
}

func main() {
	cli := &CLI{}
	arg.MustParse(cli)

	ctx, cancel := signal.NotifyContext(context.Background(),
		syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	policy := cli.Policy
	games := cli.Games
	switch policy {
	case pacman.PolicyRandom:
		if games == 0 {
			games = 200
		}
	case pacman.PolicySys1:
		if games == 0 {
			games = 20
		}
	case pacman.PolicyGreedy:
		if games == 0 {
			games = 20
		}
	case pacman.PolicyModel:
		if games == 0 {
			games = 100
		}
		if cli.Model == "" {
			fmt.Fprintln(os.Stderr, "--model is required for --policy=model")
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "unknown policy %q\n", policy)
		os.Exit(1)
	}
	if cli.Out == "" {
		cli.Out = fmt.Sprintf("testdata/inference/%s.jsonl", policy)
	}

	var sim *pacman.Sim
	var err error
	switch policy {
	case pacman.PolicySys1:
		cfg, cfgErr := loadConfig(cli.Config)
		if cfgErr != nil {
			fatal(cfgErr)
		}
		cfg.Pacman.Tick = time.Millisecond
		cfg.Agent.Dir = "tmp-pacman-sim"
		cfg.Debug.DBGAddr = ""
		cfg.Debug.REPL = false
		cfg.Agent.Log.AI = false
		sim, err = pacman.NewSys1Sim(ctx, cfg, time.Duration(cli.Timeout)*time.Second)
	default:
		sim, err = pacman.NewBareSim(ctx)
	}
	if err != nil {
		fatal(err)
	}
	defer sim.Dispose()
	attackMoves := cli.AttackMoves
	sim.SetAttackMoves(attackMoves)

	var model *pacman.Model
	if policy == pacman.PolicyModel {
		model, err = pacman.LoadModel(cli.Model)
		if err != nil {
			fatal(err)
		}
	}

	ds := &pacman.Dataset{States: sim.States()}
	if policy == pacman.PolicySys1 || games == 1 {
		for i := range games {
			if ctx.Err() != nil {
				break
			}
			game, playErr := playGame(ctx, sim, model, policy, cli, i)
			if playErr != nil {
				fatal(playErr)
			}
			ds.Games = append(ds.Games, game)
			printGame(policy, i, games, game)
		}
	} else {
		workers := cli.Workers
		if workers == 0 {
			workers = min(runtime.NumCPU(), 4)
		}
		workers = min(workers, games)
		sims := []*pacman.Sim{sim}
		for i := 1; i < workers; i++ {
			workerSim, err := pacman.NewBareSim(ctx)
			if err != nil {
				fatal(err)
			}
			workerSim.SetAttackMoves(attackMoves)
			sims = append(sims, workerSim)
			defer workerSim.Dispose()
		}

		jobs := make(chan int)
		results := make(chan gameResult, games)
		var wg sync.WaitGroup
		for _, workerSim := range sims {
			wg.Add(1)
			go func(workerSim *pacman.Sim) {
				defer wg.Done()
				for i := range jobs {
					game, playErr := playGame(ctx, workerSim, model, policy,
						cli, i)
					results <- gameResult{idx: i, game: game, err: playErr}
				}
			}(workerSim)
		}
		go func() {
			for i := range games {
				jobs <- i
			}
			close(jobs)
			wg.Wait()
			close(results)
		}()

		ordered := make([]gameResult, games)
		for res := range results {
			ordered[res.idx] = res
			printGame(policy, res.idx, games, res.game)
		}
		for _, res := range ordered {
			if res.err != nil {
				fatal(res.err)
			}
			ds.Games = append(ds.Games, res.game)
		}
	}

	if err := pacman.WriteDataset(cli.Out, ds); err != nil {
		fatal(err)
	}
	summary := pacman.Summarize(ds.Games)
	summaryJ, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		fatal(err)
	}
	fmt.Printf("%s\n", summaryJ)
	fmt.Fprintf(os.Stderr, "dataset: %s\n", cli.Out)
}

type gameResult struct {
	idx  int
	game pacman.GameRecord
	err  error
}

func playGame(
	ctx context.Context, sim *pacman.Sim, model *pacman.Model, policy string,
	cli *CLI, i int,
) (pacman.GameRecord, error) {
	seed := cli.Seed + int64(i)
	switch policy {
	case pacman.PolicyRandom:
		return sim.PlayRandom(seed, cli.MaxMoves)
	case pacman.PolicySys1:
		return sim.PlaySys1(fmt.Sprintf("sys1-%d", i), seed, cli.MaxMoves,
			time.Duration(cli.Timeout)*time.Second)
	case pacman.PolicyGreedy:
		return sim.PlayGreedy(seed, cli.MaxMoves)
	case pacman.PolicyModel:
		return sim.PlayModel(model, seed, cli.MaxMoves)
	}

	return pacman.GameRecord{}, fmt.Errorf("unknown policy %q", policy)
}

func printGame(policy string, i, games int, game pacman.GameRecord) {
	fmt.Fprintf(os.Stderr, "%s game %d/%d: %s moves=%d rewards=%d powers=%d ghosts=%d\n",
		policy, i+1, games, game.Metrics.Result, game.Metrics.Moves,
		game.Metrics.Rewards, game.Metrics.Powers, game.Metrics.Ghosts)
}

func loadConfig(path string) (*pacman.Config, error) {
	cfg := pacman.ConfigDefault()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var user pacman.Config
	if err := kdl.Unmarshal(data, &user); err != nil {
		return nil, fmt.Errorf("config format: %w", err)
	}
	if err := mergo.Merge(&cfg, user, mergo.WithOverride); err != nil {
		return nil, err
	}
	cfg.File = path

	return &cfg, nil
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
