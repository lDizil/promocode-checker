package postgres

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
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
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx, err := db.tx.Begin(db.ctx)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if rollbackErr := tx.Rollback(db.ctx); rollbackErr != nil {
					t.Error(rollbackErr)
				}
			})

			_, err = tx.Exec(db.ctx, tc.query, tc.id)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != tc.sqlState || pgErr.ConstraintName != tc.constraint {
				t.Fatalf("got %v, want SQLSTATE %s for %s", err, tc.sqlState, tc.constraint)
			}
		})
	}
}
