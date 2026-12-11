package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"dario.cat/mergo"
	"github.com/alexflint/go-arg"
	"github.com/joho/godotenv"
	"github.com/sblinch/kdl-go"

	amhelp "github.com/pancsta/asyncmachine-go/pkg/helpers"
	am "github.com/pancsta/asyncmachine-go/pkg/machine"

	"github.com/pancsta/secai/examples/script"
	"github.com/pancsta/secai/examples/script/states"
	"github.com/pancsta/secai/shared"
)

var ss = states.ScriptStates

func init() {
	if os.Getenv(shared.EnvNoDotEnv) == "" {
		_ = godotenv.Load()
	}
}

type CLI struct {
	Config string `arg:"-c,--config,env:SECAI_CONFIG" help:"Path to the config file" default:"config.kdl"`
	Prompt string `arg:"-p,--prompt" help:"Prompt to send after start" default:"reply hello"`
}

var cli CLI

func main() {
	p := arg.MustParse(&cli)
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	// CONFIG

	// create the config if missing
	cfgData, err := os.ReadFile(cli.Config)
	if err != nil && os.IsNotExist(err) {
		fmt.Printf("Creating config file: %s\n", cli.Config)
		cfgData = script.ConfigTpl
		err = os.WriteFile(cli.Config, cfgData, 0644)
	}
	if err != nil {
		p.Fail(err.Error())
	}

	// read config
	cfg := script.ConfigDefault()
	var cfgUser script.Config
	if err := kdl.Unmarshal(cfgData, &cfgUser); err != nil {
		p.Fail(fmt.Sprintf("config format: %s", err.Error()))
	}
	if err := mergo.Merge(&cfg, cfgUser, mergo.WithOverride); err != nil {
		p.Fail(err.Error())
	}
	cfg.File = cli.Config

	// BOT

	// init
	a, err := script.NewScript(ctx, &cfg)
	if err != nil {
		p.Fail(err.Error())
	}
	fmt.Print(a.Splash())

	// start and wait for Ready
	a.Start()
	mach := a.Mach()
	err = amhelp.WaitForAny(ctx, 30*time.Second,
		mach.When1(ss.Ready, ctx),
		mach.WhenErr(ctx),
	)
	if ctx.Err() != nil {
		return
	}
	if mach.Not1(ss.Ready) {
		// a startup error, or a timeout
		if merr := mach.Err(); merr != nil {
			fmt.Printf("ERROR: %v\n", merr)
		} else {
			fmt.Printf("ERROR: agent failed to start, see %s\n", cfg.Agent.LogPath(false))
		}
		amhelp.Dispose(mach)
		return
	}

	// read stdin in the background
	lines := make(chan string)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
	}()

	// the first prompt comes from the CLI
	prompt := cli.Prompt

	// REPL
	for {
		// wait until the agent wants input
		<-mach.When1(ss.InputPending, ctx)
		if ctx.Err() != nil {
			return
		}

		var line string
		if prompt != "" {
			line, prompt = prompt, ""
		} else {
			select {
			case <-ctx.Done():
				return

			case <-mach.When1(ss.Disposed, ctx):
				return

			case <-time.After(cfg.Script.SessionTimeout):
				fmt.Println("session timeout")
				amhelp.Dispose(mach)
				return

			case l, open := <-lines:
				if !open {
					amhelp.Dispose(mach)
					return
				}
				line = strings.TrimSpace(l)
			}
		}

		// quit on an empty prompt
		if line == "" {
			amhelp.Dispose(mach)
			return
		}

		// send the prompt (the next loop waits for the reply)
		amhelp.Add1Sync(ctx, mach, ss.Prompt, am.Pass(&shared.APrompt{Prompt: line}))
	}
}
