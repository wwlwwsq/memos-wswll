package api

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

// maxAskTurnAnswerRunes caps a saved answer, which is far longer than a
// question but still bounded.
const maxAskTurnAnswerRunes = 64 * 1024

// ListAskConversations lists the authenticated caller's conversations, most
// recently updated first.
func (s *APIService) ListAskConversations(ctx context.Context, request *apipb.ListAskConversationsRequest) (*apipb.ListAskConversationsResponse, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user")
	}
	if user == nil {
		return nil, status.Error(codes.Unauthenticated, "user not authenticated")
	}
	find := &store.FindAskConversation{CreatorID: &user.ID}
	if projectName := strings.TrimSpace(request.GetProject()); projectName != "" {
		project, err := s.resolveAskProject(ctx, user.ID, projectName)
		if err != nil {
			return nil, err
		}
		find.ProjectID = &project.ID
	}
	conversations, err := s.Store.ListAskConversations(ctx, find)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list conversations: %v", err)
	}
	projectUIDs, err := s.askProjectUIDs(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	response := &apipb.ListAskConversationsResponse{AskConversations: make([]*apipb.AskConversation, 0, len(conversations))}
	for _, conversation := range conversations {
		converted, err := askConversationFromStore(conversation, projectUIDs[conversation.ProjectID])
		if err != nil {
			return nil, err
		}
		response.AskConversations = append(response.AskConversations, converted)
	}
	return response, nil
}

// GetAskConversation gets one of the authenticated caller's conversations with
// its turns.
func (s *APIService) GetAskConversation(ctx context.Context, request *apipb.GetAskConversationRequest) (*apipb.AskConversation, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user")
	}
	if user == nil {
		return nil, status.Error(codes.Unauthenticated, "user not authenticated")
	}
	conversation, err := s.resolveAskConversation(ctx, user.ID, request.GetName())
	if err != nil {
		return nil, err
	}
	return s.convertAskConversation(ctx, user.ID, conversation)
}

// CreateAskConversation creates a conversation with its topic, optional project
// and initial turns.
func (s *APIService) CreateAskConversation(ctx context.Context, request *apipb.CreateAskConversationRequest) (*apipb.AskConversation, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user")
	}
	if user == nil {
		return nil, status.Error(codes.Unauthenticated, "user not authenticated")
	}
	input := request.GetAskConversation()
	if input == nil {
		return nil, status.Error(codes.InvalidArgument, "conversation is required")
	}
	topic, err := normalizeAskConversationTopic(input.GetTopic())
	if err != nil {
		return nil, err
	}
	projectID := int32(0)
	if projectName := strings.TrimSpace(input.GetProject()); projectName != "" {
		project, err := s.resolveAskProject(ctx, user.ID, projectName)
		if err != nil {
			return nil, err
		}
		projectID = project.ID
	}
	turns := make([]*apipb.AskConversationTurn, 0, len(input.GetTurns()))
	for _, turn := range input.GetTurns() {
		normalized, err := normalizeAskConversationTurn(turn)
		if err != nil {
			return nil, err
		}
		turns = append(turns, normalized)
	}
	encodedTurns, err := encodeAskConversationTurns(turns)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to encode conversation turns: %v", err)
	}
	uid, err := ValidateAndGenerateUID("")
	if err != nil {
		return nil, err
	}
	created, err := s.Store.CreateAskConversation(ctx, &store.AskConversation{
		UID:       uid,
		CreatorID: user.ID,
		Topic:     topic,
		ProjectID: projectID,
		Turns:     encodedTurns,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to create conversation: %v", err)
	}
	return s.convertAskConversation(ctx, user.ID, created)
}

