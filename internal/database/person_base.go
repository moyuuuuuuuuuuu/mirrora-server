package database

import (
	"context"
	"encoding/json"
	"mirror/server/internal/domain"
)

func (s *Store) InsertPersonBase(ctx context.Context, userID int64, base *domain.PersonBase) error {
	data, err := json.Marshal(base)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, "INSERT INTO person_bases(id,user_id,data,confirmed,created_at) VALUES(?,?,?,FALSE,?)", base.ID, userID, string(data), base.CreatedAt)
	return err
}
func (s *Store) GetPersonBase(ctx context.Context, userID int64, id string) (*domain.PersonBase, error) {
	var data string
	var confirmed bool
	if err := s.DB.QueryRowContext(ctx, "SELECT data,confirmed FROM person_bases WHERE id=? AND user_id=?", id, userID).Scan(&data, &confirmed); err != nil {
		return nil, err
	}
	var base domain.PersonBase
	if err := json.Unmarshal([]byte(data), &base); err != nil {
		return nil, err
	}
	base.Confirmed = confirmed
	return &base, nil
}
func (s *Store) ConfirmPersonBase(ctx context.Context, userID int64, id string) error {
	// The immutable base is looked up first; confirmation cannot change its assets.
	if _, err := s.GetPersonBase(ctx, userID, id); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, "UPDATE person_bases SET confirmed=TRUE WHERE id=? AND user_id=?", id, userID)
	return err
}
