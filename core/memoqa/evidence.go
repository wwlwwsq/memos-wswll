package memoqa

import "strings"

// Limits on the evidence handed to the model.
const (
	// MaxEvidence is the greatest number of memos listed as evidence.
	MaxEvidence = 6
	// MaxExcerptRunes is the greatest excerpt length, in characters.
	MaxExcerptRunes = 600
)

// Evidence is one memo prepared for the answer prompt.
type Evidence struct {
	Number      int
	MemoID      int32
	Excerpt     string
	Tags        []string
	CreatedTs   int64
	Score       float64
	VectorRank  int
	KeywordRank int
}

// Excerpt reduces a memo to one line of at most limit characters, ending in an
// ellipsis when it was cut.
func Excerpt(content string, limit int) string {
	if limit <= 0 {
		return ""
	}
	text := strings.Join(strings.Fields(content), " ")
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

// BuildEvidence turns the fused ranking into numbered evidence, at most limit
// items, keeping the fused order. A document not found in documents is left
// out.
func BuildEvidence(fused []Fused, documents []Document, limit int) []Evidence {
	if limit <= 0 {
		limit = MaxEvidence
	}
	byID := make(map[int32]Document, len(documents))
	for _, document := range documents {
		byID[document.ID] = document
	}
	evidence := make([]Evidence, 0, min(limit, len(fused)))
	for _, entry := range fused {
		if len(evidence) == limit {
			break
		}
		document, ok := byID[entry.ID]
		if !ok {
			continue
		}
		evidence = append(evidence, Evidence{
			Number:      len(evidence) + 1,
			MemoID:      entry.ID,
			Excerpt:     Excerpt(document.Content, MaxExcerptRunes),
			Tags:        document.Tags,
			CreatedTs:   document.CreatedTs,
			Score:       entry.Score,
			VectorRank:  entry.VectorRank,
			KeywordRank: entry.KeywordRank,
		})
	}
	return evidence
}
