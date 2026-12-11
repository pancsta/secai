package nfa

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	am "github.com/pancsta/asyncmachine-go/pkg/machine"

	"github.com/pancsta/secai/inference"
	"github.com/pancsta/secai/inference/example/nfa/states"
)

var reNfa = regexp.MustCompile(`^[01]*1[01]{3}$`)

// TestRegexpInference trains a go-deep network on transition matrices of the
// NFA machine and validates it against the regexp encoded by the machine:
// [01]*1[01]{3}
func TestRegexpInference(t *testing.T) {
	mach, tracer := newInferenceMach(t)
	names := mach.StateNames()

	// lastInput features the last Input0/Input1 transition of a string, as
	// well as the machine's verdict.
	lastInput := func(input string) ([]float64, bool) {
		runInput(t, mach, tracer, input)
		inputs := inputResults(tracer.Results)
		if len(inputs) == 0 {
			t.Fatalf("no input transition for %q", input)
		}

		features, err := inference.MatrixToInput(inputs[len(inputs)-1], names)
		if err != nil {
			t.Fatal(err)
		}
		return features, mach.Is1(ss.Step3)
	}

	var train []inference.Sample
	for _, input := range genInputs(1, 8) {
		features, matched := lastInput(input)
		if want := reNfa.MatchString(input); want != matched {
			t.Fatalf("machine mismatch for %q: regexp %v, machine %v",
				input, want, matched)
		}
		train = append(train, inference.Sample{Input: features, Label: matched})
	}

	const seed = 1
	inputsLen := len(train[0].Input)
	network, err := inference.NewBinaryNetwork(
		inputsLen, inputsLen-inputsLen/3, seed)
	if err != nil {
		t.Fatal(err)
	}
	if err := inference.TrainBinary(network, train, 200, seed); err != nil {
		t.Fatal(err)
	}

	var tested int
	for _, input := range genInputs(9, 10) {
		features, matched := lastInput(input)
		if want := reNfa.MatchString(input); want != matched {
			t.Fatalf("machine mismatch for %q: regexp %v, machine %v",
				input, want, matched)
		}
		got, err := inference.PredictBinary(network, features)
		if err != nil {
			t.Fatal(err)
		}
		if got != matched {
			t.Errorf("model mismatch for %q: expected %v, got %v",
				input, matched, got)
		}
		tested++
	}

	t.Logf("trained on %d strings, inferred %d strings, regexp %s",
		len(train), tested, reNfa)
}

// TestStatePrediction trains a multi-class model to predict the next NFA step
// state for every input symbol, then prints a long per-step prediction table.
// The last input transition of a string includes its current step state and
// the called input symbol, while the remaining-symbol bucket provides the
// lookahead used by the NFA for its Step0 checkpoint.
func TestStatePrediction(t *testing.T) {
	mach, tracer := newInferenceMach(t)
	names := mach.StateNames()

	var samples []inference.LabeledSample
	for _, input := range genInputs(1, 8) {
		runInput(t, mach, tracer, input)
		inputs := inputResults(tracer.Results)
		if len(inputs) != len(input) {
			t.Fatalf("%q: expected %d input transitions, got %d",
				input, len(input), len(inputs))
		}

		finalRow := tracer.Results[len(tracer.Results)-1].Matrix[len(names)+3]
		for i, res := range inputs {
			features, target := nextState(t, res, inputs, i, finalRow, names)
			samples = append(samples, inference.LabeledSample{
				Input: features,
				Label: target,
			})
		}
	}

	classes := []string(sg.Steps)
	inputsLen := len(samples[0].Input)
	network, err := inference.NewMultiClassNetwork(
		inputsLen, len(classes), inputsLen-inputsLen/3, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := inference.TrainMultiClass(network, classes, samples, 100, 1); err != nil {
		t.Fatal(err)
	}

	// held-out evaluation
	var failed, tested int
	for _, input := range genInputs(9, 10) {
		runInput(t, mach, tracer, input)
		inputs := inputResults(tracer.Results)
		finalRow := tracer.Results[len(tracer.Results)-1].Matrix[len(names)+3]

		for i, res := range inputs {
			features, target := nextState(t, res, inputs, i, finalRow, names)
			predicted, err := inference.PredictClass(network, classes, features)
			if err != nil {
				t.Fatal(err)
			}
			if predicted != target {
				failed++
			}
			tested++
		}
	}
	if failed > 0 {
		t.Errorf("%d/%d state prediction failures", failed, tested)
	}
	t.Logf("held-out state prediction: %d/%d correct", tested-failed, tested)

	// longer examples: 4th-last symbol decides the match
	tests := []struct{ name, input string }{
		{"match", strings.Repeat("01", 14) + "1" + "001"},
		{"no match", strings.Repeat("01", 14) + "0" + "001"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runInput(t, mach, tracer, tt.input)
			inputs := inputResults(tracer.Results)
			finalRow := tracer.Results[len(tracer.Results)-1].Matrix[len(names)+3]

			if want := reNfa.MatchString(tt.input); want !=
				(stepState(finalRow, names) == ss.Step3) {
				t.Fatalf("machine mismatch for %q", tt.input)
			}

			t.Logf("%3s %4s %-7s %-7s %s",
				"pos", "char", "actual", "pred", "ok")

			var failed int
			for i, res := range inputs {
				features, target := nextState(t, res, inputs, i, finalRow, names)
				predicted, err := inference.PredictClass(network, classes, features)
				if err != nil {
					t.Fatal(err)
				}
				ok := predicted == target
				if !ok {
					failed++
				}
				t.Logf("%3d %4c %-7s %-7s %v",
					i, tt.input[i], target, predicted, ok)
			}

			if failed > 0 {
				t.Errorf("%d state prediction failures", failed)
			}
		})
	}
}