// UpdateAskConversation updates a conversation's topic or project.
func (s *APIService) UpdateAskConversation(ctx context.Context, request *apipb.UpdateAskConversationRequest) (*apipb.AskConversation, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user")
	}
	if user == nil {
		return nil, status.Error(codes.Unauthenticated, "user not authenticated")
	}
	if request.GetAskConversation() == nil {
		return nil, status.Error(codes.InvalidArgument, "conversation is required")
	}
	if request.GetUpdateMask() == nil || len(request.GetUpdateMask().GetPaths()) == 0 {
		return nil, status.Error(codes.InvalidArgument, "update mask is required")
	}
	conversation, err := s.resolveAskConversation(ctx, user.ID, request.GetAskConversation().GetName())
	if err != nil {
		return nil, err
	}
	update := &store.UpdateAskConversation{
		ID:        conversation.ID,
		Topic:     conversation.Topic,
		ProjectID: conversation.ProjectID,
		Turns:     conversation.Turns,
		UpdatedTs: time.Now().Unix(),
	}
	for _, path := range request.GetUpdateMask().GetPaths() {
		switch path {
		case "topic":
			topic, err := normalizeAskConversationTopic(request.GetAskConversation().GetTopic())
			if err != nil {
				return nil, err
			}
			update.Topic = topic
		case "project":
			projectName := strings.TrimSpace(request.GetAskConversation().GetProject())
			if projectName == "" {
				update.ProjectID = 0
				continue
			}
			project, err := s.resolveAskProject(ctx, user.ID, projectName)
			if err != nil {
				return nil, err
			}
			update.ProjectID = project.ID
		default:
			return nil, status.Errorf(codes.InvalidArgument, "unsupported update mask path: %s", path)
		}
	}
	updated, err := s.Store.UpdateAskConversation(ctx, update)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to update conversation: %v", err)
	}
	if updated == nil {
		return nil, status.Error(codes.NotFound, "conversation not found")
	}
	return s.convertAskConversation(ctx, user.ID, updated)
}

// DeleteAskConversation deletes one of the authenticated caller's conversations.
func (s *APIService) DeleteAskConversation(ctx context.Context, request *apipb.DeleteAskConversationRequest) (*emptypb.Empty, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user")
	}
	if user == nil {
		return nil, status.Error(codes.Unauthenticated, "user not authenticated")
	}
	conversation, err := s.resolveAskConversation(ctx, user.ID, request.GetName())
	if err != nil {
		return nil, err
	}
	if err := s.Store.DeleteAskConversation(ctx, &store.DeleteAskConversation{ID: conversation.ID}); err != nil {
		return nil, status.Errorf(codes.Internal, "failed to delete conversation: %v", err)
	}
	return &emptypb.Empty{}, nil
}

// AppendAskConversationTurn appends one saved turn to a conversation and
// returns the updated conversation.
func (s *APIService) AppendAskConversationTurn(ctx context.Context, request *apipb.AppendAskConversationTurnRequest) (*apipb.AskConversation, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user")
	}
	if user == nil {
		return nil, status.Error(codes.Unauthenticated, "user not authenticated")
	}
	uid, err := ExtractAskConversationUIDFromName(request.GetParent())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "%v", err)
	}
	turn, err := normalizeAskConversationTurn(request.GetTurn())
	if err != nil {
		return nil, err
	}
	conversation, err := s.Store.GetAskConversation(ctx, &store.FindAskConversation{UID: &uid, CreatorID: &user.ID})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get conversation: %v", err)
	}
	if conversation == nil {
		return nil, status.Error(codes.NotFound, "conversation not found")
	}
	turns, err := decodeAskConversationTurns(conversation.Turns)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to decode conversation turns: %v", err)
	}
	turns = append(turns, turn)
	encodedTurns, err := encodeAskConversationTurns(turns)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to encode conversation turns: %v", err)
	}
	updated, err := s.Store.UpdateAskConversation(ctx, &store.UpdateAskConversation{
		ID:        conversation.ID,
		Topic:     conversation.Topic,
		ProjectID: conversation.ProjectID,
		Turns:     encodedTurns,
		UpdatedTs: time.Now().Unix(),
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to append conversation turn: %v", err)
	}
	if updated == nil {
		return nil, status.Error(codes.NotFound, "conversation not found")
	}
	return s.convertAskConversation(ctx, user.ID, updated)
}

