//go:build !wasm

package shared

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func strPtr(str string) *string {
	return &str
}

// SystemOneTestInput is a test input type for schema generation.
type SystemOneTestInput struct {
	Ticket string `json:"ticket"`
	Urgent bool   `json:"urgent"`
}

func TestSystemOneQuestionValidate(t *testing.T) {
	t.Parallel()

	choice := NewSystemOneChoice("team", "Which team?", map[string]*string{
		"billing": nil,
		"bug":     strPtr("Software errors"),
	})
	require.NoError(t, choice.Validate())

	noul := NewSystemOneNoul("urgent", "Is it urgent?", "", "")
	require.NoError(t, noul.Validate())

	score := NewSystemOneScore("urgency", "How urgent?", "Routine", "Soon", "Immediate")
	require.NoError(t, score.Validate())

	// invalid cases
	tests := []SystemOneQuestion{
		{Name: "bad name", Kind: SystemOneKindNoul, Instructions: "?"},
		{Name: "x", Kind: "invalid", Instructions: "?"},
		{Name: "x", Kind: SystemOneKindNoul, Instructions: " "},
		{Name: "x", Kind: SystemOneKindChoice, Instructions: "?", Choice: map[string]*string{"a": nil}},
		{Name: "x", Kind: SystemOneKindChoice, Instructions: "?", Choice: map[string]*string{"a": nil, " ": nil}},
		{Name: "x", Kind: SystemOneKindScore, Instructions: "?", Score: []string{"a"}},
		{Name: "x", Kind: SystemOneKindScore, Instructions: "?", Score: []string{"a", ""}},
	}
	for i, question := range tests {
		assert.Error(t, question.Validate(), "case %d", i)
	}
}

func TestSystemOneRequestMarshal(t *testing.T) {
	t.Parallel()

	req := SystemOneRequest[map[string]string]{
		Model: "clef:cloud",
		State: SystemOneState[map[string]string]{
			SystemPrompt: "Classify the ticket.",
			Data:         map[string]string{"ticket": "500 errors"},
		},
		Questions: map[string]SystemOneQuestion{
			"urgent": NewSystemOneNoul("urgent", "Does it need attention?", "", ""),
			"team": NewSystemOneChoice("team", "Which team?", map[string]*string{
				"billing": nil,
				"bug":     strPtr("Software errors"),
			}),
			"severity": NewSystemOneScore("severity", "How severe?", "Low", "High"),
		},
	}
	require.NoError(t, req.Validate())

	data, err := json.Marshal(req)
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))
	assert.Equal(t, "clef:cloud", raw["model"])

	state, ok := raw["state"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "Classify the ticket.", state["system_prompt"])
	assert.Equal(t, map[string]any{"ticket": "500 errors"}, state["data"])

	questions, ok := raw["questions"].(map[string]any)
	require.True(t, ok)
	assert.Len(t, questions, 3)

	urgent := questions["urgent"].(map[string]any)
	assert.Equal(t, "noul", urgent["type"])
	_, hasCriteria := urgent["criteria"]
	assert.False(t, hasCriteria)

	team := questions["team"].(map[string]any)
	assert.Equal(t, "choice", team["type"])
	criteria := team["criteria"].(map[string]any)
	assert.Nil(t, criteria["billing"])
	assert.Equal(t, "Software errors", criteria["bug"])

	severity := questions["severity"].(map[string]any)
	assert.Equal(t, "score", severity["type"])
	assert.Equal(t, []any{"Low", "High"}, severity["criteria"])
}

func TestSystemOneRequestDebugDBOnly(t *testing.T) {
	t.Parallel()

	req := SystemOneRequest[map[string]string]{
		Model: "clef:cloud",
		State: SystemOneState[map[string]string]{
			SystemPrompt: "Classify the ticket.",
			Data:         map[string]string{"ticket": "500 errors"},
		},
		Questions: map[string]SystemOneQuestion{
			"urgent": NewSystemOneNoul("urgent", "Does it need attention?", "", ""),
		},
		Debug: map[string]any{
			"ascii_board": []string{"###", "#P#", "###"},
		},
	}
	require.NoError(t, req.Validate())

	wire, err := json.Marshal(req)
	require.NoError(t, err)
	assert.NotContains(t, string(wire), "ascii_board")
	assert.NotContains(t, string(wire), `"debug"`)

	db, err := req.marshalDB()
	require.NoError(t, err)
	assert.Regexp(t, `^\{\s*"debug"`, string(db))
	assert.Contains(t, string(db), `"model"`)
	assert.Contains(t, string(db), `"questions"`)
	assert.Contains(t, string(db), `"debug"`)
	assert.Contains(t, string(db), "ascii_board")

	// debug is omitted when empty
	req.Debug = nil
	db, err = req.marshalDB()
	require.NoError(t, err)
	assert.Regexp(t, `^\{\s*"model"`, string(db))
	assert.NotContains(t, string(db), `"debug"`)
}