// newInferenceMach creates an NFA machine with a matrix tracer.
func newInferenceMach(t *testing.T) (*am.Machine, *inference.MatrixTracer) {
	t.Helper()

	tracer := inference.NewMatrixTracer()
	mach, err := am.NewCommon(context.Background(), "nfa-inference",
		states.NfaSchema, states.NfaStates.Names(), &Regexp{}, nil,
		&am.Opts{
			DontLogId:      true,
			HandlerTimeout: time.Minute,
			Tracers:        []am.Tracer{tracer},
		})
	if err != nil {
		t.Fatal(err)
	}

	return mach, tracer
}

// runInput resets the machine and runs a single input string.
func runInput(t *testing.T, mach *am.Machine, tracer *inference.MatrixTracer,
	input string,
) {
	t.Helper()

	res := mach.Set(am.S{}, nil)
	<-mach.WhenQueue(res)
	tracer.Reset()

	res = mach.Add1(ss.Start, am.A{"input": input})
	<-mach.WhenQueue(res)
	<-mach.When1(ss.Ready, nil)
	if tracer.Err != nil {
		t.Fatal(tracer.Err)
	}
}

// inputResults returns the Input0/Input1 transitions of a traced string.
func inputResults(results []inference.MatrixResult) []inference.MatrixResult {
	var inputs []inference.MatrixResult
	for _, res := range results {
		if slices.Contains(res.Called, ss.Input0) ||
			slices.Contains(res.Called, ss.Input1) {
			inputs = append(inputs, res)
		}
	}

	return inputs
}

// nextState builds the features and the target state for the input transition
// at index [i]. The target is the step state active after processing the
// symbol, or the final state for the last symbol.
func nextState(
	t *testing.T, res inference.MatrixResult, inputs []inference.MatrixResult,
	i int, finalRow []int, names am.S,
) ([]float64, string) {
	t.Helper()

	var target string
	if i+1 < len(inputs) {
		target = stepState(inputs[i+1].Matrix[0], names)
	} else {
		target = stepState(finalRow, names)
	}
	if target == "" {
		t.Fatalf("no step state after input %d", i)
	}

	features, err := inference.MatrixToInput(res, names)
	if err != nil {
		t.Fatal(err)
	}
	// lookahead: one-hot bucket of the remaining symbols (0..3, >3)
	remaining := len(inputs) - 1 - i
	if remaining > 3 {
		remaining = 4
	}
	bucket := make([]float64, 5)
	bucket[remaining] = 1

	return append(features, bucket...), target
}

// stepState returns the active step state from an active-states row.
func stepState(row []int, names am.S) string {
	for i, name := range names {
		if row[i] == 1 && slices.Contains(sg.Steps, name) {
			return name
		}
	}

	return ""
}

// genInputs generates all binary strings of lengths [minLen, maxLen].
func genInputs(minLen, maxLen int) []string {
	var inputs []string
	for l := minLen; l <= maxLen; l++ {
		for i := 0; i < 1<<l; i++ {
			inputs = append(inputs, fmt.Sprintf("%0*b", l, i))
		}
	}

	return inputs
}
