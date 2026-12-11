//go:build !wasm

package shared

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"

	am "github.com/pancsta/asyncmachine-go/pkg/machine"
)

// SystemOneKind is a kind of a System One question, similar to [reflect.Kind].
type SystemOneKind string

const (
	SystemOneKindChoice SystemOneKind = "choice"
	SystemOneKindNoul   SystemOneKind = "noul"
	SystemOneKindScore  SystemOneKind = "score"
)

// SystemOneNoulCriteria are optional descriptions of the false and true outcomes.
type SystemOneNoulCriteria struct {
	False string `json:"false,omitempty"`
	True  string `json:"true,omitempty"`
}

// SystemOneQuestion is a typed System One question. Only the criteria field matching [Kind] is sent.
type SystemOneQuestion struct {
	// Name uniquely identifies this question in a request.
	Name string
	// Kind selects the question type.
	Kind SystemOneKind
	// Instructions describe what to answer.
	Instructions string
	// Choice maps option keys to descriptions. A nil description means a bare label.
	Choice map[string]*string
	// Noul holds optional descriptions of the false and true outcomes.
	Noul *SystemOneNoulCriteria
	// Score lists criteria from the lowest to the highest.
	Score []string
}

// NewSystemOneChoice creates a choice question. See [SystemOneQuestion.Choice].
func NewSystemOneChoice(name, instructions string, choices map[string]*string) SystemOneQuestion {
	return SystemOneQuestion{
		Name:         name,
		Kind:         SystemOneKindChoice,
		Instructions: Sp(instructions),
		Choice:       choices,
	}
}

// NewSystemOneNoul creates a yes/no question with optional descriptions.
func NewSystemOneNoul(name, instructions, falseDesc, trueDesc string) SystemOneQuestion {
	return SystemOneQuestion{
		Name:         name,
		Kind:         SystemOneKindNoul,
		Instructions: Sp(instructions),
		Noul:         &SystemOneNoulCriteria{False: falseDesc, True: trueDesc},
	}
}

// NewSystemOneScore creates a score question. Levels are ordered from the lowest to the highest.
func NewSystemOneScore(name, instructions string, levels ...string) SystemOneQuestion {
	return SystemOneQuestion{
		Name:         name,
		Kind:         SystemOneKindScore,
		Instructions: Sp(instructions),
		Score:        levels,
	}
}

var systemOneNameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// Validate checks limits and criteria required by the System One API.
func (q *SystemOneQuestion) Validate() error {
	if q.Name == "" {
		return fmt.Errorf("%w: question name is required", ErrAI)
	}
	if len(q.Name) > 100 || !systemOneNameRe.MatchString(q.Name) {
		return fmt.Errorf("%w: invalid question name %q", ErrAI, q.Name)
	}
	if strings.TrimSpace(q.Instructions) == "" {
		return fmt.Errorf("%w: question %q has no instructions", ErrAI, q.Name)
	}

	switch q.Kind {
	case SystemOneKindChoice:
		if len(q.Choice) < 2 || len(q.Choice) > 26 {
			return fmt.Errorf("%w: choice question %q needs 2-26 options", ErrAI, q.Name)
		}
		for key := range q.Choice {
			if strings.TrimSpace(key) == "" {
				return fmt.Errorf("%w: choice question %q has a blank option", ErrAI, q.Name)
			}
		}

	case SystemOneKindNoul:
		// criteria is optional

	case SystemOneKindScore:
		if len(q.Score) < 2 || len(q.Score) > 10 {
			return fmt.Errorf("%w: score question %q needs 2-10 levels", ErrAI, q.Name)
		}
		for i, level := range q.Score {
			if strings.TrimSpace(level) == "" {
				return fmt.Errorf("%w: score question %q has a blank level %d", ErrAI, q.Name, i)
			}
		}

	default:
		return fmt.Errorf("%w: invalid question kind %q", ErrAI, q.Kind)
	}

	return nil
}

type systemOneQuestionJSON struct {
	Type         SystemOneKind `json:"type"`
	Instructions string        `json:"instructions"`
	Criteria     any           `json:"criteria,omitempty"`
}

