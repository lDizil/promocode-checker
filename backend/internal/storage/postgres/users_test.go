package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lDizil/promocode-checker/backend/internal/auth"
)

func TestCatalogStoreGetUserByAuthSubject(t *testing.T) {
	db := openCatalogTest(t)

	var adminID, editorID uuid.UUID
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO users (auth_subject, role)
		VALUES ('admin-oidc-sub', 'admin')
		RETURNING id
	`).Scan(&adminID))
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO users (auth_subject, role)
		VALUES ('editor-oidc-sub', 'editor')
		RETURNING id
	`).Scan(&editorID))

	adminUser, err := db.store.GetUserByAuthSubject(db.ctx, "admin-oidc-sub")
	require.NoError(t, err)
	assert.Equal(t, auth.User{
		ID:          adminID,
		AuthSubject: "admin-oidc-sub",
		Role:        auth.RoleAdmin,
	}, adminUser)

	editorUser, err := db.store.GetUserByAuthSubject(db.ctx, "editor-oidc-sub")
	require.NoError(t, err)
	assert.Equal(t, auth.User{
		ID:          editorID,
		AuthSubject: "editor-oidc-sub",
		Role:        auth.RoleEditor,
	}, editorUser)

	_, err = db.store.GetUserByAuthSubject(db.ctx, "unknown-oidc-sub")
	require.ErrorIs(t, err, auth.ErrUserNotFound)

	// Role changes and deletions take effect immediately on the next lookup.
	db.exec(t, `UPDATE users SET role = 'admin' WHERE id = $1`, editorID)
	promoted, err := db.store.GetUserByAuthSubject(db.ctx, "editor-oidc-sub")
	require.NoError(t, err)
	assert.Equal(t, auth.RoleAdmin, promoted.Role)

	db.exec(t, `DELETE FROM users WHERE id = $1`, editorID)
	_, err = db.store.GetUserByAuthSubject(db.ctx, "editor-oidc-sub")
	require.ErrorIs(t, err, auth.ErrUserNotFound)

	// Verify auth.Authenticator integration against PostgreSQL-backed UserStore.
	const jwtSecret = "synthetic-postgres-user-store-jwt-secret-0123456789"
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	authenticator, err := auth.NewAuthenticator(auth.Config{
		TokenSecret: jwtSecret,
		Users:       db.store,
		Now:         func() time.Time { return now },
	})
	require.NoError(t, err)

	adminToken, err := auth.SignHS256Token(jwtSecret, "admin-oidc-sub", now.Add(time.Hour))
	require.NoError(t, err)
	principal, err := authenticator.Authenticate(db.ctx, adminToken, auth.RoleAdmin)
	require.NoError(t, err)
	assert.Equal(t, auth.Principal{
		UserID:      adminID,
		AuthSubject: "admin-oidc-sub",
		Role:        auth.RoleAdmin,
	}, principal)

	deletedToken, err := auth.SignHS256Token(jwtSecret, "editor-oidc-sub", now.Add(time.Hour))
	require.NoError(t, err)
	_, err = authenticator.Authenticate(db.ctx, deletedToken, auth.RoleEditor, auth.RoleAdmin)
	require.ErrorIs(t, err, auth.ErrForbidden)

	canceledCtx, cancel := context.WithCancel(db.ctx)
	cancel()
	_, err = db.store.GetUserByAuthSubject(canceledCtx, "admin-oidc-sub")
	require.ErrorIs(t, err, context.Canceled)
	require.NotErrorIs(t, err, auth.ErrUserNotFound)
}
