package api

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/usememos/memos/core/memoembedding"
	"github.com/usememos/memos/core/memoqa"
	"github.com/usememos/memos/internal/ratelimit"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/provider/ai"
	"github.com/usememos/memos/store"
)

// maxRetrievalLeg caps how many results each retrieval leg contributes to the
// fusion, so one long list cannot drown out the other leg.
const maxRetrievalLeg = 20

// AskMemos answers a question from the memos the caller can read. It retrieves
// candidates with the vector and keyword legs, fuses and numbers the evidence,
// then streams the model's answer and ends with the citations it used.
func (s *APIService) AskMemos(ctx context.Context, request *apipb.AskMemosRequest, send func(*apipb.AskMemosResponse) error) error {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return status.Errorf(codes.Internal, "failed to get current user")
	}
	if user == nil {
		return status.Errorf(codes.Unauthenticated, "user not authenticated")
	}
	query := strings.TrimSpace(request.GetQuery())
	if query == "" || utf8.RuneCountInString(query) > maxSemanticSearchQueryLength {
		return status.Errorf(codes.InvalidArgument, "provide a query of 1 to %d characters", maxSemanticSearchQueryLength)
	}
	history := askHistoryFromProto(request.GetHistory())
	projectMemory := ""
	if projectName := strings.TrimSpace(request.GetProject()); projectName != "" {
		project, err := s.resolveAskProject(ctx, user.ID, projectName)
		if err != nil {
			return err
		}
		projectMemory = project.Memory
	}
	setting, err := s.Store.GetInstanceAISetting(ctx)
	if err != nil {
		return status.Errorf(codes.Internal, "failed to get AI settings")
	}
	textConfig := setting.GetTextGeneration()
	if textConfig.GetProviderId() == "" || textConfig.GetModel() == "" {
		return status.Errorf(codes.FailedPrecondition, "text generation is not configured")
	}
	textProvider, err := s.resolveAIProvider(setting, textConfig.GetProviderId())
	if err != nil {
		return err
	}
	embedConfig, ok := memoembedding.ConfigFromSetting(setting)
	if !ok || s.MemoEmbedding == nil {
		return status.Errorf(codes.FailedPrecondition, "semantic search is not configured")
	}

	// Retrieval and the answer both read only the memos this caller can see.
	accessScope, _, err := s.resolveMemoAccessScope(ctx)
	if err != nil {
		return status.Errorf(codes.Internal, "%v", err)
	}
	state := store.Normal
	memos, err := s.Store.ListMemos(ctx, &store.FindMemo{Access: accessScope, RowStatus: &state})
	if err != nil {
		return status.Errorf(codes.Internal, "failed to list memos: %v", err)
	}
	if len(memos) == 0 {
		return send(&apipb.AskMemosResponse{Event: &apipb.AskMemosResponse_Conclusion{Conclusion: noRelevantMemosConclusion()}})
	}

	memosByID := make(map[int32]*store.Memo, len(memos))
	documents := make([]memoqa.Document, 0, len(memos))
	candidates := make([]int32, 0, len(memos))
	for _, memo := range memos {
		memosByID[memo.ID] = memo
		documents = append(documents, memoqa.Document{
			ID:        memo.ID,
			Content:   memo.Content,
			Tags:      memo.Payload.GetTags(),
			CreatedTs: memo.CreatedTs,
		})
		candidates = append(candidates, memo.ID)
	}

	// A follow-up is embedded and keyword-matched together with the recent
	// questions and the project's shared memory so the notes they were about
	// are still in play.
	retrievalQuery := memoqa.RetrievalQuery(query, history, projectMemory)

	// Only a question that reaches the provider spends the budget. The vector
	// leg embeds the query unless it was embedded in the last few minutes; the
	// text leg is charged below when it is about to run.
	charged := false
	vector, cached := s.MemoEmbedding.CachedQuery(embedConfig, retrievalQuery)
	if !cached {
		if err := s.throttleAndCharge(ratelimit.ScopeAskUser, userKey(user.ID), 1); err != nil {
			return err
		}
		charged = true
		vector, err = s.MemoEmbedding.EmbedQuery(ctx, embedConfig, retrievalQuery)
		if err != nil {
			return s.askProviderError(ctx, "ask_retrieval", embedConfig.Provider, embedConfig.Model, "failed to search memos: ", err)
		}
	}
	vectorIDs, err := s.MemoEmbedding.Rank(ctx, embedConfig, vector, candidates)
	if err != nil {
		return status.Errorf(codes.Internal, "failed to rank memos: %v", err)
	}
	vectorIDs = vectorIDs[:min(len(vectorIDs), maxRetrievalLeg)]

	keywordScored := memoqa.RankKeyword(retrievalQuery, documents)
	keywordIDs := make([]int32, 0, min(len(keywordScored), maxRetrievalLeg))
	for _, scored := range keywordScored {
		if len(keywordIDs) == maxRetrievalLeg {
			break
		}
		keywordIDs = append(keywordIDs, scored.ID)
	}

	evidence := memoqa.BuildEvidence(memoqa.FuseRRF(vectorIDs, keywordIDs, memoqa.DefaultRRFK), documents, memoqa.MaxEvidence)
	if len(evidence) == 0 {
		return send(&apipb.AskMemosResponse{Event: &apipb.AskMemosResponse_Conclusion{Conclusion: noRelevantMemosConclusion()}})
	}
	if !charged {
		if err := s.throttleAndCharge(ratelimit.ScopeAskUser, userKey(user.ID), 1); err != nil {
			return err
		}
	}
	if err := send(&apipb.AskMemosResponse{Event: &apipb.AskMemosResponse_Evidence{Evidence: buildEvidenceEvent(evidence, memosByID)}}); err != nil {
		return status.Errorf(codes.Internal, "failed to send answer stream")
	}

	prompt := memoqa.BuildPrompt(query, history, evidence, projectMemory)
	var answer strings.Builder
	var sendErr error
	err = ai.StreamText(ctx, textProvider, textConfig.GetModel(), prompt.Instruction, prompt.Input, func(delta string) error {
		if err := send(&apipb.AskMemosResponse{Event: &apipb.AskMemosResponse_TextDelta{TextDelta: delta}}); err != nil {
			sendErr = err
			return err
		}
		answer.WriteString(delta)
		return nil
	})
	if sendErr != nil {
		return status.Errorf(codes.Internal, "failed to send answer stream")
	}
	if err != nil {
		return s.askProviderError(ctx, "ask_answer", textProvider, textConfig.GetModel(), "failed to answer from memos: ", err)
	}

	cited := memoqa.CitedNumbers(answer.String(), len(evidence))
	conclusion := &apipb.AskConclusion{
		Status:       apipb.AskStatus_ASK_STATUS_UNCITED_ANSWER,
		CitedNumbers: make([]int32, 0, len(cited)),
	}
	if len(cited) > 0 {
		conclusion.Status = apipb.AskStatus_ASK_STATUS_ANSWERED
	}
	for _, number := range cited {
		conclusion.CitedNumbers = append(conclusion.CitedNumbers, int32(number))
	}
	if err := send(&apipb.AskMemosResponse{Event: &apipb.AskMemosResponse_Conclusion{Conclusion: conclusion}}); err != nil {
		return status.Errorf(codes.Internal, "failed to send answer stream")
	}
	return nil
}

