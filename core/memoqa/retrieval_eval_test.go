package memoqa_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/core/memoembedding"
	"github.com/usememos/memos/core/memoqa"
	"github.com/usememos/memos/provider/ai"
)

// retrievalEvalLegLimit matches the per-leg cap in AskService.AskMemos.
const retrievalEvalLegLimit = 20

type retrievalEvalDataset struct {
	Notes   []retrievalEvalNote  `json:"notes"`
	Queries []retrievalEvalQuery `json:"queries"`
}

type retrievalEvalNote struct {
	ID      int32    `json:"id"`
	Content string   `json:"content"`
	Tags    []string `json:"tags"`
}

type retrievalEvalQuery struct {
	Query    string `json:"query"`
	TargetID int32  `json:"target_id"`
}

type retrievalRankMetrics struct {
	RecallAt1  float64
	RecallAt3  float64
	RecallAt5  float64
	RecallAt10 float64
	MRRAt10    float64
}

// TestRetrievalEval measures Recall@K and MRR@10 of the keyword, vector and
// fused retrieval legs on a labeled Chinese note set. It talks to a local
// Ollama embedding model, so it only runs when MEMOS_RETRIEVAL_EVAL=1.
func TestRetrievalEval(t *testing.T) {
	if os.Getenv("MEMOS_RETRIEVAL_EVAL") != "1" {
		t.Skip("set MEMOS_RETRIEVAL_EVAL=1 to run the Ollama retrieval evaluation")
	}
	ctx := t.Context()
	raw, err := os.ReadFile(filepath.Join("testdata", "retrieval_eval.json"))
	require.NoError(t, err)
	var dataset retrievalEvalDataset
	require.NoError(t, json.Unmarshal(raw, &dataset))
	require.NotEmpty(t, dataset.Notes)
	require.NotEmpty(t, dataset.Queries)

	endpoint := os.Getenv("MEMOS_EVAL_OLLAMA_ENDPOINT")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:11434/v1"
	}
	model := os.Getenv("MEMOS_EVAL_EMBEDDING_MODEL")
	if model == "" {
		model = "qwen3-embedding:0.6b"
	}
	provider := ai.ProviderConfig{Type: ai.ProviderOllama, Endpoint: endpoint}
	minScore := memoembedding.MinScoreForModel(model)

	documents := make([]memoqa.Document, 0, len(dataset.Notes))
	noteTexts := make([]string, 0, len(dataset.Notes))
	noteIDs := make([]int32, 0, len(dataset.Notes))
	for _, note := range dataset.Notes {
		documents = append(documents, memoqa.Document{ID: note.ID, Content: note.Content, Tags: note.Tags})
		noteIDs = append(noteIDs, note.ID)
		noteTexts = append(noteTexts, memoembedding.IndexedText(note.Content))
	}
	noteEmbeddings, err := ai.Embed(ctx, provider, model, noteTexts, ai.EmbeddingDocument)
	require.NoError(t, err)
	require.Len(t, noteEmbeddings, len(dataset.Notes))

	vectors := make(map[int32][]float32, len(dataset.Notes))
	for i, noteID := range noteIDs {
		vectors[noteID] = normalizeRetrievalVector(noteEmbeddings[i])
	}

	queryTexts := make([]string, 0, len(dataset.Queries))
	targets := make([]int32, 0, len(dataset.Queries))
	for _, query := range dataset.Queries {
		queryTexts = append(queryTexts, query.Query)
		targets = append(targets, query.TargetID)
	}
	queryEmbeddings, err := ai.Embed(ctx, provider, model, queryTexts, ai.EmbeddingQuery)
	require.NoError(t, err)
	require.Len(t, queryEmbeddings, len(dataset.Queries))

	vectorRankings := make([][]int32, 0, len(dataset.Queries))
	keywordRankings := make([][]int32, 0, len(dataset.Queries))
	hybridRankings := make([][]int32, 0, len(dataset.Queries))
	for i, query := range dataset.Queries {
		vectorIDs := rankRetrievalVectors(normalizeRetrievalVector(queryEmbeddings[i]), noteIDs, vectors, minScore)
		keywordIDs := make([]int32, 0, retrievalEvalLegLimit)
		for _, scored := range memoqa.RankKeyword(query.Query, documents) {
			if len(keywordIDs) == retrievalEvalLegLimit {
				break
			}
			keywordIDs = append(keywordIDs, scored.ID)
		}
		fusedIDs := make([]int32, 0, retrievalEvalLegLimit)
		for _, entry := range memoqa.FuseRRF(vectorIDs, keywordIDs, memoqa.DefaultRRFK) {
			if len(fusedIDs) == retrievalEvalLegLimit {
				break
			}
			fusedIDs = append(fusedIDs, entry.ID)
		}
		vectorRankings = append(vectorRankings, vectorIDs)
		keywordRankings = append(keywordRankings, keywordIDs)
		hybridRankings = append(hybridRankings, fusedIDs)
		t.Logf("%02d target=%d vector=%d keyword=%d hybrid=%d :: %s",
			i+1, query.TargetID, retrievalRank(vectorIDs, query.TargetID), retrievalRank(keywordIDs, query.TargetID), retrievalRank(fusedIDs, query.TargetID), query.Query)
	}

	report := []struct {
		name    string
		metrics retrievalRankMetrics
	}{
		{"vector", computeRetrievalMetrics(vectorRankings, targets)},
		{"keyword", computeRetrievalMetrics(keywordRankings, targets)},
		{"hybrid", computeRetrievalMetrics(hybridRankings, targets)},
	}
	t.Logf("notes=%d queries=%d model=%s min_score=%.2f", len(dataset.Notes), len(dataset.Queries), model, minScore)
	for _, entry := range report {
		t.Logf("%-8s Recall@1=%.3f Recall@3=%.3f Recall@5=%.3f Recall@10=%.3f MRR@10=%.3f",
			entry.name, entry.metrics.RecallAt1, entry.metrics.RecallAt3, entry.metrics.RecallAt5, entry.metrics.RecallAt10, entry.metrics.MRRAt10)
	}
}

