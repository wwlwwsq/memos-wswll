package mysql

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/usememos/memos/store"
)

func (d *DB) CreateAskProject(ctx context.Context, create *store.AskProject) (*store.AskProject, error) {
	result, err := d.db.ExecContext(ctx, "INSERT INTO `ask_project` (`uid`, `creator_id`, `title`, `memory`) VALUES (?, ?, ?, ?)", create.UID, create.CreatorID, create.Title, create.Memory)
	if err != nil {
		return nil, err
	}
	rawID, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}
	create.ID = int32(rawID)
	if err := d.db.QueryRowContext(ctx, "SELECT `created_ts`, `updated_ts` FROM `ask_project` WHERE `id` = ?", create.ID).Scan(&create.CreatedTs, &create.UpdatedTs); err != nil {
		return nil, err
	}
	return create, nil
}

func (d *DB) ListAskProjects(ctx context.Context, find *store.FindAskProject) ([]*store.AskProject, error) {
	where, args := []string{"1 = 1"}, []any{}
	if find.ID != nil {
		where, args = append(where, "`id` = ?"), append(args, *find.ID)
	}
	if find.UID != nil {
		where, args = append(where, "`uid` = ?"), append(args, *find.UID)
	}
	if find.CreatorID != nil {
		where, args = append(where, "`creator_id` = ?"), append(args, *find.CreatorID)
	}
	rows, err := d.db.QueryContext(ctx, `
		SELECT id, uid, creator_id, title, memory, created_ts, updated_ts
		FROM ask_project
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY updated_ts DESC, id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []*store.AskProject{}
	for rows.Next() {
		project := &store.AskProject{}
		if err := rows.Scan(&project.ID, &project.UID, &project.CreatorID, &project.Title, &project.Memory, &project.CreatedTs, &project.UpdatedTs); err != nil {
			return nil, err
		}
		list = append(list, project)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return list, nil
}

func (d *DB) GetAskProject(ctx context.Context, find *store.FindAskProject) (*store.AskProject, error) {
	where, args := []string{"1 = 1"}, []any{}
	if find.ID != nil {
		where, args = append(where, "`id` = ?"), append(args, *find.ID)
	}
	if find.UID != nil {
		where, args = append(where, "`uid` = ?"), append(args, *find.UID)
	}
	if find.CreatorID != nil {
		where, args = append(where, "`creator_id` = ?"), append(args, *find.CreatorID)
	}
	project := &store.AskProject{}
	err := d.db.QueryRowContext(ctx, `
		SELECT id, uid, creator_id, title, memory, created_ts, updated_ts
		FROM ask_project
		WHERE `+strings.Join(where, " AND ")+`
		LIMIT 1`, args...).Scan(
		&project.ID, &project.UID, &project.CreatorID, &project.Title, &project.Memory, &project.CreatedTs, &project.UpdatedTs,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return project, nil
}

func (d *DB) UpdateAskProject(ctx context.Context, update *store.UpdateAskProject) (*store.AskProject, error) {
	result, err := d.db.ExecContext(ctx, "UPDATE `ask_project` SET `title` = ?, `memory` = ?, `updated_ts` = ? WHERE `id` = ?", update.Title, update.Memory, update.UpdatedTs, update.ID)
	if err != nil {
		return nil, err
	}
	if rows, err := result.RowsAffected(); err != nil {
		return nil, err
	} else if rows == 0 {
		return nil, nil
	}
	return d.GetAskProject(ctx, &store.FindAskProject{ID: &update.ID})
}

func (d *DB) DeleteAskProject(ctx context.Context, delete *store.DeleteAskProject) error {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "UPDATE `ask_conversation` SET `project_id` = 0 WHERE `project_id` = ?", delete.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM `ask_project` WHERE `id` = ?", delete.ID); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) CreateAskConversation(ctx context.Context, create *store.AskConversation) (*store.AskConversation, error) {
	result, err := d.db.ExecContext(ctx, "INSERT INTO `ask_conversation` (`uid`, `creator_id`, `topic`, `project_id`, `turns`) VALUES (?, ?, ?, ?, ?)", create.UID, create.CreatorID, create.Topic, create.ProjectID, create.Turns)
	if err != nil {
		return nil, err
	}
	rawID, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}
	create.ID = int32(rawID)
	if err := d.db.QueryRowContext(ctx, "SELECT `created_ts`, `updated_ts` FROM `ask_conversation` WHERE `id` = ?", create.ID).Scan(&create.CreatedTs, &create.UpdatedTs); err != nil {
		return nil, err
	}
	return create, nil
}

func (d *DB) ListAskConversations(ctx context.Context, find *store.FindAskConversation) ([]*store.AskConversation, error) {
	where, args := []string{"1 = 1"}, []any{}
	if find.ID != nil {
		where, args = append(where, "`id` = ?"), append(args, *find.ID)
	}
	if find.UID != nil {
		where, args = append(where, "`uid` = ?"), append(args, *find.UID)
	}
	if find.CreatorID != nil {
		where, args = append(where, "`creator_id` = ?"), append(args, *find.CreatorID)
	}
	if find.ProjectID != nil {
		where, args = append(where, "`project_id` = ?"), append(args, *find.ProjectID)
	}
	rows, err := d.db.QueryContext(ctx, `
		SELECT id, uid, creator_id, topic, project_id, turns, created_ts, updated_ts
		FROM ask_conversation
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY updated_ts DESC, id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []*store.AskConversation{}
	for rows.Next() {
		conversation := &store.AskConversation{}
		if err := rows.Scan(&conversation.ID, &conversation.UID, &conversation.CreatorID, &conversation.Topic, &conversation.ProjectID, &conversation.Turns, &conversation.CreatedTs, &conversation.UpdatedTs); err != nil {
			return nil, err
		}
		list = append(list, conversation)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return list, nil
}

func (d *DB) GetAskConversation(ctx context.Context, find *store.FindAskConversation) (*store.AskConversation, error) {
	where, args := []string{"1 = 1"}, []any{}
	if find.ID != nil {
		where, args = append(where, "`id` = ?"), append(args, *find.ID)
	}
	if find.UID != nil {
		where, args = append(where, "`uid` = ?"), append(args, *find.UID)
	}
	if find.CreatorID != nil {
		where, args = append(where, "`creator_id` = ?"), append(args, *find.CreatorID)
	}
	if find.ProjectID != nil {
		where, args = append(where, "`project_id` = ?"), append(args, *find.ProjectID)
	}
	conversation := &store.AskConversation{}
	err := d.db.QueryRowContext(ctx, `
		SELECT id, uid, creator_id, topic, project_id, turns, created_ts, updated_ts
		FROM ask_conversation
		WHERE `+strings.Join(where, " AND ")+`
		LIMIT 1`, args...).Scan(
		&conversation.ID, &conversation.UID, &conversation.CreatorID, &conversation.Topic, &conversation.ProjectID, &conversation.Turns, &conversation.CreatedTs, &conversation.UpdatedTs,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return conversation, nil
}

func (d *DB) UpdateAskConversation(ctx context.Context, update *store.UpdateAskConversation) (*store.AskConversation, error) {
	result, err := d.db.ExecContext(ctx, "UPDATE `ask_conversation` SET `topic` = ?, `project_id` = ?, `turns` = ?, `updated_ts` = ? WHERE `id` = ?", update.Topic, update.ProjectID, update.Turns, update.UpdatedTs, update.ID)
	if err != nil {
		return nil, err
	}
	if rows, err := result.RowsAffected(); err != nil {
		return nil, err
	} else if rows == 0 {
		return nil, nil
	}
	return d.GetAskConversation(ctx, &store.FindAskConversation{ID: &update.ID})
}

func (d *DB) DeleteAskConversation(ctx context.Context, delete *store.DeleteAskConversation) error {
	_, err := d.db.ExecContext(ctx, "DELETE FROM `ask_conversation` WHERE `id` = ?", delete.ID)
	return err
}
