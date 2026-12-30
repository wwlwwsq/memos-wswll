package memoqa

import (
	"math"
	"sort"
)

// DefaultRRFK is the rank constant of reciprocal rank fusion. It damps how
// fast the weight of a result falls off with its rank.
const DefaultRRFK = 60

// Fused is one document of the fused ranking. Ranks are 1-based and 0 when a
// retrieval leg did not return the document.
type Fused struct {
	ID          int32
	Score       float64
	VectorRank  int
	KeywordRank int
}

// scoreEpsilon absorbs floating-point noise when two fused scores are compared.
const scoreEpsilon = 1e-12

// FuseRRF merges the ranked ID lists of the vector and keyword legs by
// reciprocal rank fusion: every appearance adds 1/(k+rank) to the document's
// score. Results come best first; equal scores put the document with the
// better single-leg rank first, then the higher ID. A duplicate ID inside one
// leg counts once.
func FuseRRF(vectorIDs, keywordIDs []int32, k int) []Fused {
	if k <= 0 {
		k = DefaultRRFK
	}
	byID := make(map[int32]*Fused, len(vectorIDs)+len(keywordIDs))
	add := func(ids []int32, setRank func(*Fused, int)) {
		seen := make(map[int32]struct{}, len(ids))
		for index, id := range ids {
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			rank := index + 1
			entry, ok := byID[id]
			if !ok {
				entry = &Fused{ID: id}
				byID[id] = entry
			}
			setRank(entry, rank)
			entry.Score += 1 / float64(k+rank)
		}
	}
	add(vectorIDs, func(entry *Fused, rank int) { entry.VectorRank = rank })
	add(keywordIDs, func(entry *Fused, rank int) { entry.KeywordRank = rank })

	entries := make([]Fused, 0, len(byID))
	for _, entry := range byID {
		entries = append(entries, *entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		if math.Abs(entries[i].Score-entries[j].Score) > scoreEpsilon {
			return entries[i].Score > entries[j].Score
		}
		if bestI, bestJ := entries[i].bestRank(), entries[j].bestRank(); bestI != bestJ {
			return bestI < bestJ
		}
		return entries[i].ID > entries[j].ID
	})
	return entries
}

// bestRank is the better of the two leg ranks, or 0 when neither leg returned
// the document.
func (f Fused) bestRank() int {
	switch {
	case f.VectorRank == 0:
		return f.KeywordRank
	case f.KeywordRank == 0:
		return f.VectorRank
	default:
		return min(f.VectorRank, f.KeywordRank)
	}
}
