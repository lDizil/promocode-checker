package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/lDizil/promocode-checker/backend/internal/auth"
)

var _ auth.UserStore = (*CatalogStore)(nil)

func (s *CatalogStore) GetUserByAuthSubject(ctx context.Context, authSubject string) (auth.User, error) {
	row, err := s.queries.GetUserByAuthSubject(ctx, authSubject)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.User{}, auth.ErrUserNotFound
	}
	if err != nil {
		return auth.User{}, fmt.Errorf("get user by auth subject: %w", err)
	}

	role := auth.Role(row.Role)
	switch role {
	case auth.RoleEditor, auth.RoleAdmin:
	default:
		return auth.User{}, errors.New("get user by auth subject: unsupported user role")
	}

	return auth.User{
		ID:          row.ID,
		AuthSubject: row.AuthSubject,
		Role:        role,
	}, nil
}
