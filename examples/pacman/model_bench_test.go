package pacman

import (
	"math/rand"
	"os"
	"testing"
)

func benchmarkModel(b *testing.B, dir string) {
	if _, err := os.Stat(dir); err != nil {
		b.Skip("model assets missing, run task fetch-models")
	}
	p := newTestPacman(b)
	model, err := LoadModel(dir)
	if err != nil {
		b.Fatal(err)
	}

	active := make(map[string]bool)
	for _, state := range p.mach.ActiveStates(nil) {
		active[state] = true
	}
	legal := p.legalMoves()
	rng := rand.New(rand.NewSource(1))

	b.Run("Predict", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := model.Predict(active); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("BestMove", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := model.BestMove(p.mach, legal, rng); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkStatesAll(b *testing.B) {
	benchmarkModel(b, "testdata/inference/states-all")
}

func BenchmarkStatesSimple(b *testing.B) {
	benchmarkModel(b, "testdata/inference/states-simple")
}