func TestSystemOneRequestValidateNames(t *testing.T) {
	t.Parallel()

	req := SystemOneRequest[string]{
		Model: "clef:cloud",
		State: SystemOneState[string]{SystemPrompt: "ticket", Data: "ticket"},
		Questions: map[string]SystemOneQuestion{
			"bad name": {Name: "bad name", Kind: SystemOneKindNoul, Instructions: "?"},
		},
	}
	assert.Error(t, req.Validate())

	req.Questions = map[string]SystemOneQuestion{
		"": {Name: "", Kind: SystemOneKindNoul, Instructions: "?"},
	}
	assert.Error(t, req.Validate())

	longName := strings.Repeat("a", 101)
	req.Questions = map[string]SystemOneQuestion{
		longName: {Name: longName, Kind: SystemOneKindNoul, Instructions: "?"},
	}
	assert.Error(t, req.Validate())
}

func TestSystemOneResponseUnmarshal(t *testing.T) {
	t.Parallel()

	data := `{
		"model": "nimble",
		"answers": {
			"label": {
				"type": "choice",
				"choice": "bug",
				"probabilities": {"billing": 0.0125, "bug": 0.9781},
				"confidence": 0.8906
			},
			"urgent": {"type": "noul", "noul": 0.9707},
			"severity": {
				"type": "score",
				"score": 1.2,
				"legend": {"0": "Routine", "1": "Soon"},
				"probabilities": {"0": 0.2, "1": 0.8},
				"confidence": 0.6
			}
		},
		"usage": {"input_tokens": 174, "output_tokens": 1}
	}`

	var res SystemOneResponse
	require.NoError(t, json.Unmarshal([]byte(data), &res))

	assert.Equal(t, "nimble", res.Model)
	assert.Equal(t, 174, res.Usage.InputTokens)
	assert.Equal(t, 1, res.Usage.OutputTokens)

	label, ok := res.Answers["label"]
	require.True(t, ok)
	assert.Equal(t, "label", label.Name)
	assert.Equal(t, SystemOneKindChoice, label.Kind)
	assert.Equal(t, "bug", label.Choice)
	assert.Equal(t, 0.9781, label.Probabilities["bug"])
	assert.Equal(t, 0.8906, label.Confidence)

	urgent, ok := res.Answers["urgent"]
	require.True(t, ok)
	assert.Equal(t, SystemOneKindNoul, urgent.Kind)
	assert.Equal(t, 0.9707, urgent.Noul)

	severity, ok := res.Answers["severity"]
	require.True(t, ok)
	assert.Equal(t, SystemOneKindScore, severity.Kind)
	assert.Equal(t, 1.2, severity.Score)
	assert.Equal(t, "Soon", severity.Legend["1"])
}

func TestPromptSystemOneState(t *testing.T) {
	t.Parallel()

	p := &PromptSystemOne[string]{
		Conditions: "Test conditions.",
		Steps:      "Test steps.",
	}

	state := p.state("input state")

	assert.Contains(t, state.SystemPrompt, "Test conditions.")
	assert.Contains(t, state.SystemPrompt, "Test steps.")
	assert.Equal(t, "input state", state.Data)

	// the request state carries the system prompt and the caller data only
	stateJ, err := json.Marshal(state)
	require.NoError(t, err)
	assert.Contains(t, string(stateJ), `"system_prompt"`)
	assert.Contains(t, string(stateJ), `"data"`)
	assert.NotContains(t, string(stateJ), `"history"`)
	assert.NotContains(t, string(stateJ), `"input"`)
}

func TestPromptSystemOneSchema(t *testing.T) {
	t.Parallel()

	p := &PromptSystemOne[SystemOneTestInput]{
		Conditions: "Test conditions.",
		Godoc: map[string]string{
			"github.com/pancsta/secai/shared.SystemOneTestInput.Ticket": "The ticket text.\nSecond line.",
		},
	}

	sys := p.GenSysPrompt()
	assert.Contains(t, sys, "# INPUT SCHEMA")
	assert.Contains(t, sys, `"ticket"`)
	assert.Contains(t, sys, "The ticket text.")
	assert.Contains(t, sys, "The `data` field")

	schema, err := genJSONSchema(reflect.TypeOf(SystemOneTestInput{}), p.Godoc)
	require.NoError(t, err)
	assert.NotContains(t, schema, "\n")
	assert.NotContains(t, schema, `\n`)

	// empty interfaces have no schema
	schemaless := &PromptSystemOne[any]{Conditions: "Test conditions."}
	assert.NotContains(t, schemaless.GenSysPrompt(), "# INPUT SCHEMA")
}

func TestSystemOneEndpoint(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"http://127.0.0.1:11434/v1/":          "http://127.0.0.1:11434/v1/systemone",
		"http://127.0.0.1:11434/v1":           "http://127.0.0.1:11434/v1/systemone",
		"https://ollama.com":                  "https://ollama.com/v1/systemone",
		"http://127.0.0.1:11434/v1/systemone": "http://127.0.0.1:11434/v1/systemone",
	}
	for base, expected := range tests {
		got, err := systemOneEndpoint(base)
		require.NoError(t, err)
		assert.Equal(t, expected, got)
	}

	_, err := systemOneEndpoint("")
	assert.Error(t, err)
}
