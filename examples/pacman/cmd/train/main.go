// Command train trains a local Pac-Man move model from recorded games.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/alexflint/go-arg"

	"github.com/pancsta/secai/examples/pacman"
)

type CLI struct {
	Data       string `arg:"--data" default:"testdata/inference/greedy.jsonl.gz,testdata/inference/greedy2.jsonl.gz" help:"comma-separated JSONL(.gz) datasets"`
	Policies   string `arg:"--policies" default:"greedy" help:"comma-separated expert policies"`
	Features   string `arg:"--features" default:"states-all" help:"feature set: states-all or states-simple"`
	Out        string `arg:"--out" default:"testdata/inference/states-all"`
	Hidden     int    `arg:"--hidden"`
	Iterations int    `arg:"--iterations"`
	Seed       int64  `arg:"--seed" default:"1"`
}

func main() {
	cli := &CLI{}
	arg.MustParse(cli)

	paths := strings.Split(cli.Data, ",")
	ds, err := pacman.ReadDatasets(paths...)
	if err != nil {
		fatal(err)
	}
	fmt.Fprintf(os.Stderr, "loaded %d games, %d states\n", len(ds.Games),
		len(ds.States))

	model, err := pacman.TrainModel(ds, pacman.TrainOpts{
		Policies:   strings.Split(cli.Policies, ","),
		FeatureSet: cli.Features,
		Hidden:     cli.Hidden,
		Iterations: cli.Iterations,
		Seed:       cli.Seed,
	})
	if err != nil {
		fatal(err)
	}
	if err := model.SaveModel(cli.Out); err != nil {
		fatal(err)
	}

	meta, err := json.MarshalIndent(model.Meta, "", "  ")
	if err != nil {
		fatal(err)
	}
	fmt.Printf("%s\n", meta)
	fmt.Fprintf(os.Stderr, "model: %s\n", cli.Out)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
