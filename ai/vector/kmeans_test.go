package vector

import (
	"math/rand"
	"reflect"
	"testing"

	"github.com/sharedcode/joltrin/ai"
)

func kmeansTestItems() []ai.Item[string] {
	r := rand.New(rand.NewSource(7))
	items := make([]ai.Item[string], 60)
	for i := range items {
		v := make([]float32, 8)
		for j := range v {
			v[j] = r.Float32()
		}
		items[i] = ai.Item[string]{ID: string(rune('a' + i%26)), Vector: v}
	}
	return items
}

func TestComputeCentroidsIsDeterministic(t *testing.T) {
	items := kmeansTestItems()
	first, err := ComputeCentroids(items, 5)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		again, err := ComputeCentroids(items, 5)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(first, again) {
			t.Fatalf("run %d gave different centroids for the same data", i)
		}
	}
}
