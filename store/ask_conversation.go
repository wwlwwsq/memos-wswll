package store

import (
	"context"
	"errors"
)

// AskConversation is a saved Ask conversation with its topic, optional project
// and serialized turns.
type AskConversation struct {
	ID        int32
	UID       string
	CreatorID int32
	Topic     string
	// ProjectID is 0 when the conversation belongs to no project.
	ProjectID int32
	// Turns holds the conversation turns encoded by the API layer.
	Turns     string
	CreatedTs int64
	UpdatedTs int64
}

// FindAskConversation filters conversations in list and get queries.
type FindAskConversation struct {
	ID        *int32
	UID       *string
	CreatorID *int32
	ProjectID *int32
}

// UpdateAskConversation replaces the editable fields of a conversation.
type UpdateAskConversation struct {
	ID        int32
	Topic     string
	ProjectID int32
	Turns     string
	UpdatedTs int64
}

// DeleteAskConversation identifies a conversation to remove.
type DeleteAskConversation struct {
	ID int32
}

// CreateAskConversation stores a new conversation.
func (s *Store) CreateAskConversation(ctx context.Context, create *AskConversation) (*AskConversation, error) {
	if create == nil {
		return nil, errors.New("ask conversation is required")
	}
	return s.driver.CreateAskConversation(ctx, create)
}

// ListAskConversations returns the matching conversations, most recently updated first.
func (s *Store) ListAskConversations(ctx context.Context, find *FindAskConversation) ([]*AskConversation, error) {
	return s.driver.ListAskConversations(ctx, find)
}

// GetAskConversation returns the first conversation matching the filter, or nil when none matches.
func (s *Store) GetAskConversation(ctx context.Context, find *FindAskConversation) (*AskConversation, error) {
	return s.driver.GetAskConversation(ctx, find)
}

// UpdateAskConversation writes the conversation's fields and returns the stored
// row, or nil when the conversation no longer exists.
func (s *Store) UpdateAskConversation(ctx context.Context, update *UpdateAskConversation) (*AskConversation, error) {
	if update == nil {
		return nil, errors.New("ask conversation update is required")
	}
	return s.driver.UpdateAskConversation(ctx, update)
}

// DeleteAskConversation removes a conversation.
func (s *Store) DeleteAskConversation(ctx context.Context, delete *DeleteAskConversation) error {
	if delete == nil {
		return errors.New("ask conversation deletion is required")
	}
	return s.driver.DeleteAskConversation(ctx, delete)
}
