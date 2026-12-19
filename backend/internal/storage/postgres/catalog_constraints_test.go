package postgres

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

func TestCatalogConstraints(t *testing.T) {
	db := openCatalogTest(t)
	merchant := db.merchant(t, "Alpha")
	promo := db.promo(t, merchant, "WELCOME", "groceries", "published")
	db.exec(t, `
		INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
		VALUES ($1, 'manual', 'applied', '{}', now(), now())
	`, promo)

	for _, tc := range []struct {
		name       string
		query      string
		id         uuid.UUID
		constraint string
		sqlState   string
	}{
		{
			name: "insert promo for missing merchant",
			query: `INSERT INTO promo_codes (merchant_id, code)
				VALUES ($1, 'NO-SHOP')`,
			id:         uuid.Nil,
			constraint: "promo_codes_merchant_id_fkey",
			sqlState:   "23503",
		},
		{
			name: "insert check for missing promo",
			query: `INSERT INTO promo_checks (promo_code_id, method)
				VALUES ($1, 'api')`,
			id:         uuid.Nil,
			constraint: "promo_checks_promo_code_id_fkey",
			sqlState:   "23503",
		},
		{
			name:       "delete merchant with promo",
			query:      `DELETE FROM merchants WHERE id = $1`,
			id:         merchant,
			constraint: "promo_codes_merchant_id_fkey",
			sqlState:   "23001",
		},
		{
			name:       "delete promo with check history",
			query:      `DELETE FROM promo_codes WHERE id = $1`,
			id:         promo,
			constraint: "promo_checks_promo_code_id_fkey",
			sqlState:   "23001",
		},
		{
			name:       "reject non-HTTP merchant URL",
			query:      `UPDATE merchants SET site_url = 'file:///local' WHERE id = $1`,
			id:         merchant,
			constraint: "merchants_site_url_http",
			sqlState:   "23514",
		},
		{
			name:       "reject target URL without authority",
			query:      `UPDATE promo_codes SET target_url = 'https:///offer' WHERE id = $1`,
			id:         promo,
			constraint: "promo_codes_target_url_http",
			sqlState:   "23514",
		},
		{
			name:       "reject non-HTTP source URL",
			query:      `UPDATE promo_codes SET source_url = 'data:text/plain,ignored' WHERE id = $1`,
			id:         promo,
			constraint: "promo_codes_source_url_http",
			sqlState:   "23514",
		},
		{
			name:       "reject infinity archived_at",
			query:      `UPDATE merchants SET archived_at = 'infinity' WHERE id = $1`,
			id:         merchant,
			constraint: "merchants_archived_at_valid_range",
			sqlState:   "23514",
		},
		{
			name:       "reject negative infinity archived_at",
			query:      `UPDATE merchants SET archived_at = '-infinity' WHERE id = $1`,
			id:         merchant,
			constraint: "merchants_archived_at_valid_range",
			sqlState:   "23514",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withSavepoint(t, db, func(tx pgx.Tx) {
				_, err := tx.Exec(db.ctx, tc.query, tc.id)
				assertPgConstraint(t, err, tc.sqlState, tc.constraint)
			})
		})
	}
}

