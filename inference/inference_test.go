package inference

import (
	"testing"

	am "github.com/pancsta/asyncmachine-go/pkg/machine"
)

func TestNetworks(t *testing.T) {
	// binary OR
	binary, err := NewBinaryNetwork(2, 4, 1)
	if err != nil {
		t.Fatal(err)
	}
	binarySamples := []Sample{
		{Input: []float64{0, 0}, Label: false},
		{Input: []float64{0, 1}, Label: true},
		{Input: []float64{1, 0}, Label: true},
		{Input: []float64{1, 1}, Label: true},
	}
	if err := TrainBinary(binary, binarySamples, 500, 1); err != nil {
		t.Fatal(err)
	}
	for _, sample := range binarySamples {
		got, err := PredictBinary(binary, sample.Input)
		if err != nil {
			t.Fatal(err)
		}
		if got != sample.Label {
			t.Errorf("input %v: expected %v, got %v",
				sample.Input, sample.Label, got)
		}
	}

	// 3-class one-hot
	classes := []string{"A", "B", "C"}
	multi, err := NewMultiClassNetwork(3, len(classes), 4, 1)
	if err != nil {
		t.Fatal(err)
	}
	multiSamples := []LabeledSample{
		{Input: []float64{1, 0, 0}, Label: "A"},
		{Input: []float64{0, 1, 0}, Label: "B"},
		{Input: []float64{0, 0, 1}, Label: "C"},
	}
	if err := TrainMultiClass(multi, classes, multiSamples, 500, 1); err != nil {
		t.Fatal(err)
	}
	for _, sample := range multiSamples {
		got, err := PredictClass(multi, classes, sample.Input)
		if err != nil {
			t.Fatal(err)
		}
		if got != sample.Label {
			t.Errorf("input %v: expected %s, got %s",
				sample.Input, sample.Label, got)
		}
	}
}

func TestMatrixToInput(t *testing.T) {
	names := am.S{"A", "B", "C"}
	// rows: active before, called, steps (A, B, C), ticks, active after
	matrix := [][]int{
		{1, 0, 1},
		{0, 1, 0},
		{0, 0, 0},
		{2, 0, 0},
		{0, 3, 0},
		{0, 0, 0},
		{1, 0, 0},
	}
	res := MatrixResult{Matrix: matrix, Called: am.S{"B"}}

	input, err := MatrixToInput(res, names)
	if err != nil {
		t.Fatal(err)
	}

	// active before + called + steps of the called state
	want := []float64{1, 0, 1, 0, 1, 0, 0, 0, 3}
	if len(input) != len(want) {
		t.Fatalf("expected %d values, got %d", len(want), len(input))
	}
	for i := range want {
		if input[i] != want[i] {
			t.Errorf("index %d: expected %v, got %v", i, want[i], input[i])
		}
	}

	// invalid called state
	if _, err := MatrixToInput(
		MatrixResult{Matrix: matrix, Called: am.S{"D"}}, names,
	); err == nil {
		t.Error("expected an error for an unknown state")
	}
}
