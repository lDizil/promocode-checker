package catalog

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestEditorRejectsInvalidPatchBeforeStorage(t *testing.T) {
	const id = "50f3288e-21bc-49ef-876c-84b41028c081"

	editor := NewEditor(nil)
	badURL := "https://user:pass@shop.example"
	blank := "  "
	start := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	end := start.Add(-time.Hour)

	for _, tc := range []struct {
		name    string
		invalid func(*testing.T) error
		message string
	}{
		{"empty merchant patch", func(t *testing.T) error {
			return editor.UpdateMerchant(t.Context(), id, MerchantPatch{})
		}, "at least one field"},
		{"blank merchant name", func(t *testing.T) error {
			return editor.UpdateMerchant(t.Context(), id, MerchantPatch{Name: &blank})
		}, "name must be non-empty"},
		{"merchant URL with credentials", func(t *testing.T) error {
			return editor.UpdateMerchant(t.Context(), id, MerchantPatch{SiteURL: &badURL})
		}, "URL without credentials"},
		{"invalid validity interval", func(t *testing.T) error {
			return editor.UpdatePromoCode(t.Context(), id, PromoCodePatch{
				ValidFrom:  Change[*time.Time]{Set: true, Value: &start},
				ValidUntil: Change[*time.Time]{Set: true, Value: &end},
			})
		}, "valid_until must not be before valid_from"},
		{"bad hide ID", func(t *testing.T) error {
			return editor.HidePromoCode(t.Context(), "not-an-id")
		}, "promo code ID must be a UUID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.invalid(t)
			if !errors.Is(err, ErrInvalidInput) || !strings.Contains(ValidationMessage(err), tc.message) {
				t.Fatalf("got %v, want invalid input containing %q", err, tc.message)
			}
		})
	}
}
