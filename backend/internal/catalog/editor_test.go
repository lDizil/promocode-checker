package catalog

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

var editorResourceID = uuid.MustParse("50f3288e-21bc-49ef-876c-84b41028c081")

func TestEditorRejectsInvalidPatchBeforeStorage(t *testing.T) {
	editor := NewEditor(nil)
	badURL := "https://user:pass@shop.example" //nolint:gosec // G101: synthetic URL used to verify credentials rejection
	blank := "  "
	longName := strings.Repeat("я", 201)
	longDescription := strings.Repeat("я", 4001)
	longURL := "https://shop.example/" + strings.Repeat("я", 2048)
	start := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	end := start.Add(-time.Hour)

	for _, tc := range []struct {
		name    string
		invalid func(context.Context) error
		message string
	}{
		{"empty merchant patch", func(ctx context.Context) error {
			return editor.UpdateMerchant(ctx, editorResourceID, MerchantPatch{})
		}, "at least one field"},
		{"blank merchant name", func(ctx context.Context) error {
			return editor.UpdateMerchant(ctx, editorResourceID, MerchantPatch{Name: &blank})
		}, "name must be non-empty"},
		{"long merchant name", func(ctx context.Context) error {
			return editor.UpdateMerchant(ctx, editorResourceID, MerchantPatch{Name: &longName})
		}, "at most 200 characters"},
		{"long description", func(ctx context.Context) error {
			return editor.UpdateMerchant(ctx, editorResourceID, MerchantPatch{Description: Change[*string]{Set: true, Value: &longDescription}})
		}, "at most 4000 characters"},
		{"merchant URL with credentials", func(ctx context.Context) error {
			return editor.UpdateMerchant(ctx, editorResourceID, MerchantPatch{SiteURL: &badURL})
		}, "URL without credentials"},
		{"long promo target URL", func(ctx context.Context) error {
			return editor.UpdatePromoCode(ctx, editorResourceID, PromoCodePatch{TargetURL: Change[*string]{Set: true, Value: &longURL}})
		}, "at most 2048 characters"},
		{"invalid validity interval", func(ctx context.Context) error {
			return editor.UpdatePromoCode(ctx, editorResourceID, PromoCodePatch{
				ValidFrom:  Change[*time.Time]{Set: true, Value: &start},
				ValidUntil: Change[*time.Time]{Set: true, Value: &end},
			})
		}, "valid_until must not be before valid_from"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.invalid(t.Context())
			if !errors.Is(err, ErrInvalidInput) || !strings.Contains(ValidationMessage(err), tc.message) {
				t.Fatalf("got %v, want invalid input containing %q", err, tc.message)
			}
		})
	}
}

func TestEditorRejectsInvalidBenefitBeforeStorage(t *testing.T) {
	editor := NewEditor(nil)
	var (
		amount     = "12.50"
		overLimit  = "100.00000000000000000001"
		zero       = "0.00"
		infinity   = "Infinity"
		rational   = "1/2"
		longAmount = strings.Repeat("1", 65)
		currency   = "RUB"
		lowercase  = "rub"
	)

	for _, tc := range []struct {
		name    string
		benefit Benefit
		message string
	}{
		{"unknown kind", Benefit{Kind: "cashback"}, "benefit kind"},
		{"missing amount", Benefit{Kind: "percent"}, "positive decimal"},
		{"zero percent", Benefit{Kind: "percent", Value: &zero}, "positive decimal"},
		{"percent above 100", Benefit{Kind: "percent", Value: &overLimit}, "must not exceed 100"},
		{"percent with currency", Benefit{Kind: "percent", Value: &amount, Currency: &currency}, "must not include a currency"},
		{"fixed with infinity", Benefit{Kind: "fixed", Value: &infinity, Currency: &currency}, "positive decimal"},
		{"fixed with fraction syntax", Benefit{Kind: "fixed", Value: &rational, Currency: &currency}, "positive decimal"},
		{"fixed with long amount", Benefit{Kind: "fixed", Value: &longAmount, Currency: &currency}, "at most 64 characters"},
		{"fixed without currency", Benefit{Kind: "fixed", Value: &amount}, "fixed benefit currency"},
		{"fixed with lowercase currency", Benefit{Kind: "fixed", Value: &amount, Currency: &lowercase}, "fixed benefit currency"},
		{"free shipping with value", Benefit{Kind: "free_shipping", Value: &amount}, "must not include a value or currency"},
		{"free shipping with currency", Benefit{Kind: "free_shipping", Currency: &currency}, "must not include a value or currency"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := editor.UpdatePromoCode(t.Context(), editorResourceID, PromoCodePatch{Benefit: &tc.benefit})
			require.ErrorIs(t, err, ErrInvalidInput)
			require.Contains(t, ValidationMessage(err), tc.message)
		})
	}
}

