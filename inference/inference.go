// Package inference provides experimental ML inference helpers for state
// machines, based on transition matrices produced by [pkg/helpers].
//
// It resurrects the NFA regexp inference PoC from the old asyncmachine
// checkout, with the current machine API and go-deep models.
package inference

import (
	"fmt"
	// TODO update to rand/v2
	"math/rand"
	"runtime"
	"slices"

	amhelp "github.com/pancsta/asyncmachine-go/pkg/helpers"
	am "github.com/pancsta/asyncmachine-go/pkg/machine"
	"github.com/pancsta/go-deep"
	"github.com/pancsta/go-deep/training"
)

// MatrixTracer collects a transition matrix for every transition of a machine.
// Matrices are in [pkg/helpers.TransitionMatrix] format and can be converted
// into ML inputs with [MatrixToInput].
type MatrixTracer struct {
	am.TracerNoOp

	// Results contains one entry per transition, in execution order.
	Results []MatrixResult
	// Err is the first matrix conversion error.
	Err error

	prevTx *am.Transition
}

// MatrixResult is a single transition matrix with the states it called.
type MatrixResult struct {
	Matrix [][]int
	Called am.S
	Type   am.MutationType
}

// NewMatrixTracer creates a new MatrixTracer.
func NewMatrixTracer() *MatrixTracer {
	return &MatrixTracer{TracerNoOp: am.TracerNoOp{Id: "matrix-tracer"}}
}

func (t *MatrixTracer) TransitionEnd(tx *am.Transition) {
	matrix, err := amhelp.TransitionMatrix(tx, t.prevTx, tx.Machine.StateNames())
	t.prevTx = tx
	if err != nil {
		if t.Err == nil {
			t.Err = err
		}
		return
	}

	t.Results = append(t.Results, MatrixResult{
		Matrix: matrix,
		Called: tx.CalledStates(),
		Type:   tx.Mutation.Type,
	})
}

// Reset clears collected matrices and the previous transition.
func (t *MatrixTracer) Reset() {
	t.Results = nil
	t.Err = nil
	t.prevTx = nil
}

// MatrixToInput converts a transition matrix into an ML input vector made of
// the active states before the transition, the called states, and the relation
// steps of the called state. [names] must match the matrix order, see
// [am.Machine.StateNames].
func MatrixToInput(res MatrixResult, names am.S) ([]float64, error) {
	if len(res.Called) == 0 {
		return nil, fmt.Errorf("no called states")
	}
	calledIdx := slices.Index(names, res.Called[0])
	if calledIdx < 0 {
		return nil, fmt.Errorf("called state %s not found", res.Called[0])
	}

	wantRows := len(names) + 4
	if len(res.Matrix) != wantRows {
		return nil, fmt.Errorf("expected %d matrix rows, got %d",
			wantRows, len(res.Matrix))
	}

	// active before + called + relation steps of the called state
	input := make([]float64, 0, len(names)*3)
	for _, row := range []int{0, 1} {
		for _, v := range res.Matrix[row] {
			input = append(input, float64(v))
		}
	}
	for i := 0; i < len(names); i++ {
		input = append(input, float64(res.Matrix[2+i][calledIdx]))
	}

	return input, nil
}

// ///// ///// /////

// ///// NETWORK

// ///// ///// /////

// Sample is a single labeled binary input.
type Sample struct {
	Input []float64
	// Sparse, when set, replaces Input
	Sparse *deep.Sparse
	Label  bool
}

// LabeledSample is a single labeled multi-class input.
type LabeledSample struct {
	Input []float64
	// Sparse, when set, replaces Input
	Sparse *deep.Sparse
	Label  string
}

// sparseInput returns the sparse form of in, converting it on first use.
func sparseInput(in []float64, sp *deep.Sparse) *deep.Sparse {
	if sp != nil {
		return sp
	}

	return deep.NewSparse(in)
}

// NewBinaryNetwork creates a go-deep binary classifier.
func NewBinaryNetwork(inputs, hidden int, seed int64) (*deep.Neural, error) {
	random := rand.New(rand.NewSource(seed))

	return deep.NewNeural(&deep.Config{
		Inputs:     inputs,
		Layout:     []int{hidden, 1},
		Activation: deep.ActivationSigmoid,
		Mode:       deep.ModeBinary,
		Weight:     deep.NewNormal(random, 1, 0),
		Bias:       true,
	})
}

// NewMultiClassNetwork creates a go-deep multi-class classifier.
func NewMultiClassNetwork(
	inputs, classes, hidden int, seed int64,
) (*deep.Neural, error) {
	random := rand.New(rand.NewSource(seed))

	return deep.NewNeural(&deep.Config{
		Inputs:     inputs,
		Layout:     []int{hidden, classes},
		Activation: deep.ActivationSigmoid,
		Mode:       deep.ModeMultiClass,
		Weight:     deep.NewNormal(random, 1, 0),
		Bias:       true,
	})
}

// TrainBinary trains a binary classifier on the samples.
func TrainBinary(
	network *deep.Neural, samples []Sample, iterations int, seed int64,
) error {
	examples := make(training.Examples, len(samples))
	for i, sample := range samples {
		response := []float64{0}
		if sample.Label {
			response[0] = 1
		}

		examples[i] = training.Example{
			Sparse:   sparseInput(sample.Input, sample.Sparse),
			Response: response,
		}
	}

	return train(network, examples, iterations, seed)
}

// TrainMultiClass trains a multi-class classifier on the samples.
func TrainMultiClass(
	network *deep.Neural, classes []string, samples []LabeledSample,
	iterations int, seed int64,
) error {
	classIndex := make(map[string]int, len(classes))
	for i, class := range classes {
		classIndex[class] = i
	}

	examples := make(training.Examples, 0, len(samples))
	for _, sample := range samples {
		index, ok := classIndex[sample.Label]
		if !ok {
			return fmt.Errorf("unknown label %q", sample.Label)
		}

		response := make([]float64, len(classes))
		response[index] = 1
		examples = append(examples, training.Example{
			Sparse:   sparseInput(sample.Input, sample.Sparse),
			Response: response,
		})
	}

	return train(network, examples, iterations, seed)
}

// PredictBinary returns the predicted binary label.
func PredictBinary(network *deep.Neural, input []float64) (bool, error) {
	return PredictBinarySparse(network, deep.NewSparse(input))
}

// PredictBinarySparse returns the predicted binary label of a sparse input.
func PredictBinarySparse(network *deep.Neural, input *deep.Sparse) (bool, error) {
	out, err := network.PredictSparse(input)
	if err != nil {
		return false, err
	}

	return out[0] > 0.5, nil
}

// PredictClass returns the most probable class.
func PredictClass(
	network *deep.Neural, classes []string, input []float64,
) (string, error) {
	return PredictClassSparse(network, classes, deep.NewSparse(input))
}

// PredictClassSparse returns the most probable class of a sparse input.
func PredictClassSparse(
	network *deep.Neural, classes []string, input *deep.Sparse,
) (string, error) {
	out, err := network.PredictSparse(input)
	if err != nil {
		return "", err
	}

	return classes[deep.ArgMax(out)], nil
}

func train(
	network *deep.Neural, examples training.Examples, iterations int,
	seed int64,
) error {
	random := rand.New(rand.NewSource(seed))
	solver := training.NewSGD(0.05, 0.1, 1e-6, true)
	batchSize := min(32, len(examples))
	parallelism := min(8, runtime.NumCPU())
	trainer := training.NewBatchTrainer(
		solver, 0, batchSize, parallelism, random)

	return trainer.Train(network, examples, examples, iterations)
}