func rankRetrievalVectors(query []float32, ids []int32, vectors map[int32][]float32, minScore float32) []int32 {
	type scoredID struct {
		id    int32
		score float32
	}
	matches := make([]scoredID, 0, len(ids))
	for _, id := range ids {
		vector := vectors[id]
		if len(vector) != len(query) {
			continue
		}
		if score := dotRetrievalVectors(vector, query); score >= minScore {
			matches = append(matches, scoredID{id: id, score: score})
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].id > matches[j].id
	})
	ranked := make([]int32, 0, min(len(matches), retrievalEvalLegLimit))
	for i, match := range matches {
		if i == retrievalEvalLegLimit {
			break
		}
		ranked = append(ranked, match.id)
	}
	return ranked
}

func normalizeRetrievalVector(values []float32) []float32 {
	var sum float64
	for _, value := range values {
		sum += float64(value) * float64(value)
	}
	if sum == 0 || math.IsNaN(sum) || math.IsInf(sum, 0) {
		return nil
	}
	norm := math.Sqrt(sum)
	normalized := make([]float32, len(values))
	for i, value := range values {
		normalized[i] = float32(float64(value) / norm)
	}
	return normalized
}

func dotRetrievalVectors(a, b []float32) float32 {
	var sum float32
	for i := range a {
		sum += a[i] * b[i]
	}
	return sum
}

func retrievalRank(ids []int32, target int32) int {
	for index, id := range ids {
		if id == target {
			return index + 1
		}
	}
	return 0
}

func computeRetrievalMetrics(rankings [][]int32, targets []int32) retrievalRankMetrics {
	var metrics retrievalRankMetrics
	if len(rankings) == 0 {
		return metrics
	}
	for i, ranking := range rankings {
		rank := retrievalRank(ranking, targets[i])
		if rank == 0 {
			continue
		}
		if rank <= 1 {
			metrics.RecallAt1++
		}
		if rank <= 3 {
			metrics.RecallAt3++
		}
		if rank <= 5 {
			metrics.RecallAt5++
		}
		if rank <= 10 {
			metrics.RecallAt10++
			metrics.MRRAt10 += 1 / float64(rank)
		}
	}
	total := float64(len(rankings))
	metrics.RecallAt1 /= total
	metrics.RecallAt3 /= total
	metrics.RecallAt5 /= total
	metrics.RecallAt10 /= total
	metrics.MRRAt10 /= total
	return metrics
}
