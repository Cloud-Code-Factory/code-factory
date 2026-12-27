package placement

import (
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Every kind of reason says what it does to each kind of work and has a sentence: one added without either fails here.
func TestEveryKindIsStatedAndSaid(t *testing.T) {
	for k := None + 1; k < kinds; k++ {
		for w := range works {
			if effects[k][w] == unstated {
				t.Errorf("kind %d: its effect on work %d isn't stated", k, w)
			}
		}
		if (Reason{Kind: k, said: workers.Says("in the words of what answered")}).String() == "" {
			t.Errorf("kind %d has no sentence", k)
		}
	}
}
