//go:build !wasm

package script

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"dario.cat/mergo"
	"github.com/sblinch/kdl-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pancsta/secai/shared"
)

// TestSystemOne runs a live /v1/systemone request using the clef:cloud provider from examples/pacman/config.kdl.
// It's skipped when the local config file is not present.
func TestSystemOne(t *testing.T) {
	cfg := loadPacmanConfig(t)

	// pick the tagged System One provider
	idx := slices.IndexFunc(cfg.AI.OpenAI, func(provider shared.ConfigAIOpenAI) bool {
		return provider.Model == "clef:cloud"
	})
	if idx == -1 {
		t.Skip("clef:cloud provider not found in examples/pacman/config.kdl")
	}
	provider := cfg.AI.OpenAI[idx]
	if !slices.Contains(provider.Tags, "sys1") {
		t.Skip(`clef:cloud provider has no "sys1" tag`)
	}

	// the config is a local dev file, enable the provider for the test
	provider.Disabled = false
	cfg.AI.OpenAI = []shared.ConfigAIOpenAI{provider}
	cfg.Agent.ID = "script"
	cfg.Agent.Dir = t.TempDir()
	cfg.Debug.DBGAddr = ""

	ctx := context.Background()
	a, err := NewScript(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		a.Mach().Dispose()
	})

	prompt := shared.NewPromptSystemOne[map[string]string](a, "SystemOneTest", `
		- You're classifying support tickets.
	`, `
		1. Read the ticket and answer each question.
	`, ``)

	res, usage, err := prompt.Exec(nil, shared.SystemOneParams[map[string]string]{
		State: map[string]string{
			"ticket": "Our checkout has returned 500 errors since 9am.",
		},
		Questions: map[string]shared.SystemOneQuestion{
			"urgent": shared.NewSystemOneNoul("urgent",
				"Does this ticket need attention within the hour?", "", ""),
			"team": shared.NewSystemOneChoice("team",
				"Which team should handle this ticket?", map[string]*string{
					"billing": ptr("Payments and refunds"),
					"bug":     ptr("Software errors"),
				}),
		},
	}, shared.PromptOpts{
		SkipState:    true,
		RequiredTags: []string{"sys1"},
	})
	require.NoError(t, err)

	require.NotEmpty(t, res.Model)
	require.NotEmpty(t, res.Answers)

	urgent, ok := res.Answers["urgent"]
	require.True(t, ok)
	assert.Equal(t, shared.SystemOneKindNoul, urgent.Kind)
	assert.GreaterOrEqual(t, urgent.Noul, 0.0)
	assert.LessOrEqual(t, urgent.Noul, 1.0)

	team, ok := res.Answers["team"]
	require.True(t, ok)
	assert.Equal(t, shared.SystemOneKindChoice, team.Kind)
	assert.NotEmpty(t, team.Choice)
	assert.NotEmpty(t, team.Probabilities)

	require.NotNil(t, usage)
	assert.Equal(t, "systemone", usage.API)
	assert.Greater(t, usage.PromptTokens, 0)
}

func loadPacmanConfig(t *testing.T) *Config {
	t.Helper()

	path := filepath.Join("..", "pacman", "config.kdl")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		t.Skipf("%s not found", path)
	}
	require.NoError(t, err)

	// mirror only the sections used by this test, so unrelated pacman sections don't fail unmarshalling
	var user struct {
		AI     shared.ConfigAI
		Agent  shared.ConfigAgent
		Debug  shared.ConfigDebug
		Pacman struct {
			Tick      string
			SystemOne bool
			AutoPilot bool
		}
	}
	require.NoError(t, kdl.Unmarshal(data, &user))

	cfg := ConfigDefault()
	cfg.AI = user.AI
	require.NoError(t, mergo.Merge(&cfg.Agent, user.Agent, mergo.WithOverride))
	require.NoError(t, mergo.Merge(&cfg.Debug, user.Debug, mergo.WithOverride))

	return &cfg
}

func ptr(str string) *string {
	return &str
}
