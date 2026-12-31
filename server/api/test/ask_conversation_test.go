package test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	apipb "github.com/usememos/memos/proto/gen/api"
	apiconnect "github.com/usememos/memos/proto/gen/api/apiconnect"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
)

func TestAskConversationsAndProjects(t *testing.T) {
	ctx := context.Background()
	ts := NewTestService(t)
	defer ts.Cleanup()

	_, err := ts.CreateHostUser(ctx, "admin")
	require.NoError(t, err)
	alice, err := ts.CreateRegularUser(ctx, "alice")
	require.NoError(t, err)
	aliceCtx := ts.CreateUserContext(ctx, alice.ID)
	bob, err := ts.CreateRegularUser(ctx, "bob")
	require.NoError(t, err)
	bobCtx := ts.CreateUserContext(ctx, bob.ID)

	createdTime := timestamppb.New(time.Unix(1766000000, 0))
	evidence := &apipb.AskEvidence{
		Number:     1,
		Memo:       "memos/abc",
		Snippet:    "手冲咖啡 92 度",
		CreateTime: createdTime,
		Tags:       []string{"coffee"},
		Sources:    []string{"vector", "keyword"},
		VectorRank: 1,
		KeywordRank: 2,
		Score:      0.5,
	}
	conclusion := &apipb.AskConclusion{Status: apipb.AskStatus_ASK_STATUS_ANSWERED, CitedNumbers: []int32{1}}

	t.Run("validates the caller and input", func(t *testing.T) {
		_, err := ts.Service.ListAskProjects(ctx, &apipb.ListAskProjectsRequest{})
		require.Equal(t, codes.Unauthenticated, status.Code(err))
		_, err = ts.Service.ListAskConversations(ctx, &apipb.ListAskConversationsRequest{})
		require.Equal(t, codes.Unauthenticated, status.Code(err))
		_, err = ts.Service.CreateAskProject(aliceCtx, &apipb.CreateAskProjectRequest{})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
		_, err = ts.Service.CreateAskProject(aliceCtx, &apipb.CreateAskProjectRequest{AskProject: &apipb.AskProject{Title: "   "}})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
		_, err = ts.Service.CreateAskConversation(aliceCtx, &apipb.CreateAskConversationRequest{})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
		_, err = ts.Service.CreateAskConversation(aliceCtx, &apipb.CreateAskConversationRequest{AskConversation: &apipb.AskConversation{
			Turns: []*apipb.AskConversationTurn{{Question: "  "}},
		}})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
		_, err = ts.Service.UpdateAskConversation(aliceCtx, &apipb.UpdateAskConversationRequest{
			AskConversation: &apipb.AskConversation{Name: "askConversations/missing"},
		})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	project, err := ts.Service.CreateAskProject(aliceCtx, &apipb.CreateAskProjectRequest{AskProject: &apipb.AskProject{
		Title:  "  咖啡研究  ",
		Memory: "  初步记忆  ",
	}})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(project.Name, "askProjects/"))
	require.Equal(t, "咖啡研究", project.Title)
	require.Equal(t, "初步记忆", project.Memory)
	require.NotNil(t, project.CreateTime)
	require.Positive(t, project.UpdateTime.AsTime().Unix())

	t.Run("keeps a project private to its owner", func(t *testing.T) {
		projects, err := ts.Service.ListAskProjects(aliceCtx, &apipb.ListAskProjectsRequest{})
		require.NoError(t, err)
		require.Len(t, projects.AskProjects, 1)
		require.Equal(t, project.Name, projects.AskProjects[0].Name)

		projects, err = ts.Service.ListAskProjects(bobCtx, &apipb.ListAskProjectsRequest{})
		require.NoError(t, err)
		require.Empty(t, projects.AskProjects)

		_, err = ts.Service.GetAskProject(bobCtx, &apipb.GetAskProjectRequest{Name: project.Name})
		require.Equal(t, codes.NotFound, status.Code(err))
		_, err = ts.Service.UpdateAskProject(bobCtx, &apipb.UpdateAskProjectRequest{
			AskProject: &apipb.AskProject{Name: project.Name, Title: "偷来的"},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}},
		})
		require.Equal(t, codes.NotFound, status.Code(err))
		_, err = ts.Service.DeleteAskProject(bobCtx, &apipb.DeleteAskProjectRequest{Name: project.Name})
		require.Equal(t, codes.NotFound, status.Code(err))
	})

	t.Run("updates the project title and memory by mask", func(t *testing.T) {
		updated, err := ts.Service.UpdateAskProject(aliceCtx, &apipb.UpdateAskProjectRequest{
			AskProject: &apipb.AskProject{Name: project.Name, Title: "  手冲咖啡  ", Memory: "  新的关键记忆  "},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title", "memory"}},
		})
		require.NoError(t, err)
		require.Equal(t, "手冲咖啡", updated.Title)
		require.Equal(t, "新的关键记忆", updated.Memory)

		titleOnly, err := ts.Service.UpdateAskProject(aliceCtx, &apipb.UpdateAskProjectRequest{
			AskProject: &apipb.AskProject{Name: project.Name, Title: "咖啡参数", Memory: "不应写入"},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}},
		})
		require.NoError(t, err)
		require.Equal(t, "咖啡参数", titleOnly.Title)
		require.Equal(t, "新的关键记忆", titleOnly.Memory)

		_, err = ts.Service.UpdateAskProject(aliceCtx, &apipb.UpdateAskProjectRequest{
			AskProject: &apipb.AskProject{Name: project.Name, Title: "x"},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"unknown"}},
		})
		require.Equal(t, codes.InvalidArgument, status.Code(err))

		_, err = ts.Service.UpdateAskProject(aliceCtx, &apipb.UpdateAskProjectRequest{
			AskProject: &apipb.AskProject{Name: project.Name, Memory: strings.Repeat("记", 4001)},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"memory"}},
		})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	var conversation *apipb.AskConversation
	t.Run("creates, appends and lists conversations", func(t *testing.T) {
		created, err := ts.Service.CreateAskConversation(aliceCtx, &apipb.CreateAskConversationRequest{AskConversation: &apipb.AskConversation{
			Topic:   "  冲煮  ",
			Project: project.Name,
			Turns: []*apipb.AskConversationTurn{{
				Question:   "  手冲咖啡参数是什么？  ",
				Answer:     "水温 92 度 [1]。",
				Evidence:   []*apipb.AskEvidence{evidence},
				Conclusion: conclusion,
			}},
		}})
		require.NoError(t, err)
		require.True(t, strings.HasPrefix(created.Name, "askConversations/"))
		require.Equal(t, "冲煮", created.Topic)
		require.Equal(t, project.Name, created.Project)
		require.Len(t, created.Turns, 1)
		require.Equal(t, "手冲咖啡参数是什么？", created.Turns[0].Question)
		require.Equal(t, "水温 92 度 [1]。", created.Turns[0].Answer)
		require.Equal(t, apipb.AskStatus_ASK_STATUS_ANSWERED, created.Turns[0].Conclusion.GetStatus())
		require.Equal(t, []int32{1}, created.Turns[0].Conclusion.GetCitedNumbers())
		require.Len(t, created.Turns[0].Evidence, 1)
		require.Equal(t, "memos/abc", created.Turns[0].Evidence[0].Memo)
		require.Equal(t, createdTime.AsTime().Unix(), created.Turns[0].Evidence[0].CreateTime.AsTime().Unix())
		conversation = created

		appended, err := ts.Service.AppendAskConversationTurn(aliceCtx, &apipb.AppendAskConversationTurnRequest{
			Parent: conversation.Name,
			Turn: &apipb.AskConversationTurn{
				Question: "那水温呢？",
				Answer:   "仍然是 92 度 [1]。",
				Evidence: []*apipb.AskEvidence{evidence},
			},
		})
		require.NoError(t, err)
		require.Len(t, appended.Turns, 2)
		require.Equal(t, "手冲咖啡参数是什么？", appended.Turns[0].Question)
		require.Equal(t, "那水温呢？", appended.Turns[1].Question)
		require.Equal(t, project.Name, appended.Project)
		conversation = appended

		listed, err := ts.Service.ListAskConversations(aliceCtx, &apipb.ListAskConversationsRequest{})
		require.NoError(t, err)
		require.Len(t, listed.AskConversations, 1)
		require.Equal(t, conversation.Name, listed.AskConversations[0].Name)
		require.Len(t, listed.AskConversations[0].Turns, 2)

		byProject, err := ts.Service.ListAskConversations(aliceCtx, &apipb.ListAskConversationsRequest{Project: project.Name})
		require.NoError(t, err)
		require.Len(t, byProject.AskConversations, 1)

		_, err = ts.Service.ListAskConversations(bobCtx, &apipb.ListAskConversationsRequest{Project: project.Name})
		require.Equal(t, codes.NotFound, status.Code(err))

		for _, name := range []string{conversation.Name} {
			_, err = ts.Service.GetAskConversation(bobCtx, &apipb.GetAskConversationRequest{Name: name})
			require.Equal(t, codes.NotFound, status.Code(err))
			_, err = ts.Service.AppendAskConversationTurn(bobCtx, &apipb.AppendAskConversationTurnRequest{Parent: name, Turn: &apipb.AskConversationTurn{Question: "偷看"}})
			require.Equal(t, codes.NotFound, status.Code(err))
			_, err = ts.Service.UpdateAskConversation(bobCtx, &apipb.UpdateAskConversationRequest{
				AskConversation: &apipb.AskConversation{Name: name, Topic: "偷看"},
				UpdateMask:      &fieldmaskpb.FieldMask{Paths: []string{"topic"}},
			})
			require.Equal(t, codes.NotFound, status.Code(err))
			_, err = ts.Service.DeleteAskConversation(bobCtx, &apipb.DeleteAskConversationRequest{Name: name})
			require.Equal(t, codes.NotFound, status.Code(err))
		}
	})

	t.Run("moves a conversation between topics and projects", func(t *testing.T) {
		updated, err := ts.Service.UpdateAskConversation(aliceCtx, &apipb.UpdateAskConversationRequest{
			AskConversation: &apipb.AskConversation{Name: conversation.Name, Topic: "  水温  "},
			UpdateMask:      &fieldmaskpb.FieldMask{Paths: []string{"topic"}},
		})
		require.NoError(t, err)
		require.Equal(t, "水温", updated.Topic)
		require.Len(t, updated.Turns, 2)
		require.Equal(t, project.Name, updated.Project)

		cleared, err := ts.Service.UpdateAskConversation(aliceCtx, &apipb.UpdateAskConversationRequest{
			AskConversation: &apipb.AskConversation{Name: conversation.Name},
			UpdateMask:      &fieldmaskpb.FieldMask{Paths: []string{"project"}},
		})
		require.NoError(t, err)
		require.Empty(t, cleared.Project)

		byProject, err := ts.Service.ListAskConversations(aliceCtx, &apipb.ListAskConversationsRequest{Project: project.Name})
		require.NoError(t, err)
		require.Empty(t, byProject.AskConversations)

		restored, err := ts.Service.UpdateAskConversation(aliceCtx, &apipb.UpdateAskConversationRequest{
			AskConversation: &apipb.AskConversation{Name: conversation.Name, Project: project.Name},
			UpdateMask:      &fieldmaskpb.FieldMask{Paths: []string{"project"}},
		})
		require.NoError(t, err)
		require.Equal(t, project.Name, restored.Project)

		_, err = ts.Service.UpdateAskConversation(aliceCtx, &apipb.UpdateAskConversationRequest{
			AskConversation: &apipb.AskConversation{Name: conversation.Name, Project: "askProjects/missing"},
			UpdateMask:      &fieldmaskpb.FieldMask{Paths: []string{"project"}},
		})
		require.Equal(t, codes.NotFound, status.Code(err))
	})

	t.Run("deleting a project keeps its conversations without one", func(t *testing.T) {
		_, err := ts.Service.DeleteAskProject(aliceCtx, &apipb.DeleteAskProjectRequest{Name: project.Name})
		require.NoError(t, err)
		_, err = ts.Service.GetAskProject(aliceCtx, &apipb.GetAskProjectRequest{Name: project.Name})
		require.Equal(t, codes.NotFound, status.Code(err))

		detached, err := ts.Service.GetAskConversation(aliceCtx, &apipb.GetAskConversationRequest{Name: conversation.Name})
		require.NoError(t, err)
		require.Empty(t, detached.Project)
		require.Len(t, detached.Turns, 2)

		_, err = ts.Service.DeleteAskConversation(aliceCtx, &apipb.DeleteAskConversationRequest{Name: conversation.Name})
		require.NoError(t, err)
		_, err = ts.Service.GetAskConversation(aliceCtx, &apipb.GetAskConversationRequest{Name: conversation.Name})
		require.Equal(t, codes.NotFound, status.Code(err))
		_, err = ts.Service.DeleteAskConversation(aliceCtx, &apipb.DeleteAskConversationRequest{Name: conversation.Name})
		require.Equal(t, codes.NotFound, status.Code(err))
	})
}