// askProviderError maps a failed provider call to the fixed error the caller
// sees and logs the cause. A caller that went away gets its own status back.
func (s *APIService) askProviderError(ctx context.Context, operation string, provider ai.ProviderConfig, model, prefix string, err error) error {
	if ctx.Err() != nil {
		return status.FromContextError(ctx.Err()).Err()
	}
	failure := ai.ClassifyFailure(err)
	logAIFailure(operation, provider, model, failure)
	return newAIFailureError(prefix, provider, failure)
}

func noRelevantMemosConclusion() *apipb.AskConclusion {
	return &apipb.AskConclusion{Status: apipb.AskStatus_ASK_STATUS_NO_RELEVANT_MEMOS}
}

// askHistoryFromProto keeps the recent usable exchanges and drops empty ones.
func askHistoryFromProto(items []*apipb.AskHistoryTurn) []memoqa.Turn {
	if len(items) == 0 {
		return nil
	}
	history := make([]memoqa.Turn, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		question := strings.TrimSpace(item.GetQuestion())
		answer := strings.TrimSpace(item.GetAnswer())
		if question == "" || answer == "" {
			continue
		}
		history = append(history, memoqa.Turn{Question: question, Answer: answer})
	}
	if len(history) > memoqa.MaxHistoryTurns {
		history = history[len(history)-memoqa.MaxHistoryTurns:]
	}
	return history
}

func buildEvidenceEvent(evidence []memoqa.Evidence, memosByID map[int32]*store.Memo) *apipb.AskEvidenceEvent {
	items := make([]*apipb.AskEvidence, 0, len(evidence))
	for _, item := range evidence {
		memo := memosByID[item.MemoID]
		if memo == nil {
			continue
		}
		sources := make([]string, 0, 2)
		if item.VectorRank > 0 {
			sources = append(sources, "vector")
		}
		if item.KeywordRank > 0 {
			sources = append(sources, "keyword")
		}
		items = append(items, &apipb.AskEvidence{
			Number:      int32(item.Number),
			Memo:        buildMemoName(memo.UID),
			Snippet:     item.Excerpt,
			CreateTime:  timestamppb.New(time.Unix(item.CreatedTs, 0)),
			Tags:        item.Tags,
			Sources:     sources,
			VectorRank:  int32(item.VectorRank),
			KeywordRank: int32(item.KeywordRank),
			Score:       item.Score,
		})
	}
	return &apipb.AskEvidenceEvent{Items: items}
}