// MarshalJSON serializes the criteria matching [SystemOneQuestion.Kind].
func (q SystemOneQuestion) MarshalJSON() ([]byte, error) {
	out := systemOneQuestionJSON{
		Type:         q.Kind,
		Instructions: q.Instructions,
	}

	switch q.Kind {
	case SystemOneKindChoice:
		out.Criteria = q.Choice
	case SystemOneKindNoul:
		if q.Noul != nil && (q.Noul.False != "" || q.Noul.True != "") {
			out.Criteria = q.Noul
		}
	case SystemOneKindScore:
		out.Criteria = q.Score
	default:
		return nil, fmt.Errorf("%w: invalid question kind %q", ErrAI, q.Kind)
	}

	return json.Marshal(out)
}

// UnmarshalJSON deserializes criteria into the field matching [SystemOneQuestion.Kind].
func (q *SystemOneQuestion) UnmarshalJSON(data []byte) error {
	var raw struct {
		Type         SystemOneKind   `json:"type"`
		Instructions string          `json:"instructions"`
		Criteria     json.RawMessage `json:"criteria"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	q.Kind = raw.Type
	q.Instructions = raw.Instructions
	q.Choice, q.Noul, q.Score = nil, nil, nil

	switch q.Kind {
	case SystemOneKindChoice:
		return json.Unmarshal(raw.Criteria, &q.Choice)
	case SystemOneKindNoul:
		if len(raw.Criteria) == 0 {
			return nil
		}
		return json.Unmarshal(raw.Criteria, &q.Noul)
	case SystemOneKindScore:
		return json.Unmarshal(raw.Criteria, &q.Score)
	default:
		return fmt.Errorf("%w: invalid question kind %q", ErrAI, q.Kind)
	}
}

// SystemOneRequest is a request to the System One API. Questions are sent as a JSON object keyed by their names.
type SystemOneRequest[P any] struct {
	Model     string                       `json:"model"`
	State     SystemOneState[P]            `json:"state"`
	Images    []string                     `json:"images,omitempty"`
	Questions map[string]SystemOneQuestion `json:"questions"`
	// TODO "loc":["body","keep_alive"],"msg":"Extra inputs are not permitted"
	KeepAlive string `json:"keep_alive,omitempty"`
	// Debug is persisted with the DB request, but never sent to the API.
	Debug map[string]any `json:"-"`
}

// Validate checks the request limits and all questions.
func (r *SystemOneRequest[P]) Validate() error {
	if strings.TrimSpace(r.Model) == "" {
		return fmt.Errorf("%w: model is required", ErrAI)
	}

	return r.validateQuestions()
}

// validateQuestions checks the request without requiring a model, which is picked from the AI config.
func (r *SystemOneRequest[P]) validateQuestions() error {
	if len(r.Questions) < 1 || len(r.Questions) > 64 {
		return fmt.Errorf("%w: 1-64 questions are required", ErrAI)
	}
	if len(r.Images) > 4 {
		return fmt.Errorf("%w: at most 4 images are allowed", ErrAI)
	}

	for _, q := range r.Questions {
		if err := q.Validate(); err != nil {
			return err
		}
	}

	return nil
}

// marshalDB returns the request JSON persisted to the DB, including debug data
// which is excluded from API requests. Debug is emitted as the first key.
func (r *SystemOneRequest[P]) marshalDB() ([]byte, error) {
	reqJ, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	if len(r.Debug) == 0 {
		return json.MarshalIndent(r, "", "  ")
	}

	debugJ, err := json.Marshal(r.Debug)
	if err != nil {
		return nil, err
	}

	// merge debug first, then the regular request fields
	merged := make([]byte, 0, len(reqJ)+len(debugJ)+16)
	merged = append(merged, `{"debug":`...)
	merged = append(merged, debugJ...)
	if len(reqJ) > 2 {
		merged = append(merged, ',')
	}
	merged = append(merged, reqJ[1:]...)

	var out bytes.Buffer
	if err := json.Indent(&out, merged, "", "  "); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// SystemOneAnswer is a typed answer with all possible fields. Only the field matching [Kind] is set.
type SystemOneAnswer struct {
	// Name is the question name, populated from the response key.
	Name string `json:"-"`
	// Kind selects the answer type.
	Kind SystemOneKind `json:"type"`
	// Choice is the most likely option key.
	Choice string `json:"choice"`
	// Noul is the probability of true.
	Noul float64 `json:"noul"`
	// Score is the probability-weighted average of the zero-based levels.
	Score float64 `json:"score"`
	// Legend maps zero-based level indices to descriptions.
	Legend map[string]string `json:"legend"`
	// Probabilities are keyed by option keys or zero-based level indices.
	Probabilities map[string]float64 `json:"probabilities"`
	// Confidence measures the distribution concentration.
	Confidence float64 `json:"confidence"`
}

// SystemOneUsage is the token usage of a System One request.
type SystemOneUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// SystemOneResponse is a response from the System One API.
type SystemOneResponse struct {
	Model   string                     `json:"model"`
	Answers map[string]SystemOneAnswer `json:"answers"`
	Usage   SystemOneUsage             `json:"usage"`
}

// UnmarshalJSON decodes typed answers and populates their names.
func (r *SystemOneResponse) UnmarshalJSON(data []byte) error {
	var raw struct {
		Model   string                     `json:"model"`
		Answers map[string]SystemOneAnswer `json:"answers"`
		Usage   SystemOneUsage             `json:"usage"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	r.Model = raw.Model
	r.Usage = raw.Usage
	r.Answers = raw.Answers
	for name, answer := range r.Answers {
		answer.Name = name
		r.Answers[name] = answer
	}

	return nil
}

// ///// ///// /////

// ///// PROMPT

// ///// ///// /////

// SystemOneParams are the input params of a [PromptSystemOne] execution.
type SystemOneParams[P any] struct {
	// State is the text or object to answer questions about. P defines its JSON schema, included in the system prompt.
	State P
	// Questions are typed questions about State, keyed by name.
	Questions map[string]SystemOneQuestion
	// Images are optional base64-encoded images.
	Images []string
	// Debug is persisted with the DB request, but never sent to the API.
	Debug map[string]any
}

// SystemOneState is the generated request state, combining the system prompt and the caller-provided state.
type SystemOneState[P any] struct {
	// SystemPrompt is generated from conditions, steps, results, documents, and tools.
	SystemPrompt string `json:"system_prompt"`
	// Data is the caller-provided state.
	Data P `json:"data"`
}

// PromptSystemOne executes prompts against the System One API, outside of instructor-go.
type PromptSystemOne[P any] struct {
	Conditions string
	Steps      string
	Result     string
	State      string

	KeepAlive string
	A         AgentBaseAPI

	// MachId is the machine ID of the caller, forwarded to RequestingAI.
	MachId string
	// Godoc holds field descriptions used in the JSON schema of P.
	Godoc map[string]string

	tools      map[string]ToolApi
	docs       map[string]*Document
	lastClient *AIClient
}

// NewPromptSystemOne creates a System One prompt. P is the type of the input context, used to generate its JSON
// schema for the system prompt.
func NewPromptSystemOne[P any](agent AgentBaseAPI, state, condition, steps, result string) *PromptSystemOne[P] {
	if condition == "" {
		condition = "This is a conversation with a helpful and friendly AI assistant."
	}

	return &PromptSystemOne[P]{
		Conditions: Sp(condition),
		Steps:      Sp(steps),
		Result:     Sp(result),
		State:      state,
		A:          agent,
		Godoc:      make(map[string]string),

		tools: make(map[string]ToolApi),
		docs:  make(map[string]*Document),
	}
}

// SetGodoc sets the godoc comment map for the JSON schema of P.
func (p *PromptSystemOne[P]) SetGodoc(godoc map[string]string) *PromptSystemOne[P] {
	p.Godoc = godoc
	return p
}

// AddGodoc adds entries to the godoc comment map for the JSON schema of P.
func (p *PromptSystemOne[P]) AddGodoc(godoc map[string]string) *PromptSystemOne[P] {
	if p.Godoc == nil {
		p.Godoc = make(map[string]string, len(godoc))
	}
	for k, v := range godoc {
		p.Godoc[k] = v
	}
	return p
}

// GenSysPrompt generates a system prompt, reusing the PromptRaw sections. The JSON schema of P, the input context,
// is included when P is a concrete type.
func (p *PromptSystemOne[P]) GenSysPrompt() string {
	return (&PromptRaw{
		Conditions: p.Conditions,
		Steps:      p.Steps,
		Result:     p.Result,
		tools:      p.tools,
		docs:       p.docs,
	}).genSysPrompt(systemOneParamsType[P](), p.Godoc)
}

// systemOneParamsType returns the reflect type of P, or nil for an empty interface.
func systemOneParamsType[P any]() reflect.Type {
	t := reflect.TypeOf((*P)(nil)).Elem()
	if t.Kind() == reflect.Interface && t.NumMethod() == 0 {
		return nil
	}
	return t
}

// AddTool registers a SECAI TOOL which then exports its documents into the system prompt.
func (p *PromptSystemOne[P]) AddTool(tool ToolApi) {
	p.tools[tool.Mach().Id()] = tool
}

// AddDoc adds a document into the system prompt.
func (p *PromptSystemOne[P]) AddDoc(doc *Document) {
	p.docs[doc.Title()] = doc
}

// Exec sends questions to the System One API and returns typed answers. The AI backend is selected from the same
// pool as other prompts, filtered by [PromptOpts.RequiredTags].
func (p *PromptSystemOne[P]) Exec(
	e *am.Event, params SystemOneParams[P], opts ...PromptOpts,
) (res *SystemOneResponse, usage *PromptUsage, err error) {
	mach := p.A.Mach()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%w: provider panic: %v", ErrAI, r)
		}
	}()

	o := optPromptOpts(opts)

	var ctx context.Context
	if !o.SkipState {
		if p.State == "" {
			return nil, nil, fmt.Errorf("prompt state not assigned")
		}
		if mach.Not1(p.State) {
			return nil, nil, fmt.Errorf("prompt state not active")
		}
		ctx = mach.NewStateCtx(p.State, e)
	} else {
		ctx = context.Background()
	}

	cfg := p.A.ConfigBase()
	outDir := cfg.Agent.Dir
	err = os.MkdirAll(filepath.Join(outDir, "prompts"), 0o755)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create output dir: %w", err)
	}

	req := &SystemOneRequest[P]{
		State:     p.state(params.State),
		Images:    params.Images,
		Questions: params.Questions,
		Debug:     params.Debug,
		// TODO
		// KeepAlive: p.KeepAlive,
	}
	if err := req.validateQuestions(); err != nil {
		return nil, nil, err
	}

	// metrics
	mach.EvAdd1(e, ss.RequestingAI, am.Pass(ARequestingAI{
		Source: p.State,
		MachId: p.MachId,
	}))
	defer mach.EvAdd1(e, ss.RequestedAI, am.Pass(ARequestingAI{
		Source: p.State,
		MachId: p.MachId,
	}))

	// loop over AI providers
	var c *AIClient
	var lastErr error
	c, err = pickAIClient(p.A, p.lastClient, p.State, o)
	for c != nil && err == nil && ctx.Err() == nil {
		res, usage, err = p.tryProvider(ctx, c, req, outDir)
		if err != nil {
			lastErr = err
			p.A.LogCtxErr(ctx, "ai_req", err, "ai", true, "provider", c.Provider(), "model", c.Cfg().Model)

			// disable this provider and pick the next one
			timeout := c.Cfg().FallbackTimeout
			c.Cfg().DisabledUntil = time.Now().Add(timeout)
			p.lastClient = nil
			c, err = pickAIClient(p.A, nil, p.State, o)
			continue
		}

		c.Cfg().Calls++
		p.lastClient = c
		return res, usage, nil
	}
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if lastErr != nil {
		return nil, nil, lastErr
	}

	return nil, nil, err
}