func (s *APIService) resolveAskConversation(ctx context.Context, userID int32, name string) (*store.AskConversation, error) {
	uid, err := ExtractAskConversationUIDFromName(name)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "%v", err)
	}
	conversation, err := s.Store.GetAskConversation(ctx, &store.FindAskConversation{UID: &uid, CreatorID: &userID})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get conversation: %v", err)
	}
	if conversation == nil {
		return nil, status.Error(codes.NotFound, "conversation not found")
	}
	return conversation, nil
}

func (s *APIService) askProjectUIDs(ctx context.Context, userID int32) (map[int32]string, error) {
	projects, err := s.Store.ListAskProjects(ctx, &store.FindAskProject{CreatorID: &userID})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list projects: %v", err)
	}
	projectUIDs := make(map[int32]string, len(projects))
	for _, project := range projects {
		projectUIDs[project.ID] = project.UID
	}
	return projectUIDs, nil
}

func (s *APIService) convertAskConversation(ctx context.Context, userID int32, conversation *store.AskConversation) (*apipb.AskConversation, error) {
	projectUID := ""
	if conversation.ProjectID != 0 {
		projectID := conversation.ProjectID
		project, err := s.Store.GetAskProject(ctx, &store.FindAskProject{ID: &projectID, CreatorID: &userID})
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to get project: %v", err)
		}
		if project != nil {
			projectUID = project.UID
		}
	}
	return askConversationFromStore(conversation, projectUID)
}

func askConversationFromStore(conversation *store.AskConversation, projectUID string) (*apipb.AskConversation, error) {
	turns, err := decodeAskConversationTurns(conversation.Turns)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to decode conversation turns: %v", err)
	}
	converted := &apipb.AskConversation{
		Name:       buildAskConversationName(conversation.UID),
		Topic:      conversation.Topic,
		Turns:      turns,
		CreateTime: timestamppb.New(time.Unix(conversation.CreatedTs, 0)),
		UpdateTime: timestamppb.New(time.Unix(conversation.UpdatedTs, 0)),
	}
	if projectUID != "" {
		converted.Project = buildAskProjectName(projectUID)
	}
	return converted, nil
}

func normalizeAskConversationTopic(topic string) (string, error) {
	topic = strings.TrimSpace(topic)
	if utf8.RuneCountInString(topic) > maxAskConversationTopicRunes {
		return "", status.Errorf(codes.InvalidArgument, "topic must be at most %d characters", maxAskConversationTopicRunes)
	}
	return topic, nil
}

func normalizeAskConversationTurn(turn *apipb.AskConversationTurn) (*apipb.AskConversationTurn, error) {
	if turn == nil {
		return nil, status.Error(codes.InvalidArgument, "turn is required")
	}
	question := strings.TrimSpace(turn.GetQuestion())
	if question == "" || utf8.RuneCountInString(question) > maxSemanticSearchQueryLength {
		return nil, status.Errorf(codes.InvalidArgument, "turn question must be 1 to %d characters", maxSemanticSearchQueryLength)
	}
	if utf8.RuneCountInString(turn.GetAnswer()) > maxAskTurnAnswerRunes {
		return nil, status.Errorf(codes.InvalidArgument, "turn answer must be at most %d characters", maxAskTurnAnswerRunes)
	}
	return &apipb.AskConversationTurn{
		Question:   question,
		Answer:     turn.GetAnswer(),
		Evidence:   turn.GetEvidence(),
		Conclusion: turn.GetConclusion(),
		Stopped:    turn.GetStopped(),
		Error:      turn.GetError(),
	}, nil
}

// encodeAskConversationTurns stores the turns as the JSON of an AskConversation
// carrying only its turns, so evidence timestamps and conclusions round-trip
// through protojson.
func encodeAskConversationTurns(turns []*apipb.AskConversationTurn) (string, error) {
	encoded, err := protojson.Marshal(&apipb.AskConversation{Turns: turns})
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func decodeAskConversationTurns(raw string) ([]*apipb.AskConversationTurn, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "[]" || trimmed == "{}" {
		return nil, nil
	}
	decoded := &apipb.AskConversation{}
	if err := protojson.Unmarshal([]byte(trimmed), decoded); err != nil {
		return nil, err
	}
	return decoded.GetTurns(), nil
}
