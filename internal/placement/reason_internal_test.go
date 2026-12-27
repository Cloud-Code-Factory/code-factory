package placement

import "testing"

// Every kind of reason says what it does to each kind of work and has a sentence: one added without either fails here.
func TestEveryKindIsStatedAndSaid(t *testing.T) {
	for k := None + 1; k < kinds; k++ {
		for w := range works {
			if effects[k][w] == unstated {
				t.Errorf("kind %d: its effect on work %d isn't stated", k, w)
			}
		}
		if (Reason{Kind: k, said: "in Code Factory Cloud's words"}).String() == "" {
			t.Errorf("kind %d has no sentence", k)
		}
	}
}
