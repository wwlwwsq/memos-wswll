package memoqa

import (
	"regexp"
	"strconv"
	"strings"
)

// citationPattern matches a bracket holding one number or a comma-separated
// list of numbers, the two shapes a model writes citations in.
var citationPattern = regexp.MustCompile(`\[(\d+(?:\s*,\s*\d+)*)\]`)

// PlainAnswer drops citation markers from an answer and tidies the punctuation
// around the gaps they leave.
func PlainAnswer(answer string) string {
	plain := citationPattern.ReplaceAllString(answer, "")
	return historyPunctuationSpace.ReplaceAllString(plain, "$1")
}

// CitedNumbers returns the evidence numbers an answer cites, in order of first
// appearance. A number outside 1..count is ignored, and a number cited more
// than once is listed once.
func CitedNumbers(answer string, count int) []int {
	if count <= 0 {
		return nil
	}
	seen := make(map[int]struct{})
	var cited []int
	for _, match := range citationPattern.FindAllStringSubmatch(answer, -1) {
		for _, field := range strings.Split(match[1], ",") {
			number, err := strconv.Atoi(strings.TrimSpace(field))
			if err != nil || number < 1 || number > count {
				continue
			}
			if _, ok := seen[number]; ok {
				continue
			}
			seen[number] = struct{}{}
			cited = append(cited, number)
		}
	}
	return cited
}