func (p *PromptSystemOne[P]) state(input P) SystemOneState[P] {
	return SystemOneState[P]{
		SystemPrompt: p.GenSysPrompt(),
		Data:         input,
	}
}

func (p *PromptSystemOne[P]) tryProvider(
	ctx context.Context, c *AIClient, req *SystemOneRequest[P], outDir string,
) (*SystemOneResponse, *PromptUsage, error) {
	if c.OpenAI == nil {
		return nil, nil, fmt.Errorf("%w: System One requires an OpenAI config", ErrAI)
	}
	req.Model = c.Cfg().Model
	if strings.TrimSpace(req.Model) == "" {
		return nil, nil, fmt.Errorf("%w: model is required", ErrAI)
	}

	reqJ, err := json.Marshal(req)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to marshal request: %w", err)
	}
	reqStr := string(reqJ)
	reqDBJ, err := req.marshalDB()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to marshal request for DB: %w", err)
	}
	sys := req.State.SystemPrompt

	// log
	logArgs := []any{
		"ai", true,
		"api", "systemone",
		"model", c.Model(),
		"provider", c.Provider(),
		"prompt_len", Fmt.Sprintf("%v", len(reqJ)),
	}
	if p.A.ConfigBase().Agent.Log.Prompts {
		logArgs = append(logArgs,
			"sys_prompt", TextCut(sys, 300),
			"prompt", TextCut(reqStr, 300),
		)
	}
	p.A.LogCtxDebug(ctx, "ai_req", logArgs...)

	// dir log
	if outDir != "" {
		files := map[string][]byte{
			p.State + ".sys.md":      []byte(sys),
			p.State + ".prompt.json": reqJ,
		}
		for name, data := range files {
			filename := filepath.Join(outDir, "prompts", name)
			if err := os.WriteFile(filename, data, 0o644); err != nil {
				return nil, nil, fmt.Errorf("failed to write prompt file: %w", err)
			}
		}
	}

	start := time.Now()
	res, usage, err := p.execProvider(ctx, c, reqJ)
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if err != nil {
		return nil, nil, err
	}

	if usage == nil {
		usage = &PromptUsage{
			Model:    c.Model(),
			Provider: c.Provider(),
			API:      "systemone",
		}
	}
	usage.PromptChars = len(reqJ)
	usage.Compute()
	timeTaken := time.Since(start).Round(time.Millisecond).String()

	resultJ, _ := json.MarshalIndent(res, "", "  ")
	if p.A.ConfigBase().Agent.Log.Prompts {
		logArgs = append(logArgs, "result", TextCut(string(resultJ), 300))
	}
	p.A.LogCtxDebug(ctx, "ai_resp", logArgs...)

	// persist in DB and fs
	if p.A.DBBase() != nil {
		raw := &RawAIClient{OpenAI: &RawOpenAIClient{Cfg: c.OpenAI.Cfg}}
		// the real request already includes the system prompt in its state
		(&PromptRaw{A: p.A, State: p.State}).saveDB(
			am.CtxToEv(ctx), "", 0, string(reqDBJ), raw, resultJ,
			usage, timeTaken)
	}
	if outDir != "" {
		filename := filepath.Join(outDir, "prompts", p.State+".result.json")
		if err := os.WriteFile(filename, resultJ, 0o644); err != nil {
			return nil, nil, fmt.Errorf("failed to write prompt file: %w", err)
		}
	}

	return res, usage, nil
}

