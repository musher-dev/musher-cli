package sqlitestore

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func TestKeyBetweenSortsBetween(t *testing.T) {
	t.Parallel()

	random := rand.New(rand.NewPCG(1, 2))
	keys := []string{keyBetween("", "")}

	for range 5000 {
		// Mostly beside one place, where keys grow the most.
		index := random.IntN(len(keys) + 1)
		if random.IntN(2) == 0 {
			index = min(1, len(keys))
		}

		low, high := "", ""
		if index > 0 {
			low = keys[index-1]
		}

		if index < len(keys) {
			high = keys[index]
		}

		key := keyBetween(low, high)
		if key <= low || (high != "" && key >= high) {
			t.Fatalf("keyBetween(%q, %q) = %q", low, high, key)
		}

		keys = slices.Insert(keys, index, key)
	}
}

func TestKeysAtTheEndsStayShort(t *testing.T) {
	t.Parallel()

	first, last := keyBetween("", ""), keyBetween("", "")
	for range 10_000 {
		first, last = keyBetween("", first), keyBetween(last, "")
	}

	if len(first) > 4 || len(last) > 4 {
		t.Errorf("after 10,000 each way the keys are %q and %q", first, last)
	}
}

func TestKeyBetweenAtTheEndOfTheIntegers(t *testing.T) {
	t.Parallel()

	smallest, largest := "A"+strings.Repeat("0", 26), "z"+strings.Repeat("z", 26)

	if key := keyBetween(largest, ""); key <= largest {
		t.Errorf("after the largest = %q", key)
	}

	if key := keyBetween("", smallest+"V"); key < smallest || key >= smallest+"V" {
		t.Errorf("before the smallest = %q", key)
	}
}
