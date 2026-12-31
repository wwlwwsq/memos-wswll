package test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/usememos/memos/internal/ratelimit"
	apipb "github.com/usememos/memos/proto/gen/api"
	apiconnect "github.com/usememos/memos/proto/gen/api/apiconnect"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
)

type fakeChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type fakeChatRequest struct {
	Model    string            `json:"model"`
	Stream   bool              `json:"stream"`
	Messages []fakeChatMessage `json:"messages"`
}

// fakeAnswerer is an OpenAI-compatible chat completions endpoint that streams
// a configured reply in two chunks.
type fakeAnswerer struct {
	server *httptest.Server

	mu        sync.Mutex
	reply     string
	jsonReply string
	failure   int
	requests  []fakeChatRequest
}

func newFakeAnswerer(t *testing.T) *fakeAnswerer {
	f := &fakeAnswerer{reply: "The notes mention it [1].", jsonReply: `{"memory":"- 用户喜欢手冲咖啡"}`}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/chat/completions", r.URL.Path)
		var request fakeChatRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		f.mu.Lock()
		f.requests = append(f.requests, request)
		failure := f.failure
		reply := f.reply
		jsonReply := f.jsonReply
		f.mu.Unlock()
		if failure != 0 {
			w.WriteHeader(failure)
			_, _ = w.Write([]byte(`{"error":{"message":"provider failed"}}`))
			return
		}
		if !request.Stream {
			w.Header().Set("Content-Type", "application/json")
			payload, err := json.Marshal(map[string]any{
				"id":      "chatcmpl-1",
				"object":  "chat.completion",
				"created": 1,
				"model":   request.Model,
				"choices": []map[string]any{{"index": 0, "message": map[string]any{"role": "assistant", "content": jsonReply}, "finish_reason": "stop"}},
			})
			require.NoError(t, err)
			_, _ = w.Write(payload)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		runes := []rune(reply)
		half := len(runes) / 2
		for _, chunk := range []string{string(runes[:half]), string(runes[half:])} {
			payload, err := json.Marshal(map[string]any{
				"id":      "chatcmpl-1",
				"object":  "chat.completion.chunk",
				"created": 1,
				"model":   request.Model,
				"choices": []map[string]any{{"index": 0, "delta": map[string]any{"content": chunk}, "finish_reason": nil}},
			})
			require.NoError(t, err)
			fmt.Fprintf(w, "data: %s\n\n", payload)
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeAnswerer) setReply(reply string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reply = reply
}

func (f *fakeAnswerer) setJSONReply(reply string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.jsonReply = reply
}

func (f *fakeAnswerer) setFailure(statusCode int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failure = statusCode
}

func (f *fakeAnswerer) requestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func (f *fakeAnswerer) lastRequest() fakeChatRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		return fakeChatRequest{}
	}
	return f.requests[len(f.requests)-1]
}

func enableAsk(ctx context.Context, t *testing.T, ts *TestService, embedEndpoint, answerEndpoint string) {
	_, err := ts.Store.UpsertInstanceSetting(ctx, &storepb.InstanceSetting{
		Key: storepb.InstanceSettingKey_AI,
		Value: &storepb.InstanceSetting_AiSetting{AiSetting: &storepb.InstanceAISetting{
			Providers: []*storepb.AIProviderConfig{
				{Id: "embedder", Title: "Embedder", Type: storepb.AIProviderType_OPENAI_COMPATIBLE, Endpoint: embedEndpoint + "/v1"},
				{Id: "writer", Title: "Writer", Type: storepb.AIProviderType_OPENAI_COMPATIBLE, Endpoint: answerEndpoint + "/v1"},
			},
			Embedding:      &storepb.EmbeddingConfig{ProviderId: "embedder", Model: "letters"},
			TextGeneration: &storepb.TextGenerationConfig{ProviderId: "writer", Model: "writer-model"},
		}},
	})
	require.NoError(t, err)
}

type askResult struct {
	events     []*apipb.AskMemosResponse
	evidence   []*apipb.AskEvidence
	answer     string
	conclusion *apipb.AskConclusion
	err        error
}

func ask(ts *TestService, ctx context.Context, query string) askResult {
	return askWithHistory(ts, ctx, query, nil)
}

func askWithHistory(ts *TestService, ctx context.Context, query string, history []*apipb.AskHistoryTurn) askResult {
	result := askResult{}
	request := &apipb.AskMemosRequest{Query: query, History: history}
	result.err = ts.Service.AskMemos(ctx, request, func(response *apipb.AskMemosResponse) error {
		result.events = append(result.events, response)
		switch event := response.Event.(type) {
		case *apipb.AskMemosResponse_Evidence:
			result.evidence = event.Evidence.GetItems()
		case *apipb.AskMemosResponse_TextDelta:
			result.answer += event.TextDelta
		case *apipb.AskMemosResponse_Conclusion:
			result.conclusion = event.Conclusion
		}
		return nil
	})
	return result
}

