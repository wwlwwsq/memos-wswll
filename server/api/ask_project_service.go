package api

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/usememos/memos/core/memoqa"
	"github.com/usememos/memos/internal/ratelimit"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/provider/ai"
	"github.com/usememos/memos/store"
)

const (
	maxAskProjectTitleRunes      = 256
	maxAskConversationTopicRunes = 128
	maxAskMemoryExchanges        = 12
	maxAskMemoryQuestionRunes    = 300
	maxAskMemoryAnswerRunes      = 600
)

// ListAskProjects lists the authenticated caller's projects, most recently
// updated first.
func (s *APIService) ListAskProjects(ctx context.Context, _ *apipb.ListAskProjectsRequest) (*apipb.ListAskProjectsResponse, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user")
	}
	if user == nil {
		return nil, status.Error(codes.Unauthenticated, "user not authenticated")
	}
	projects, err := s.Store.ListAskProjects(ctx, &store.FindAskProject{CreatorID: &user.ID})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list projects: %v", err)
	}
	response := &apipb.ListAskProjectsResponse{AskProjects: make([]*apipb.AskProject, 0, len(projects))}
	for _, project := range projects {
		response.AskProjects = append(response.AskProjects, askProjectFromStore(project))
	}
	return response, nil
}

// GetAskProject gets one of the authenticated caller's projects.
func (s *APIService) GetAskProject(ctx context.Context, request *apipb.GetAskProjectRequest) (*apipb.AskProject, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user")
	}
	if user == nil {
		return nil, status.Error(codes.Unauthenticated, "user not authenticated")
	}
	project, err := s.resolveAskProject(ctx, user.ID, request.GetName())
	if err != nil {
		return nil, err
	}
	return askProjectFromStore(project), nil
}

// CreateAskProject creates a project with the authenticated caller as its owner.
func (s *APIService) CreateAskProject(ctx context.Context, request *apipb.CreateAskProjectRequest) (*apipb.AskProject, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user")
	}
	if user == nil {
		return nil, status.Error(codes.Unauthenticated, "user not authenticated")
	}
	if request.GetAskProject() == nil {
		return nil, status.Error(codes.InvalidArgument, "project is required")
	}
	title, err := normalizeAskProjectTitle(request.GetAskProject().GetTitle())
	if err != nil {
		return nil, err
	}
	memory, err := normalizeAskProjectMemory(request.GetAskProject().GetMemory())
	if err != nil {
		return nil, err
	}
	uid, err := ValidateAndGenerateUID("")
	if err != nil {
		return nil, err
	}
	created, err := s.Store.CreateAskProject(ctx, &store.AskProject{
		UID:       uid,
		CreatorID: user.ID,
		Title:     title,
		Memory:    memory,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to create project: %v", err)
	}
	return askProjectFromStore(created), nil
}

// UpdateAskProject updates a project's title or shared memory.
func (s *APIService) UpdateAskProject(ctx context.Context, request *apipb.UpdateAskProjectRequest) (*apipb.AskProject, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user")
	}
	if user == nil {
		return nil, status.Error(codes.Unauthenticated, "user not authenticated")
	}
	if request.GetAskProject() == nil {
		return nil, status.Error(codes.InvalidArgument, "project is required")
	}
	if request.GetUpdateMask() == nil || len(request.GetUpdateMask().GetPaths()) == 0 {
		return nil, status.Error(codes.InvalidArgument, "update mask is required")
	}
	project, err := s.resolveAskProject(ctx, user.ID, request.GetAskProject().GetName())
	if err != nil {
		return nil, err
	}
	update := &store.UpdateAskProject{
		ID:        project.ID,
		Title:     project.Title,
		Memory:    project.Memory,
		UpdatedTs: time.Now().Unix(),
	}
	for _, path := range request.GetUpdateMask().GetPaths() {
		switch path {
		case "title":
			title, err := normalizeAskProjectTitle(request.GetAskProject().GetTitle())
			if err != nil {
				return nil, err
			}
			update.Title = title
		case "memory":
			memory, err := normalizeAskProjectMemory(request.GetAskProject().GetMemory())
			if err != nil {
				return nil, err
			}
			update.Memory = memory
		default:
			return nil, status.Errorf(codes.InvalidArgument, "unsupported update mask path: %s", path)
		}
	}
	updated, err := s.Store.UpdateAskProject(ctx, update)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to update project: %v", err)
	}
	if updated == nil {
		return nil, status.Error(codes.NotFound, "project not found")
	}
	return askProjectFromStore(updated), nil
}

// DeleteAskProject deletes one of the authenticated caller's projects. Its
// conversations stay and belong to no project afterwards.
func (s *APIService) DeleteAskProject(ctx context.Context, request *apipb.DeleteAskProjectRequest) (*emptypb.Empty, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user")
	}
	if user == nil {
		return nil, status.Error(codes.Unauthenticated, "user not authenticated")
	}
	project, err := s.resolveAskProject(ctx, user.ID, request.GetName())
	if err != nil {
		return nil, err
	}
	if err := s.Store.DeleteAskProject(ctx, &store.DeleteAskProject{ID: project.ID}); err != nil {
		return nil, status.Errorf(codes.Internal, "failed to delete project: %v", err)
	}
	return &emptypb.Empty{}, nil
}