func TestAskMemosUsesProjectMemory(t *testing.T) {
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

	enableAsk(ctx, t, ts, embedder.server.URL, answerer.server.URL)
	_, err = ts.Service.CreateMemo(aliceCtx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{Content: "kyoto temples #travel", Visibility: apipb.Visibility_PRIVATE}})
	require.NoError(t, err)
	runIndexer(adminCtx, t, ts)

	project, err := ts.Service.CreateAskProject(aliceCtx, &apipb.CreateAskProjectRequest{AskProject: &apipb.AskProject{
		Title:  "京都行程",
		Memory: "用户喜欢 kyoto temples 和安静的寺庙",
	}})
	require.NoError(t, err)

	answerer.setReply("你已经写过京都寺庙 [1]。")
	result := askWithProject(ts, aliceCtx, "推荐哪里？", project.Name)
	require.NoError(t, result.err)
	require.NotNil(t, result.conclusion)
	require.Equal(t, apipb.AskStatus_ASK_STATUS_ANSWERED, result.conclusion.Status)
	require.NotEmpty(t, result.evidence, "the project memory brings the notes into retrieval")

	request := answerer.lastRequest()
	require.Len(t, request.Messages, 2)
	input := request.Messages[1].Content
	require.Contains(t, input, "Project memory:\n用户喜欢 kyoto temples 和安静的寺庙\n\n")
	require.Contains(t, input, "Question: 推荐哪里？")

	t.Run("refuses another caller's project", func(t *testing.T) {
		before := answerer.requestCount()
		result := askWithProject(ts, bobCtx, "推荐哪里？", project.Name)
		require.Equal(t, codes.NotFound, status.Code(result.err))
		require.Equal(t, before, answerer.requestCount())
	})
}

