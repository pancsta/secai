package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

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
	Config    string `arg:"-c,--config,env:SECAI_CONFIG" help:"Path to the config file" default:"config.kdl"`
	Autopilot string `arg:"--autopilot" help:"Autopilot mode: states-all, states-simple, sys1, llm"`
	Dir       string `arg:"--dir" help:"Agent dir override, for parallel demos"`
	ExitOnEnd bool   `arg:"--exit-on-end" help:"Quit shortly after the game ends (demos)"`
	DoneFile  string `arg:"--done-file" help:"Create this file when the game ends (demos)"`
}

var cli CLI

func main() {
	p := arg.MustParse(&cli)
	ctx, cancel := signal.NotifyContext(context.Background(),
		syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	// create the config if missing
	cfgData, err := os.ReadFile(cli.Config)
	if err != nil && os.IsNotExist(err) {
		fmt.Printf("Creating config file: %s\n", cli.Config)
		cfgData = pacman.ConfigTpl
		err = os.WriteFile(cli.Config, cfgData, 0o644)
	}
	if err != nil {
		p.Fail(err.Error())
	}

	// read config
	cfg := pacman.ConfigDefault()
	var cfgUser pacman.Config
	if err := kdl.Unmarshal(cfgData, &cfgUser); err != nil {
		p.Fail(fmt.Sprintf("config format: %s", err.Error()))
	}
	if err := mergo.Merge(&cfg, cfgUser, mergo.WithOverride); err != nil {
		p.Fail(err.Error())
	}
	cfg.File = cli.Config
	if cli.Dir != "" {
		cfg.Agent.Dir = cli.Dir
	}
	if cli.ExitOnEnd {
		cfg.Pacman.ExitOnEnd = true
	}
	if cli.DoneFile != "" {
		cfg.Pacman.DoneFile = cli.DoneFile
	}

	mode, err := pacman.ParseAutopilot(cli.Autopilot)
	if err != nil {
		p.Fail(err.Error())
	}

	// start
	a, err := pacman.NewPacman(ctx, &cfg, mode)
	if err != nil {
		p.Fail(err.Error())
	}
	fmt.Print(a.Splash())
	a.Start()
}