func aiFailureReason(t *testing.T, err error) string {
	t.Helper()
	for _, detail := range status.Convert(err).Details() {
		if info, ok := detail.(*errdetails.ErrorInfo); ok {
			return info.Reason
		}
	}
	return ""
}

func TestAskMemos(t *testing.T) {
	ctx := context.Background()
	ts := NewTestService(t)
	defer ts.Cleanup()
	embedder := newFakeEmbedder(t)
	answerer := newFakeAnswerer(t)

	admin, err := ts.CreateHostUser(ctx, "admin")
	require.NoError(t, err)
	adminCtx := ts.CreateUserContext(ctx, admin.ID)
	alice, err := ts.CreateRegularUser(ctx, "alice")
	require.NoError(t, err)
	aliceCtx := ts.CreateUserContext(ctx, alice.ID)
	bob, err := ts.CreateRegularUser(ctx, "bob")
	require.NoError(t, err)
	bobCtx := ts.CreateUserContext(ctx, bob.ID)

	t.Run("validates the caller and the query", func(t *testing.T) {
		result := ask(ts, ctx, "kyoto")
		require.Equal(t, codes.Unauthenticated, status.Code(result.err))
		result = ask(ts, aliceCtx, "   ")
		require.Equal(t, codes.InvalidArgument, status.Code(result.err))
		result = ask(ts, aliceCtx, strings.Repeat("字", 1025))
		require.Equal(t, codes.InvalidArgument, status.Code(result.err))
		result = ask(ts, aliceCtx, "kyoto")
		require.Equal(t, codes.FailedPrecondition, status.Code(result.err))
	})

	enableAsk(ctx, t, ts, embedder.server.URL, answerer.server.URL)
	create := func(ctx context.Context, content string, visibility apipb.Visibility) *apipb.Memo {
		memo, err := ts.Service.CreateMemo(ctx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{Content: content, Visibility: visibility}})
		require.NoError(t, err)
		return memo
	}
	create(aliceCtx, "kyoto temples #travel", apipb.Visibility_PUBLIC)
	create(aliceCtx, "kyoto ryokan notes", apipb.Visibility_PRIVATE)
	create(aliceCtx, "sourdough bread", apipb.Visibility_PUBLIC)
	create(bobCtx, "kyoto kyoto bob private", apipb.Visibility_PRIVATE)
	create(bobCtx, "kyoto bob public", apipb.Visibility_PUBLIC)
	archived := create(aliceCtx, "kyoto archived", apipb.Visibility_PRIVATE)
	_, err = ts.Service.UpdateMemo(aliceCtx, &apipb.UpdateMemoRequest{
		Memo:       &apipb.Memo{Name: archived.Name, State: apipb.State_ARCHIVED},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"state"}},
	})
	require.NoError(t, err)
	runIndexer(adminCtx, t, ts)

	t.Run("streams evidence, a cited answer and a conclusion", func(t *testing.T) {
		answerer.setReply("You visited Kyoto temples [1].")
		result := ask(ts, aliceCtx, "kyoto")
		require.NoError(t, result.err)
		require.NotNil(t, result.conclusion)
		require.Equal(t, apipb.AskStatus_ASK_STATUS_ANSWERED, result.conclusion.Status)
		require.Equal(t, []int32{1}, result.conclusion.CitedNumbers)
		require.Equal(t, "You visited Kyoto temples [1].", result.answer)

		require.NotEmpty(t, result.events)
		_, firstIsEvidence := result.events[0].Event.(*apipb.AskMemosResponse_Evidence)
		require.True(t, firstIsEvidence, "the evidence event comes before any answer text")
		_, lastIsConclusion := result.events[len(result.events)-1].Event.(*apipb.AskMemosResponse_Conclusion)
		require.True(t, lastIsConclusion)

		require.NotEmpty(t, result.evidence)
		memoNames := make([]string, 0, len(result.evidence))
		var temple *apipb.AskEvidence
		for index, item := range result.evidence {
			require.Equal(t, int32(index+1), item.Number)
			require.True(t, strings.HasPrefix(item.Memo, "memos/"))
			require.NotNil(t, item.CreateTime)
			require.Positive(t, item.CreateTime.AsTime().Unix())
			require.NotContains(t, item.Snippet, "bob private")
			require.NotContains(t, item.Snippet, "archived")
			require.NotEmpty(t, item.Sources)
			require.Positive(t, item.Score)
			memoNames = append(memoNames, item.Memo)
			if strings.Contains(item.Snippet, "kyoto temples") {
				temple = item
			}
		}
		require.Equal(t, len(memoNames), len(result.evidence), "no memo is listed twice")
		require.NotNil(t, temple, "a readable matching memo is evidence")
		require.Equal(t, []string{"travel"}, temple.Tags)
		require.ElementsMatch(t, []string{"vector", "keyword"}, temple.Sources)
		require.Positive(t, temple.VectorRank)
		require.Positive(t, temple.KeywordRank)

		request := answerer.lastRequest()
		require.Equal(t, "writer-model", request.Model)
		require.True(t, request.Stream)
		require.Len(t, request.Messages, 2)
		require.Equal(t, "system", request.Messages[0].Role)
		require.Contains(t, request.Messages[0].Content, "[1]")
		require.Equal(t, "user", request.Messages[1].Role)
		require.Contains(t, request.Messages[1].Content, "Question: kyoto")
		require.Contains(t, request.Messages[1].Content, "[1]")
	})

	t.Run("reports the cited numbers in order of first appearance", func(t *testing.T) {
		answerer.setReply("A [2], B [1][2], C [99].")
		result := ask(ts, aliceCtx, "kyoto temples")
		require.NoError(t, result.err)
		require.GreaterOrEqual(t, len(result.evidence), 2)
		require.Equal(t, apipb.AskStatus_ASK_STATUS_ANSWERED, result.conclusion.Status)
		require.Equal(t, []int32{2, 1}, result.conclusion.CitedNumbers)
	})

	t.Run("refuses without calling the text model when no memo is relevant", func(t *testing.T) {
		before := answerer.requestCount()
		result := ask(ts, aliceCtx, "qxzv")
		require.NoError(t, result.err)
		require.Len(t, result.events, 1)
		require.Empty(t, result.evidence)
		require.Empty(t, result.answer)
		require.NotNil(t, result.conclusion)
		require.Equal(t, apipb.AskStatus_ASK_STATUS_NO_RELEVANT_MEMOS, result.conclusion.Status)
		require.Empty(t, result.conclusion.CitedNumbers)
		require.Equal(t, before, answerer.requestCount())
	})

	t.Run("reports an answer that cites nothing", func(t *testing.T) {
		answerer.setReply("I could not find anything about that.")
		result := ask(ts, aliceCtx, "kyoto")
		require.NoError(t, result.err)
		require.NotEmpty(t, result.evidence)
		require.Equal(t, "I could not find anything about that.", result.answer)
		require.Equal(t, apipb.AskStatus_ASK_STATUS_UNCITED_ANSWER, result.conclusion.Status)
		require.Empty(t, result.conclusion.CitedNumbers)
	})

	t.Run("uses earlier turns to retrieve and understand a follow-up", func(t *testing.T) {
		answerer.setReply("You visited Kyoto temples [1].")
		result := askWithHistory(ts, aliceCtx, "qxzv", []*apipb.AskHistoryTurn{
			{Question: "kyoto", Answer: "You wrote about Kyoto temples [1]."},
			{Question: "   ", Answer: "ignored question"},
			{Question: "ignored answer", Answer: "   "},
		})
		require.NoError(t, result.err)
		require.NotNil(t, result.conclusion)
		require.Equal(t, apipb.AskStatus_ASK_STATUS_ANSWERED, result.conclusion.Status)
		require.NotEmpty(t, result.evidence, "the earlier question brings in the notes the follow-up is about")
		request := answerer.lastRequest()
		require.Len(t, request.Messages, 2)
		input := request.Messages[1].Content
		require.Contains(t, input, "Conversation so far:\nUser: kyoto\nAssistant: You wrote about Kyoto temples.\n\nQuestion: qxzv")
		require.NotContains(t, input, "ignored")
	})

	t.Run("reports provider failures with a reason", func(t *testing.T) {
		answerer.setFailure(http.StatusServiceUnavailable)
		result := ask(ts, aliceCtx, "kyoto ryokan")
		answerer.setFailure(0)
		require.Equal(t, codes.Unavailable, status.Code(result.err))
		require.Equal(t, "AI_PROVIDER_ERROR", aiFailureReason(t, result.err))

		embedder.failed = true
		result = ask(ts, aliceCtx, "a query not asked before")
		embedder.failed = false
		require.Equal(t, codes.Unavailable, status.Code(result.err))
		require.Equal(t, "AI_PROVIDER_ERROR", aiFailureReason(t, result.err))
	})

	t.Run("charges only a question that reaches a provider", func(t *testing.T) {
		limiter := ratelimit.NewMemoryLimiter(ratelimit.Policy{ratelimit.ScopeAskUser: {Limit: 1, Window: time.Hour}})
		ts.Service.RateLimiter = limiter
		defer func() { ts.Service.RateLimiter = nil }()

		// The embedding of "kyoto" was cached above, so only the text model is
		// called and that call spends the one unit.
		result := ask(ts, bobCtx, "kyoto")
		require.NoError(t, result.err)
		require.NotNil(t, result.conclusion)

		result = ask(ts, bobCtx, "kyoto ryokan")
		require.Equal(t, codes.ResourceExhausted, status.Code(result.err))
		require.Equal(t, "RATE_LIMITED", aiFailureReason(t, result.err))

		// The embedding of "qxzv" was cached above too, and it finds no evidence,
		// so the refusal never reaches a provider and is not charged.
		result = ask(ts, bobCtx, "qxzv")
		require.NoError(t, result.err)
		require.Equal(t, apipb.AskStatus_ASK_STATUS_NO_RELEVANT_MEMOS, result.conclusion.Status)
	})
}