func TestRefreshAskProjectMemory(t *testing.T) {
	ctx := context.Background()
	ts := NewTestService(t)
	defer ts.Cleanup()
	embedder := newFakeEmbedder(t)
	answerer := newFakeAnswerer(t)
	_, err := ts.CreateHostUser(ctx, "admin")
	require.NoError(t, err)
	alice, err := ts.CreateRegularUser(ctx, "alice")
	require.NoError(t, err)
	aliceCtx := ts.CreateUserContext(ctx, alice.ID)
	bob, err := ts.CreateRegularUser(ctx, "bob")
	require.NoError(t, err)
	bobCtx := ts.CreateUserContext(ctx, bob.ID)
	enableAsk(ctx, t, ts, embedder.server.URL, answerer.server.URL)

	project, err := ts.Service.CreateAskProject(aliceCtx, &apipb.CreateAskProjectRequest{AskProject: &apipb.AskProject{
		Title:  "京都行程",
		Memory: "- 旧记忆：用户计划出行",
	}})
	require.NoError(t, err)

	t.Run("returns the project unchanged when there is nothing to distill", func(t *testing.T) {
		before := answerer.requestCount()
		refreshed, err := ts.Service.RefreshAskProjectMemory(aliceCtx, &apipb.RefreshAskProjectMemoryRequest{Name: project.Name})
		require.NoError(t, err)
		require.Equal(t, project.Memory, refreshed.Memory)
		require.Equal(t, before, answerer.requestCount())
	})

	_, err = ts.Service.CreateAskConversation(aliceCtx, &apipb.CreateAskConversationRequest{AskConversation: &apipb.AskConversation{
		Project: project.Name,
		Turns: []*apipb.AskConversationTurn{
			{Question: "京都去哪里？", Answer: "去京都看寺庙 [1]。", Conclusion: &apipb.AskConclusion{Status: apipb.AskStatus_ASK_STATUS_ANSWERED, CitedNumbers: []int32{1}}},
			{Question: "被中断的问题", Answer: "半截回答", Stopped: true},
			{Question: "失败的问题", Error: "provider unavailable"},
		},
	}})
	require.NoError(t, err)

	t.Run("distills the current memory with completed turns", func(t *testing.T) {
		answerer.setJSONReply(`{"memory":"- 用户计划去京都，偏好安静的寺庙"}`)
		before := answerer.requestCount()
		refreshed, err := ts.Service.RefreshAskProjectMemory(aliceCtx, &apipb.RefreshAskProjectMemoryRequest{Name: project.Name})
		require.NoError(t, err)
		require.Equal(t, "- 用户计划去京都，偏好安静的寺庙", refreshed.Memory)
		require.Equal(t, before+1, answerer.requestCount())

		request := answerer.lastRequest()
		require.False(t, request.Stream)
		require.Len(t, request.Messages, 2)
		require.Contains(t, request.Messages[1].Content, "旧记忆：用户计划出行")
		require.Contains(t, request.Messages[1].Content, "京都去哪里？")
		require.Contains(t, request.Messages[1].Content, "去京都看寺庙")
		require.NotContains(t, request.Messages[1].Content, "[1]")
		require.NotContains(t, request.Messages[1].Content, "被中断的问题")
		require.NotContains(t, request.Messages[1].Content, "失败的问题")

		stored, err := ts.Store.GetAskProject(ctx, &store.FindAskProject{UID: ptrString(strings.TrimPrefix(project.Name, "askProjects/")), CreatorID: &alice.ID})
		require.NoError(t, err)
		require.Equal(t, "- 用户计划去京都，偏好安静的寺庙", stored.Memory)

		_, err = ts.Service.RefreshAskProjectMemory(bobCtx, &apipb.RefreshAskProjectMemoryRequest{Name: project.Name})
		require.Equal(t, codes.NotFound, status.Code(err))
	})

	t.Run("keeps the stored memory when the provider fails", func(t *testing.T) {
		answerer.setFailure(http.StatusServiceUnavailable)
		_, err := ts.Service.RefreshAskProjectMemory(aliceCtx, &apipb.RefreshAskProjectMemoryRequest{Name: project.Name})
		answerer.setFailure(0)
		require.Equal(t, codes.Unavailable, status.Code(err))
		require.Equal(t, "AI_PROVIDER_ERROR", aiFailureReason(t, err))
		stored, err := ts.Service.GetAskProject(aliceCtx, &apipb.GetAskProjectRequest{Name: project.Name})
		require.NoError(t, err)
		require.Equal(t, "- 用户计划去京都，偏好安静的寺庙", stored.Memory)
	})
}