// RefreshAskProjectMemory distills the project's saved conversations and its
// current memory into a new shared memory with the configured text model, then
// stores it.
func (s *APIService) RefreshAskProjectMemory(ctx context.Context, request *apipb.RefreshAskProjectMemoryRequest) (*apipb.AskProject, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user")
	}
	if user == nil {
		return nil, status.Error(codes.Unauthenticated, "user not authenticated")
	}
	project, err := s.resolveAskProject(ctx, user.ID, request.GetName())
	if err != nil {
		return nil, err
	}
	projectID := project.ID
	conversations, err := s.Store.ListAskConversations(ctx, &store.FindAskConversation{CreatorID: &user.ID, ProjectID: &projectID})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list conversations: %v", err)
	}
	exchanges := askMemoryExchanges(conversations)
	if len(exchanges) == 0 {
		return askProjectFromStore(project), nil
	}
	setting, err := s.Store.GetInstanceAISetting(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get AI settings")
	}
	textConfig := setting.GetTextGeneration()
	if textConfig.GetProviderId() == "" || textConfig.GetModel() == "" {
		return nil, status.Error(codes.FailedPrecondition, "text generation is not configured")
	}
	textProvider, err := s.resolveAIProvider(setting, textConfig.GetProviderId())
	if err != nil {
		return nil, err
	}
	// Charged last, so only a request that reaches the provider spends the budget.
	if err := s.throttleAndCharge(ratelimit.ScopeAskUser, userKey(user.ID), 1); err != nil {
		return nil, err
	}
	memory, err := ai.SummarizeProjectMemory(ctx, textProvider, textConfig.GetModel(), project.Memory, exchanges)
	if err != nil {
		return nil, s.askProviderError(ctx, "ask_project_memory", textProvider, textConfig.GetModel(), "failed to refresh project memory: ", err)
	}
	updated, err := s.Store.UpdateAskProject(ctx, &store.UpdateAskProject{
		ID:        project.ID,
		Title:     project.Title,
		Memory:    memory,
		UpdatedTs: time.Now().Unix(),
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to update project memory: %v", err)
	}
	if updated == nil {
		return nil, status.Error(codes.NotFound, "project not found")
	}
	return askProjectFromStore(updated), nil
}

func (s *APIService) resolveAskProject(ctx context.Context, userID int32, name string) (*store.AskProject, error) {
	uid, err := ExtractAskProjectUIDFromName(name)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "%v", err)
	}
	project, err := s.Store.GetAskProject(ctx, &store.FindAskProject{UID: &uid, CreatorID: &userID})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get project: %v", err)
	}
	if project == nil {
		return nil, status.Error(codes.NotFound, "project not found")
	}
	return project, nil
}

func normalizeAskProjectTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return "", status.Error(codes.InvalidArgument, "project title is required")
	}
	if utf8.RuneCountInString(title) > maxAskProjectTitleRunes {
		return "", status.Errorf(codes.InvalidArgument, "project title must be at most %d characters", maxAskProjectTitleRunes)
	}
	return title, nil
}

func normalizeAskProjectMemory(memory string) (string, error) {
	memory = strings.TrimSpace(memory)
	if utf8.RuneCountInString(memory) > ai.MaxProjectMemoryRunes {
		return "", status.Errorf(codes.InvalidArgument, "project memory must be at most %d characters", ai.MaxProjectMemoryRunes)
	}
	return memory, nil
}

func askProjectFromStore(project *store.AskProject) *apipb.AskProject {
	return &apipb.AskProject{
		Name:       buildAskProjectName(project.UID),
		Title:      project.Title,
		Memory:     project.Memory,
		CreateTime: timestamppb.New(time.Unix(project.CreatedTs, 0)),
		UpdateTime: timestamppb.New(time.Unix(project.UpdatedTs, 0)),
	}
}

func askMemoryExchanges(conversations []*store.AskConversation) []ai.MemoryExchange {
	// Conversations arrive most recently updated first; walk them backwards so
	// the exchanges read in chronological order.
	exchanges := make([]ai.MemoryExchange, 0, maxAskMemoryExchanges)
	for index := len(conversations) - 1; index >= 0; index-- {
		turns, err := decodeAskConversationTurns(conversations[index].Turns)
		if err != nil {
			continue
		}
		for _, turn := range turns {
			if turn.GetStopped() || turn.GetError() != "" || strings.TrimSpace(turn.GetAnswer()) == "" {
				continue
			}
			question := memoqa.Excerpt(turn.GetQuestion(), maxAskMemoryQuestionRunes)
			answer := memoqa.Excerpt(memoqa.PlainAnswer(turn.GetAnswer()), maxAskMemoryAnswerRunes)
			if question == "" || answer == "" {
				continue
			}
			exchanges = append(exchanges, ai.MemoryExchange{Question: question, Answer: answer})
		}
	}
	if len(exchanges) > maxAskMemoryExchanges {
		exchanges = exchanges[len(exchanges)-maxAskMemoryExchanges:]
	}
	return exchanges
}