func TestEditorRejectsInvalidConditionsBeforeStorage(t *testing.T) {
	editor := NewEditor(nil)
	var (
		zero      int64
		negative  int64 = -1
		currency        = "RUB"
		lowercase       = "rub"
	)

	for _, tc := range []struct {
		name       string
		conditions Conditions
		message    string
	}{
		{"customer type", Conditions{CustomerType: "guest", Platform: "web"}, "customer_type"},
		{"platform", Conditions{CustomerType: "new", Platform: "desktop"}, "platform"},
		{"missing currency", Conditions{CustomerType: "all", Platform: "both", MinOrderMinor: &zero}, "must be set together"},
		{"missing minimum", Conditions{CustomerType: "all", Platform: "both", MinOrderCurrency: &currency}, "must be set together"},
		{"negative minimum", Conditions{CustomerType: "all", Platform: "both", MinOrderMinor: &negative, MinOrderCurrency: &currency}, "must be nonnegative"},
		{"lowercase currency", Conditions{CustomerType: "all", Platform: "both", MinOrderMinor: &zero, MinOrderCurrency: &lowercase}, "min_order_currency"},
		{"blank product", Conditions{CustomerType: "all", Platform: "both", IncludeProducts: []string{" \u00a0"}}, "product names must be non-empty"},
		{"long product name", Conditions{CustomerType: "all", Platform: "both", ExcludeProducts: []string{strings.Repeat("я", 201)}}, "at most 200 characters"},
		{"too many products", Conditions{CustomerType: "all", Platform: "both", IncludeProducts: make([]string, 101)}, "at most 100 names"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := editor.UpdatePromoCode(t.Context(), editorResourceID, PromoCodePatch{Conditions: &tc.conditions})
			require.ErrorIs(t, err, ErrInvalidInput)
			require.Contains(t, ValidationMessage(err), tc.message)
		})
	}
}

func TestEditorNormalizesPatchAndPreservesNullAndOmission(t *testing.T) {
	var repo editorWriteRecorder
	editor := NewEditor(&repo)
	var (
		name     = " Shop "
		site     = "\thttps://shop.example "
		wantName = "Shop"
		wantSite = "https://shop.example"
	)
	require.NoError(t, editor.UpdateMerchant(t.Context(), editorResourceID, MerchantPatch{
		Name:        &name,
		SiteURL:     &site,
		Description: Change[*string]{Set: true},
	}))
	require.Equal(t, MerchantPatch{Name: &wantName, SiteURL: &wantSite, Description: Change[*string]{Set: true}}, repo.merchant)

	var (
		amount   = "100.00000000000000000000"
		minOrder int64
		currency = "RUB"
		patch    = PromoCodePatch{
			Benefit: &Benefit{Kind: "percent", Value: &amount},
			Conditions: &Conditions{
				CustomerType: "all", Platform: "both", MinOrderMinor: &minOrder, MinOrderCurrency: &currency,
				IncludeProducts: []string{strings.Repeat("я", 200)},
			},
			ValidUntil: Change[*time.Time]{Set: true},
			TargetURL:  Change[*string]{Set: true},
		}
	)
	require.NoError(t, editor.UpdatePromoCode(t.Context(), editorResourceID, patch))
	require.Equal(t, patch, repo.promo)
}

func TestEditorPropagatesArchivedError(t *testing.T) {
	t.Parallel()

	repo := &editorWriteRecorder{err: ErrMerchantArchived}
	editor := NewEditor(repo)
	name := "Updated"

	require.ErrorIs(t, editor.UpdateMerchant(t.Context(), editorResourceID, MerchantPatch{Name: &name}), ErrMerchantArchived)
	require.ErrorIs(t, editor.HideMerchant(t.Context(), editorResourceID), ErrMerchantArchived)
}

type editorWriteRecorder struct {
	WriteRepository
	merchant MerchantPatch
	promo    PromoCodePatch
	err      error
}

var _ WriteRepository = (*editorWriteRecorder)(nil)

func (r *editorWriteRecorder) UpdateMerchant(_ context.Context, _ uuid.UUID, patch MerchantPatch) error {
	r.merchant = patch
	return r.err
}

func (r *editorWriteRecorder) UpdatePromoCode(_ context.Context, _ uuid.UUID, patch PromoCodePatch) error {
	r.promo = patch
	return r.err
}

func (r *editorWriteRecorder) HideMerchant(_ context.Context, _ uuid.UUID) error {
	return r.err
}