func TestAskConversationOverConnect(t *testing.T) {
	ctx := context.Background()
	ts := NewTestService(t)
	defer ts.Cleanup()
	alice, err := ts.CreateRegularUser(ctx, "alice")
	require.NoError(t, err)
	accessToken, _, err := auth.GenerateAccessTokenV2(
		alice.ID, alice.Username, string(alice.Role), string(alice.RowStatus), alice.PasswordHash, []byte(ts.Secret),
	)
	require.NoError(t, err)

	handler, err := ts.Service.NewHandler(ctx)
	require.NoError(t, err)
	server := httptest.NewServer(handler)
	defer server.Close()
	client := apiconnect.NewAskServiceClient(server.Client(), server.URL)

	created, err := client.CreateAskConversation(ctx, withAskAuth(accessToken, connect.NewRequest(&apipb.CreateAskConversationRequest{
		AskConversation: &apipb.AskConversation{
			Topic: "connect",
			Turns: []*apipb.AskConversationTurn{{Question: "hello", Answer: "hi [1]."}},
		},
	})))
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(created.Msg.Name, "askConversations/"))
	require.Equal(t, "connect", created.Msg.Topic)

	listed, err := client.ListAskConversations(ctx, withAskAuth(accessToken, connect.NewRequest(&apipb.ListAskConversationsRequest{})))
	require.NoError(t, err)
	require.Len(t, listed.Msg.AskConversations, 1)
	require.Equal(t, created.Msg.Name, listed.Msg.AskConversations[0].Name)

	appended, err := client.AppendAskConversationTurn(ctx, withAskAuth(accessToken, connect.NewRequest(&apipb.AppendAskConversationTurnRequest{
		Parent: created.Msg.Name,
		Turn:   &apipb.AskConversationTurn{Question: "again"},
	})))
	require.NoError(t, err)
	require.Len(t, appended.Msg.Turns, 2)
}

func withAskAuth[Req any](token string, request *connect.Request[Req]) *connect.Request[Req] {
	request.Header().Set("Authorization", "Bearer "+token)
	return request
}

func askWithProject(ts *TestService, ctx context.Context, query, project string) askResult {
	result := askResult{}
	request := &apipb.AskMemosRequest{Query: query, Project: project}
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

func ptrString(value string) *string {
	return &value
}