func (p *PromptSystemOne[P]) execProvider(
	ctx context.Context, c *AIClient, reqJ []byte,
) (*SystemOneResponse, *PromptUsage, error) {
	endpoint, err := systemOneEndpoint(c.Cfg().URL)
	if err != nil {
		return nil, nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqJ))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Cfg().Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Cfg().Key)
	}

	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("%w: systemone %s: %s", ErrAI, resp.Status,
			TextCut(string(body), 1024))
	}

	var res SystemOneResponse
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, nil, fmt.Errorf("%w: systemone response: %w", ErrAI, err)
	}

	usage := &PromptUsage{
		Model:            c.Model(),
		Provider:         c.Provider(),
		API:              "systemone",
		URL:              endpoint,
		PromptTokens:     res.Usage.InputTokens,
		CompletionTokens: res.Usage.OutputTokens,
	}
	usage.Compute()

	return &res, usage, nil
}

// systemOneEndpoint derives the /v1/systemone URL from a configured base URL.
func systemOneEndpoint(base string) (string, error) {
	if strings.TrimSpace(base) == "" {
		return "", fmt.Errorf("%w: AI URL is empty", ErrAI)
	}

	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("%w: AI URL: %w", ErrAI, err)
	}
	path := strings.TrimSuffix(u.Path, "/")
	switch {
	case strings.HasSuffix(path, "/v1/systemone"):
		// already the endpoint
	case strings.HasSuffix(path, "/v1"):
		u.Path = path + "/systemone"
	default:
		u.Path = path + "/v1/systemone"
	}

	return u.String(), nil
}
