package memoqa

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

func scoredIDs(scored []Scored) []int32 {
	ids := make([]int32, 0, len(scored))
	for _, item := range scored {
		ids = append(ids, item.ID)
	}
	return ids
}

func fusedIDs(fused []Fused) []int32 {
	ids := make([]int32, 0, len(fused))
	for _, item := range fused {
		ids = append(ids, item.ID)
	}
	return ids
}

func TestTokenize(t *testing.T) {
	require.Equal(t, []string{"hello", "world", "2026"}, Tokenize("Hello, WORLD! 2026"))
	require.Equal(t, []string{"学习", "习笔", "笔记"}, Tokenize("学习笔记"))
	require.Equal(t, []string{"我用", "go", "写笔", "笔记"}, Tokenize("我用 Go 写笔记"))
	require.Equal(t, []string{"学"}, Tokenize("学"))
	require.Empty(t, Tokenize("  ,.!?  "))
}

func TestRankKeyword(t *testing.T) {
	t.Run("orders matches by BM25 and drops unmatching documents", func(t *testing.T) {
		ranked := RankKeyword("Kyoto", []Document{
			{ID: 1, Content: "kyoto temples"},
			{ID: 2, Content: "kyoto kyoto"},
			{ID: 3, Content: "sourdough bread"},
		})
		require.Equal(t, []int32{2, 1}, scoredIDs(ranked))
		require.Positive(t, ranked[0].Score)
		require.Greater(t, ranked[0].Score, ranked[1].Score)
	})

	t.Run("matches Han bigrams", func(t *testing.T) {
		ranked := RankKeyword("学习笔记", []Document{
			{ID: 1, Content: "今天的学习笔记"},
			{ID: 2, Content: "学习笔记"},
			{ID: 3, Content: "完全无关"},
		})
		require.Equal(t, []int32{2, 1}, scoredIDs(ranked))
	})

	t.Run("counts tags as document text", func(t *testing.T) {
		ranked := RankKeyword("travel", []Document{
			{ID: 4, Content: "no tag in the body", Tags: []string{"travel"}},
			{ID: 5, Content: "unrelated"},
		})
		require.Equal(t, []int32{4}, scoredIDs(ranked))
	})

	t.Run("breaks ties toward the higher id", func(t *testing.T) {
		ranked := RankKeyword("kyoto", []Document{
			{ID: 3, Content: "kyoto"},
			{ID: 9, Content: "kyoto"},
		})
		require.Equal(t, []int32{9, 3}, scoredIDs(ranked))
	})

	t.Run("returns nothing without query terms or documents", func(t *testing.T) {
		require.Empty(t, RankKeyword("   ", []Document{{ID: 1, Content: "kyoto"}}))
		require.Empty(t, RankKeyword("kyoto", nil))
	})
}

func TestFuseRRF(t *testing.T) {
	t.Run("sums reciprocal ranks across both legs", func(t *testing.T) {
		fused := FuseRRF([]int32{1, 2, 3}, []int32{3, 4, 2}, DefaultRRFK)
		require.Equal(t, []int32{3, 2, 1, 4}, fusedIDs(fused))
		require.InDelta(t, 1.0/63+1.0/61, fused[0].Score, 1e-12)
		require.Equal(t, 3, fused[0].VectorRank)
		require.Equal(t, 1, fused[0].KeywordRank)
		require.InDelta(t, 1.0/62, fused[3].Score, 1e-12)
		require.Equal(t, 0, fused[3].VectorRank)
		require.Equal(t, 2, fused[3].KeywordRank)
	})

	t.Run("breaks equal scores toward the higher id", func(t *testing.T) {
		fused := FuseRRF([]int32{5}, []int32{6}, DefaultRRFK)
		require.Equal(t, []int32{6, 5}, fusedIDs(fused))
	})

	t.Run("counts a duplicate id once per leg", func(t *testing.T) {
		fused := FuseRRF([]int32{1, 1, 2}, nil, DefaultRRFK)
		require.Equal(t, []int32{1, 2}, fusedIDs(fused))
		require.InDelta(t, 1.0/61, fused[0].Score, 1e-12)
		require.Equal(t, 0, fused[0].KeywordRank)
	})

	t.Run("works with an empty leg", func(t *testing.T) {
		require.Equal(t, []int32{8}, fusedIDs(FuseRRF(nil, []int32{8}, DefaultRRFK)))
		require.Empty(t, FuseRRF(nil, nil, DefaultRRFK))
	})
}

