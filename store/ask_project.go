package store

import (
	"context"
	"errors"
)

// AskProject groups Ask conversations that share one distilled memory.
type AskProject struct {
	ID        int32
	UID       string
	CreatorID int32
	Title     string
	Memory    string
	CreatedTs int64
	UpdatedTs int64
}

// FindAskProject filters projects in list and get queries.
type FindAskProject struct {
	ID        *int32
	UID       *string
	CreatorID *int32
}

// UpdateAskProject replaces the editable fields of a project.
type UpdateAskProject struct {
	ID        int32
	Title     string
	Memory    string
	UpdatedTs int64
}

// DeleteAskProject identifies a project to remove. Its conversations stay and
// keep no project.
type DeleteAskProject struct {
	ID int32
}

// CreateAskProject stores a new project.
func (s *Store) CreateAskProject(ctx context.Context, create *AskProject) (*AskProject, error) {
	if create == nil {
		return nil, errors.New("ask project is required")
	}
	return s.driver.CreateAskProject(ctx, create)
}

// ListAskProjects returns the projects matching the filter, most recently updated first.
func (s *Store) ListAskProjects(ctx context.Context, find *FindAskProject) ([]*AskProject, error) {
	return s.driver.ListAskProjects(ctx, find)
}

// GetAskProject returns the first project matching the filter, or nil when none matches.
func (s *Store) GetAskProject(ctx context.Context, find *FindAskProject) (*AskProject, error) {
	return s.driver.GetAskProject(ctx, find)
}

// UpdateAskProject writes the project's fields and returns the stored row, or
// nil when the project no longer exists.
func (s *Store) UpdateAskProject(ctx context.Context, update *UpdateAskProject) (*AskProject, error) {
	if update == nil {
		return nil, errors.New("ask project update is required")
	}
	return s.driver.UpdateAskProject(ctx, update)
}

// DeleteAskProject removes a project and detaches its conversations from it.
func (s *Store) DeleteAskProject(ctx context.Context, delete *DeleteAskProject) error {
	if delete == nil {
		return errors.New("ask project deletion is required")
	}
	return s.driver.DeleteAskProject(ctx, delete)
}