func TestPromoCheckMerchantStateTriggers(t *testing.T) {
	db := openCatalogTest(t)
	merchant := db.merchant(t, "Alpha")
	promo := db.promo(t, merchant, "WELCOME", "groceries", "published")

	var orphanPromo uuid.UUID
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_codes (code, submitted_merchant_name)
		VALUES ('ORPHAN', 'Pending Shop') RETURNING id
	`).Scan(&orphanPromo))

	// Seed historical check and verify it remains preserved across all state changes.
	var historyCheck uuid.UUID
	require.NoError(t, db.tx.QueryRow(db.ctx, `
		INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
		VALUES ($1, 'manual', 'applied', '{}', now() - interval '1 hour', now() - interval '50 minutes')
		RETURNING id
	`, promo).Scan(&historyCheck))

	t.Run("reject check when promo has no merchant", func(t *testing.T) {
		withSavepoint(t, db, func(tx pgx.Tx) {
			_, err := tx.Exec(db.ctx, `INSERT INTO promo_checks (promo_code_id, method) VALUES ($1, 'api')`, orphanPromo)
			assertPgConstraint(t, err, "23514", "promo_checks_merchant_required")
		})
	})

	t.Run("reject api insert for every auto_check verification-disabling scope", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			scope   string
			scopeID *uuid.UUID
		}{
			{name: "merchant auto_check", scope: "merchant", scopeID: &merchant},
			{name: "global auto_check", scope: "global", scopeID: nil},
			{name: "promo_code auto_check", scope: "promo_code", scopeID: &promo},
		} {
			t.Run(tc.name, func(t *testing.T) {
				withSavepoint(t, db, func(tx pgx.Tx) {
					_, err := tx.Exec(db.ctx, `
						INSERT INTO feature_flags (scope, scope_id, flag, enabled)
						VALUES ($1, $2, 'auto_check', false)
					`, tc.scope, tc.scopeID)
					require.NoError(t, err)

					_, err = tx.Exec(db.ctx, `INSERT INTO promo_checks (promo_code_id, method) VALUES ($1, 'api')`, promo)
					assertPgConstraint(t, err, "23514", "promo_checks_verification_disabled")
				})
			})
		}
	})

	t.Run("reject cart_test insert for every auto_check verification-disabling scope", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			scope   string
			scopeID *uuid.UUID
		}{
			{name: "merchant auto_check", scope: "merchant", scopeID: &merchant},
			{name: "global auto_check", scope: "global", scopeID: nil},
			{name: "promo_code auto_check", scope: "promo_code", scopeID: &promo},
		} {
			t.Run(tc.name, func(t *testing.T) {
				withSavepoint(t, db, func(tx pgx.Tx) {
					_, err := tx.Exec(db.ctx, `
						INSERT INTO feature_flags (scope, scope_id, flag, enabled)
						VALUES ($1, $2, 'auto_check', false)
					`, tc.scope, tc.scopeID)
					require.NoError(t, err)

					_, err = tx.Exec(db.ctx, `INSERT INTO promo_checks (promo_code_id, method) VALUES ($1, 'cart_test')`, promo)
					assertPgConstraint(t, err, "23514", "promo_checks_verification_disabled")
				})
			})
		}
	})

	t.Run("allow api insert and queued start when only check_button is disabled", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			scope   string
			scopeID *uuid.UUID
		}{
			{name: "merchant check_button", scope: "merchant", scopeID: &merchant},
			{name: "global check_button", scope: "global", scopeID: nil},
			{name: "promo_code check_button", scope: "promo_code", scopeID: &promo},
		} {
			t.Run(tc.name, func(t *testing.T) {
				withSavepoint(t, db, func(tx pgx.Tx) {
					_, err := tx.Exec(db.ctx, `
						INSERT INTO feature_flags (scope, scope_id, flag, enabled)
						VALUES ($1, $2, 'check_button', false)
					`, tc.scope, tc.scopeID)
					require.NoError(t, err)

					var checkID uuid.UUID
					require.NoError(t, tx.QueryRow(db.ctx, `
						INSERT INTO promo_checks (promo_code_id, method, status)
						VALUES ($1, 'api', 'queued') RETURNING id
					`, promo).Scan(&checkID))

					_, err = tx.Exec(db.ctx, `
						UPDATE promo_checks
						SET status = 'running', started_at = now()
						WHERE id = $1
					`, checkID)
					require.NoError(t, err)
				})
			})
		}
	})

	t.Run("allow manual check while verification paused on active merchant", func(t *testing.T) {
		withSavepoint(t, db, func(tx pgx.Tx) {
			_, err := tx.Exec(db.ctx, `
				INSERT INTO feature_flags (scope, scope_id, flag, enabled)
				VALUES ('merchant', $1, 'auto_check', false),
				       ('global', NULL, 'auto_check', false)
			`, merchant)
			require.NoError(t, err)

			_, err = tx.Exec(db.ctx, `
				INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
				VALUES ($1, 'manual', 'applied', '{}', now(), now())
			`, promo)
			require.NoError(t, err)
		})
	})

	t.Run("reject api and manual inserts for archived merchant", func(t *testing.T) {
		withSavepoint(t, db, func(tx pgx.Tx) {
			_, err := tx.Exec(db.ctx, `UPDATE merchants SET archived_at = clock_timestamp() WHERE id = $1`, merchant)
			require.NoError(t, err)

			withNestedSavepoint(t, db, tx, func(inner pgx.Tx) {
				_, execErr := inner.Exec(db.ctx, `INSERT INTO promo_checks (promo_code_id, method) VALUES ($1, 'api')`, promo)
				assertPgConstraint(t, execErr, "23514", "promo_checks_merchant_archived")
			})
			withNestedSavepoint(t, db, tx, func(inner pgx.Tx) {
				_, execErr := inner.Exec(db.ctx, `
					INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
					VALUES ($1, 'manual', 'applied', '{}', now(), now())
				`, promo)
				assertPgConstraint(t, execErr, "23514", "promo_checks_merchant_archived")
			})

			var preserved bool
			require.NoError(t, tx.QueryRow(db.ctx, `SELECT EXISTS (SELECT 1 FROM promo_checks WHERE id = $1)`, historyCheck).Scan(&preserved))
			require.True(t, preserved)
		})
	})

	t.Run("state transitions after verification disabled or merchant archived", func(t *testing.T) {
		for _, mode := range []struct {
			name           string
			disableQuery   string
			wantConstraint string
		}{
			{
				name: "verification disabled",
				disableQuery: `
					INSERT INTO feature_flags (scope, scope_id, flag, enabled)
					VALUES ('merchant', $1, 'auto_check', false)
				`,
				wantConstraint: "promo_checks_verification_disabled",
			},
			{
				name:           "merchant archived",
				disableQuery:   `UPDATE merchants SET archived_at = clock_timestamp() WHERE id = $1`,
				wantConstraint: "promo_checks_merchant_archived",
			},
		} {
			t.Run(mode.name, func(t *testing.T) {
				withSavepoint(t, db, func(tx pgx.Tx) {
					var queuedID, runningID uuid.UUID
					require.NoError(t, tx.QueryRow(db.ctx, `
						INSERT INTO promo_checks (promo_code_id, method, status)
						VALUES ($1, 'api', 'queued') RETURNING id
					`, promo).Scan(&queuedID))
					require.NoError(t, tx.QueryRow(db.ctx, `
						INSERT INTO promo_checks (promo_code_id, method, status, started_at)
						VALUES ($1, 'api', 'running', now()) RETURNING id
					`, promo).Scan(&runningID))

					_, err := tx.Exec(db.ctx, mode.disableQuery, merchant)
					require.NoError(t, err)

					// Blocked transitions from queued: running, applied, rejected.
					for _, blocked := range []struct {
						name  string
						query string
					}{
						{"queued to running", `UPDATE promo_checks SET status = 'running', started_at = now() WHERE id = $1`},
						{"queued to applied", `UPDATE promo_checks SET status = 'applied', started_at = now(), finished_at = now(), result = '{}' WHERE id = $1`},
						{"queued to rejected", `UPDATE promo_checks SET status = 'rejected', started_at = now(), finished_at = now(), result = '{}' WHERE id = $1`},
					} {
						t.Run(blocked.name, func(t *testing.T) {
							withNestedSavepoint(t, db, tx, func(inner pgx.Tx) {
								_, execErr := inner.Exec(db.ctx, blocked.query, queuedID)
								assertPgConstraint(t, execErr, "23514", mode.wantConstraint)
							})
						})
					}

					// Allowed drain: queued -> inconclusive.
					withNestedSavepoint(t, db, tx, func(inner pgx.Tx) {
						_, execErr := inner.Exec(db.ctx, `
							UPDATE promo_checks
							SET status = 'inconclusive', finished_at = now(), result = '{"reason_code":"cancelled"}'
							WHERE id = $1
						`, queuedID)
						require.NoError(t, execErr)
					})

					// Allowed completions from already running check: applied, rejected, inconclusive.
					for _, finalStatus := range []string{"applied", "rejected", "inconclusive"} {
						t.Run("running to "+finalStatus, func(t *testing.T) {
							withNestedSavepoint(t, db, tx, func(inner pgx.Tx) {
								_, execErr := inner.Exec(db.ctx, `
									UPDATE promo_checks
									SET status = $2, finished_at = now(), result = '{}'
									WHERE id = $1
								`, runningID, finalStatus)
								require.NoError(t, execErr)
							})
						})
					}
				})
			})
		}
	})
}

func withSavepoint(t *testing.T, db catalogTestDB, fn func(pgx.Tx)) {
	t.Helper()
	withNestedSavepoint(t, db, db.tx, fn)
}

func withNestedSavepoint(t *testing.T, db catalogTestDB, parent pgx.Tx, fn func(pgx.Tx)) {
	t.Helper()
	tx, err := parent.Begin(db.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(db.ctx); rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			t.Error(rollbackErr)
		}
	}()
	fn(tx)
}

func assertPgConstraint(t *testing.T, err error, sqlState, constraint string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != sqlState || pgErr.ConstraintName != constraint {
		t.Fatalf("got %v, want SQLSTATE %s for %s", err, sqlState, constraint)
	}
}