func TestExcerpt(t *testing.T) {
	require.Equal(t, "hello world", Excerpt("  hello\n\n  world \t", 100))
	require.Equal(t, "abc", Excerpt("abc", 3))
	require.Equal(t, "ab…", Excerpt("abc", 2))
	require.Equal(t, "字字…", Excerpt("字字字", 2))
	require.Empty(t, Excerpt("abc", 0))
}

func TestBuildEvidence(t *testing.T) {
	long := strings.Repeat("字", MaxExcerptRunes+50)
	documents := []Document{
		{ID: 1, Content: "first memo", CreatedTs: 100, Tags: []string{"go"}},
		{ID: 2, Content: "second memo", CreatedTs: 200},
		{ID: 3, Content: long},
	}
	fused := []Fused{
		{ID: 2, Score: 0.9, KeywordRank: 1},
		{ID: 99, Score: 0.8, VectorRank: 2},
		{ID: 1, Score: 0.7, VectorRank: 1, KeywordRank: 2},
		{ID: 3, Score: 0.6, KeywordRank: 3},
		{ID: 2, Score: 0.5, KeywordRank: 4},
	}
	evidence := BuildEvidence(fused, documents, 3)
	require.Len(t, evidence, 3)
	require.Equal(t, 1, evidence[0].Number)
	require.Equal(t, int32(2), evidence[0].MemoID)
	require.Equal(t, 2, evidence[1].Number)
	require.Equal(t, int32(1), evidence[1].MemoID)
	require.Equal(t, []string{"go"}, evidence[1].Tags)
	require.Equal(t, int64(100), evidence[1].CreatedTs)
	require.Equal(t, 1, evidence[1].VectorRank)
	require.Equal(t, 2, evidence[1].KeywordRank)
	require.Equal(t, 3, evidence[2].Number)
	require.Equal(t, int32(3), evidence[2].MemoID)
	require.Equal(t, MaxExcerptRunes+1, utf8.RuneCountInString(evidence[2].Excerpt))
	require.True(t, strings.HasSuffix(evidence[2].Excerpt, "…"))
}

func TestBuildPrompt(t *testing.T) {
	prompt := BuildPrompt("Where did I go?", nil, []Evidence{
		{
			Number:    1,
			Excerpt:   "kyoto temples",
			Tags:      []string{"travel", "japan"},
			CreatedTs: time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC).Unix(),
		},
		{
			Number:  2,
			Excerpt: "sourdough",
		},
	}, "")
	require.Contains(t, prompt.Instruction, `"Notes:"`)
	require.Contains(t, prompt.Instruction, "[1]")
	require.Contains(t, prompt.Instruction, "Conversation so far")
	require.Contains(t, prompt.Instruction, "Project memory")
	require.Contains(t, prompt.Instruction, "Simplified Chinese by default")
	require.Equal(t, "Notes:\n[1] 2026-12-20, tags: #travel, #japan\nkyoto temples\n\n[2]\nsourdough\n\nQuestion: Where did I go?", prompt.Input)
}

func TestBuildPromptWithHistory(t *testing.T) {
	history := []Turn{
		{Question: "  Where did I go?  ", Answer: "You went to Kyoto [1]. The temples were quiet [1, 2] ."},
		{Question: "   ", Answer: "ignored"},
	}
	prompt := BuildPrompt("What food did I try?", history, []Evidence{{Number: 1, Excerpt: "kyoto temples"}}, "")
	require.Equal(t,
		"Notes:\n[1]\nkyoto temples\n\nConversation so far:\nUser: Where did I go?\nAssistant: You went to Kyoto. The temples were quiet.\n\nQuestion: What food did I try?",
		prompt.Input,
	)
}

