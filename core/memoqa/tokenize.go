// Package memoqa turns a question into evidence drawn from a caller's memos:
// keyword ranking, reciprocal rank fusion with a vector ranking, evidence
// excerpts, the prompt handed to the text model, and the citations read back.
package memoqa

import (
	"strings"
	"unicode"
)

// Tokenize splits text into search terms. Latin words and numbers are
// lowercased; a run of Han characters yields its overlapping bigrams, or the
// single character when the run has one. Everything else separates terms.
func Tokenize(text string) []string {
	var (
		terms []string
		word  strings.Builder
		han   []rune
	)
	flushWord := func() {
		if word.Len() > 0 {
			terms = append(terms, word.String())
			word.Reset()
		}
	}
	flushHan := func() {
		switch {
		case len(han) == 1:
			terms = append(terms, string(han))
		case len(han) > 1:
			for i := 0; i+1 < len(han); i++ {
				terms = append(terms, string(han[i:i+2]))
			}
		}
		han = han[:0]
	}
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Han, r):
			flushWord()
			han = append(han, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushHan()
			word.WriteRune(unicode.ToLower(r))
		default:
			flushWord()
			flushHan()
		}
	}
	flushWord()
	flushHan()
	return terms
}

// uniqueTerms returns the terms in first-appearance order without repeats.
func uniqueTerms(terms []string) []string {
	seen := make(map[string]struct{}, len(terms))
	unique := make([]string, 0, len(terms))
	for _, term := range terms {
		if _, ok := seen[term]; ok {
			continue
		}
		seen[term] = struct{}{}
		unique = append(unique, term)
	}
	return unique
}
