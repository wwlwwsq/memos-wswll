package memoqa

import (
	"math"
	"sort"
)

// Document is a memo as the keyword ranking sees it.
type Document struct {
	ID        int32
	Content   string
	Tags      []string
	CreatedTs int64
}

// Scored is a document the keyword ranking matched.
type Scored struct {
	ID    int32
	Score float64
}

// BM25 parameters: k1 bounds how much term frequency counts, and b sets how
// strongly document length normalizes it.
const (
	bm25K1 = 1.2
	bm25B  = 0.75
)

// RankKeyword ranks the documents that share at least one term with the query
// by BM25, best first. Ties break toward the higher memo ID. A document's tags
// count as part of its text.
func RankKeyword(query string, documents []Document) []Scored {
	queryTerms := uniqueTerms(Tokenize(query))
	if len(queryTerms) == 0 || len(documents) == 0 {
		return nil
	}
	type docTerms struct {
		id     int32
		length int
		tf     map[string]int
	}
	parsed := make([]docTerms, 0, len(documents))
	documentFrequency := make(map[string]int)
	totalLength := 0
	for _, document := range documents {
		terms := Tokenize(document.Content)
		for _, tag := range document.Tags {
			terms = append(terms, Tokenize(tag)...)
		}
		tf := make(map[string]int, len(terms))
		for _, term := range terms {
			tf[term]++
			if tf[term] == 1 {
				documentFrequency[term]++
			}
		}
		parsed = append(parsed, docTerms{id: document.ID, length: len(terms), tf: tf})
		totalLength += len(terms)
	}
	totalDocuments := float64(len(documents))
	averageLength := float64(totalLength) / totalDocuments

	scores := make([]Scored, 0, len(documents))
	for _, document := range parsed {
		score := 0.0
		for _, term := range queryTerms {
			frequency := document.tf[term]
			if frequency == 0 {
				continue
			}
			idf := math.Log(1 + (totalDocuments-float64(documentFrequency[term])+0.5)/(float64(documentFrequency[term])+0.5))
			denominator := float64(frequency) + bm25K1*(1-bm25B+bm25B*float64(document.length)/averageLength)
			score += idf * float64(frequency) * (bm25K1 + 1) / denominator
		}
		if score > 0 {
			scores = append(scores, Scored{ID: document.id, Score: score})
		}
	}
	sort.Slice(scores, func(i, j int) bool {
		if scores[i].Score != scores[j].Score {
			return scores[i].Score > scores[j].Score
		}
		return scores[i].ID > scores[j].ID
	})
	return scores
}