func TestBuildPromptWithProjectMemory(t *testing.T) {
	history := []Turn{{Question: "Where did I go?", Answer: "You went to Kyoto [1]."}}
	prompt := BuildPrompt("What food did I try?", history, []Evidence{{Number: 1, Excerpt: "kyoto temples"}}, "  - The user is planning a Kyoto trip\n  - Prefers quiet temples  ")
	require.Equal(t,
		"Notes:\n[1]\nkyoto temples\n\nProject memory:\n- The user is planning a Kyoto trip\n  - Prefers quiet temples\n\nConversation so far:\nUser: Where did I go?\nAssistant: You went to Kyoto.\n\nQuestion: What food did I try?",
		prompt.Input,
	)
}

func TestBuildPromptKeepsRecentHistoryWithinLimits(t *testing.T) {
	history := make([]Turn, 0, MaxHistoryTurns+1)
	for index := range MaxHistoryTurns + 1 {
		history = append(history, Turn{Question: fmt.Sprintf("question %d", index), Answer: fmt.Sprintf("answer %d", index)})
	}
	prompt := BuildPrompt("follow up", history, []Evidence{{Number: 1, Excerpt: "note"}}, "")
	require.NotContains(t, prompt.Input, "question 0")
	require.NotContains(t, prompt.Input, "answer 0")
	for index := 1; index <= MaxHistoryTurns; index++ {
		require.Contains(t, prompt.Input, fmt.Sprintf("User: question %d\nAssistant: answer %d\n", index, index))
	}

	longQuestion := strings.Repeat("问", maxHistoryQuestionRunes+5)
	longAnswer := strings.Repeat("答", maxHistoryAnswerRunes+5)
	prompt = BuildPrompt("follow up", []Turn{{Question: longQuestion, Answer: longAnswer}}, nil, "")
	require.Contains(t, prompt.Input, "User: "+strings.Repeat("问", maxHistoryQuestionRunes)+"…\n")
	require.Contains(t, prompt.Input, "Assistant: "+strings.Repeat("答", maxHistoryAnswerRunes)+"…\n")
	require.NotContains(t, prompt.Input, longQuestion)
	require.NotContains(t, prompt.Input, longAnswer)
}

func TestRetrievalQuery(t *testing.T) {
	require.Equal(t, "kyoto", RetrievalQuery("kyoto", nil, ""))
	require.Equal(t, "kyoto", RetrievalQuery("kyoto", []Turn{
		{Question: "  kyoto  ", Answer: "ignored"},
		{Question: "   ", Answer: "ignored"},
	}, ""))
	require.Equal(t, "first\nsecond\nfollow up", RetrievalQuery("follow up", []Turn{
		{Question: "first", Answer: "a"},
		{Question: "second", Answer: "b"},
	}, ""))
	require.Equal(t, "second\nfollow up", RetrievalQuery("follow up", []Turn{
		{Question: "first", Answer: "a"},
		{Question: "second", Answer: "b"},
		{Question: "follow up", Answer: "c"},
	}, ""))
	require.Equal(t, "coffee notes\nsecond\nfollow up", RetrievalQuery("follow up", []Turn{
		{Question: "first", Answer: "a"},
		{Question: "second", Answer: "b"},
		{Question: "follow up", Answer: "c"},
	}, "coffee notes"))
	require.Equal(t, "kyoto", RetrievalQuery("kyoto", nil, "kyoto"), "a memory already in the question is not repeated")
	require.Equal(t, strings.Repeat("记", maxRetrievalProjectMemory)+"…\nfollow up", RetrievalQuery("follow up", nil, strings.Repeat("记", maxRetrievalProjectMemory+5)))
}

func TestPlainAnswer(t *testing.T) {
	require.Equal(t, "You went to Kyoto. The temples were quiet.", PlainAnswer("You went to Kyoto [1]. The temples were quiet [1, 2] ."))
}

func TestCitedNumbers(t *testing.T) {
	require.Equal(t, []int{2, 1, 3}, CitedNumbers("Temples [2] and food [1][2]. Also [9], [0], and [2, 3].", 3))
	require.Equal(t, []int{1}, CitedNumbers("see [1] and [x] and [12] and [1,4]", 2))
	require.Nil(t, CitedNumbers("no citations here", 3))
	require.Nil(t, CitedNumbers("[1]", 0))
}