func TestAskMemosOverConnect(t *testing.T) {
	ctx := context.Background()
	ts := NewTestService(t)
	defer ts.Cleanup()
	embedder := newFakeEmbedder(t)
	answerer := newFakeAnswerer(t)

	admin, err := ts.CreateHostUser(ctx, "admin")
	require.NoError(t, err)
	adminCtx := ts.CreateUserContext(ctx, admin.ID)
	alice, err := ts.CreateRegularUser(ctx, "alice")
	require.NoError(t, err)
	aliceCtx := ts.CreateUserContext(ctx, alice.ID)
	enableAsk(ctx, t, ts, embedder.server.URL, answerer.server.URL)
	_, err = ts.Service.CreateMemo(aliceCtx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{
		Content:    "kyoto temples #travel",
		Visibility: apipb.Visibility_PRIVATE,
	}})
	require.NoError(t, err)
	runIndexer(adminCtx, t, ts)

	handler, err := ts.Service.NewHandler(ctx)
	require.NoError(t, err)
	server := httptest.NewServer(handler)
	defer server.Close()
	client := apiconnect.NewAskServiceClient(server.Client(), server.URL)

	t.Run("refuses an anonymous stream at the interceptor", func(t *testing.T) {
		stream, err := client.AskMemos(ctx, connect.NewRequest(&apipb.AskMemosRequest{Query: "kyoto"}))
		if err == nil {
			for stream.Receive() {
			}
			err = stream.Err()
		}
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	})

	t.Run("streams evidence, text and conclusion to a signed-in caller", func(t *testing.T) {
		freshUser, err := ts.Store.GetUser(ctx, &store.FindUser{ID: &alice.ID})
		require.NoError(t, err)
		accessToken, _, err := auth.GenerateAccessTokenV2(
			freshUser.ID, freshUser.Username, string(freshUser.Role), string(freshUser.RowStatus), freshUser.PasswordHash, []byte(ts.Secret),
		)
		require.NoError(t, err)

		request := connect.NewRequest(&apipb.AskMemosRequest{Query: "kyoto"})
		request.Header().Set("Authorization", "Bearer "+accessToken)
		stream, err := client.AskMemos(ctx, request)
		require.NoError(t, err)
		var (
			evidence   []*apipb.AskEvidence
			answer     strings.Builder
			conclusion *apipb.AskConclusion
			eventTypes []string
		)
		for stream.Receive() {
			switch event := stream.Msg().Event.(type) {
			case *apipb.AskMemosResponse_Evidence:
				evidence = event.Evidence.GetItems()
				eventTypes = append(eventTypes, "evidence")
			case *apipb.AskMemosResponse_TextDelta:
				answer.WriteString(event.TextDelta)
				eventTypes = append(eventTypes, "text")
			case *apipb.AskMemosResponse_Conclusion:
				conclusion = event.Conclusion
				eventTypes = append(eventTypes, "conclusion")
			}
		}
		require.NoError(t, stream.Err())
		require.NotEmpty(t, evidence)
		require.Equal(t, "evidence", eventTypes[0])
		require.Equal(t, "conclusion", eventTypes[len(eventTypes)-1])
		require.Equal(t, answerer.reply, answer.String())
		require.NotNil(t, conclusion)
		require.Equal(t, apipb.AskStatus_ASK_STATUS_ANSWERED, conclusion.Status)
		require.Equal(t, []int32{1}, conclusion.CitedNumbers)
	})
}
