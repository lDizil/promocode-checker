package postgres

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestCatalogForeignKeys(t *testing.T) {
	db := openCatalogTest(t)
	merchant := db.merchant(t, "Alpha")
	promo := db.promo(t, merchant, "WELCOME", "groceries", "published")
	db.exec(t, `
		INSERT INTO promo_checks (promo_code_id, method, status, result, started_at, finished_at)
		VALUES ($1::text::uuid, 'manual', 'applied', '{}', now(), now())
	`, promo)

	for _, tc := range []struct {
		name       string
		query      string
		id         string
		constraint string
		sqlState   string
	}{
		{
			name: "insert promo for missing merchant",
			query: `INSERT INTO promo_codes (merchant_id, code)
				VALUES ($1::text::uuid, 'NO-SHOP')`,
			id:         missingCatalogID,
			constraint: "promo_codes_merchant_id_fkey",
			sqlState:   "23503",
		},
		{
			name: "insert check for missing promo",
			query: `INSERT INTO promo_checks (promo_code_id, method)
				VALUES ($1::text::uuid, 'api')`,
			id:         missingCatalogID,
			constraint: "promo_checks_promo_code_id_fkey",
			sqlState:   "23503",
		},
		{
			name:       "delete merchant with promo",
			query:      `DELETE FROM merchants WHERE id = $1::text::uuid`,
			id:         merchant,
			constraint: "promo_codes_merchant_id_fkey",
			sqlState:   "23001",
		},
		{
			name:       "delete promo with check history",
			query:      `DELETE FROM promo_codes WHERE id = $1::text::uuid`,
			id:         promo,
			constraint: "promo_checks_promo_code_id_fkey",
			sqlState:   "23001",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx, err := db.tx.Begin(db.ctx)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := tx.Rollback(db.ctx); err != nil {
					t.Error(err)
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
