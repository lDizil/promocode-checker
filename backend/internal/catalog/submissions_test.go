package catalog

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckDuplicateValidationAndRouting(t *testing.T) {
	t.Parallel()

	merchantID := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	offerID := uuid.MustParse("22222222-2222-4222-8222-222222222222")

	t.Run("empty merchant or code skips repo", func(t *testing.T) {
		t.Parallel()
		repo := NewMockSubmissionRepository(t)
		got, err := NewSubmissionService(repo).CheckDuplicate(t.Context(), " ", "SAVE10")
		require.NoError(t, err)
		assert.Nil(t, got.Duplicate)
		repo.AssertNumberOfCalls(t, "FindDuplicateOffer", 0)
	})

	t.Run("rejects invalid UTF-8 or NUL", func(t *testing.T) {
		t.Parallel()
		repo := NewMockSubmissionRepository(t)
		_, err := NewSubmissionService(repo).CheckDuplicate(t.Context(), "shop\x00", "CODE")
		require.ErrorIs(t, err, ErrInvalidInput)
		_, err = NewSubmissionService(repo).CheckDuplicate(t.Context(), "shop", string([]byte{0xff}))
		require.ErrorIs(t, err, ErrInvalidInput)
		repo.AssertNumberOfCalls(t, "FindDuplicateOffer", 0)
	})

	t.Run("routes UUID merchant to MerchantID and name to MerchantName", func(t *testing.T) {
		t.Parallel()
		repo := NewMockSubmissionRepository(t)
		score := int32(86)
		want := DuplicateCheckResult{
			Duplicate: &DuplicateOffer{ID: offerID, MerchantSlug: merchantID.String(), Code: "SAMOKAT300", Score: &score},
		}

		repo.EXPECT().FindDuplicateOffer(t.Context(), DuplicateOfferQuery{
			MerchantID: &merchantID,
			Code:       "SAMOKAT300",
		}).Return(want, nil).Once()
		got, err := NewSubmissionService(repo).CheckDuplicate(t.Context(), merchantID.String(), " samokat300 ")
		require.NoError(t, err)
		assert.Equal(t, want, got)

		repo.EXPECT().FindDuplicateOffer(t.Context(), DuplicateOfferQuery{
			MerchantName: "Самокат",
			Code:         "SAMOKAT300",
		}).Return(DuplicateCheckResult{}, ErrNotFound).Once()
		got2, err := NewSubmissionService(repo).CheckDuplicate(t.Context(), " Самокат ", "samokat300")
		require.NoError(t, err)
		assert.Nil(t, got2.Duplicate)
	})
}

func TestValidateSubmissionInputAndPersonalFilter(t *testing.T) {
	t.Parallel()

	merchantID := uuid.MustParse("33333333-3333-4333-8333-333333333333")
	slug := merchantID.String()
	minOrder := 1500.5
	note := "Готовая еда"
	expires := "2026-11-30"
	tgURL := "t.me/skidki_msk/1234"

	got, err := ValidateSubmissionInput(SubmissionInput{
		MerchantName:   "  Самокат  ",
		MerchantSlug:   &slug,
		Code:           "  samokat-300_1 ",
		Value:          " −300 ₽ ",
		FirstOrderOnly: true,
		MinOrder:       &minOrder,
		CategoriesNote: &note,
		AppOnly:        true,
		ExpiresAt:      &expires,
		SourceKind:     "telegram",
		SourceURL:      &tgURL,
		SelfChecked:    "yes",
		NotPersonal:    true,
	})
	require.NoError(t, err)
	assert.Equal(t, "Самокат", got.MerchantName)
	require.NotNil(t, got.MerchantID)
	assert.Equal(t, merchantID, *got.MerchantID)
	assert.Equal(t, "SAMOKAT-300_1", got.Code)
	assert.Equal(t, "−300 ₽", got.BenefitNote)
	require.NotNil(t, got.MinOrderMinor)
	assert.Equal(t, int64(150050), *got.MinOrderMinor)
	require.NotNil(t, got.ExpiresAt)
	assert.Equal(t, time.Date(2026, 11, 30, 23, 59, 59, 0, time.UTC), *got.ExpiresAt)
	require.NotNil(t, got.SourceURL)
	assert.Equal(t, "https://t.me/skidki_msk/1234", *got.SourceURL)
	assert.True(t, got.SelfChecked)
	assert.False(t, got.IsPersonalSuspected)
	assert.Nil(t, got.PersonalFlagReason)

	t.Run("flags suspected personal or one-time codes", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			code  string
			value string
			note  string
		}{
			{"SMS123", "Скидка 500 ₽", "Одноразовый код из смс"},
			{"PER999", "Персональный код", ""},
			{"TEST10", "500 RUB", "only single-use code"},
			{"PERSONAL10", "10% off", ""},
		} {
			noteCopy := tc.note
			var notePtr *string
			if noteCopy != "" {
				notePtr = &noteCopy
			}
			res, subErr := ValidateSubmissionInput(SubmissionInput{
				MerchantName:   "Shop",
				Code:           tc.code,
				Value:          tc.value,
				CategoriesNote: notePtr,
				SourceKind:     "site",
				SelfChecked:    "no",
				NotPersonal:    true,
			})
			require.NoError(t, subErr)
			assert.True(t, res.IsPersonalSuspected, "case %+v should be flagged", tc)
			assert.NotNil(t, res.PersonalFlagReason)
		}
	})

	t.Run("rejects invalid fields", func(t *testing.T) {
		t.Parallel()
		badSlug := "not-a-uuid"
		badJS := "javascript:alert(1)"
		badDate := "2026-02-30"
		nan := math.NaN()
		neg := -1.0

		cases := []struct {
			name string
			in   SubmissionInput
		}{
			{"empty merchant", SubmissionInput{MerchantName: "   ", Code: "CODE1", Value: "10%", SourceKind: "site", SelfChecked: "yes", NotPersonal: true}},
			{"bad slug", SubmissionInput{MerchantName: "Shop", MerchantSlug: &badSlug, Code: "CODE1", Value: "10%", SourceKind: "site", SelfChecked: "yes", NotPersonal: true}},
			{"short code", SubmissionInput{MerchantName: "Shop", Code: "AB", Value: "10%", SourceKind: "site", SelfChecked: "yes", NotPersonal: true}},
			{"cyrillic code", SubmissionInput{MerchantName: "Shop", Code: "КОД123", Value: "10%", SourceKind: "site", SelfChecked: "yes", NotPersonal: true}},
			{"empty value", SubmissionInput{MerchantName: "Shop", Code: "CODE1", Value: " ", SourceKind: "site", SelfChecked: "yes", NotPersonal: true}},
			{"negative min order", SubmissionInput{MerchantName: "Shop", Code: "CODE1", Value: "10%", MinOrder: &neg, SourceKind: "site", SelfChecked: "yes", NotPersonal: true}},
			{"nan min order", SubmissionInput{MerchantName: "Shop", Code: "CODE1", Value: "10%", MinOrder: &nan, SourceKind: "site", SelfChecked: "yes", NotPersonal: true}},
			{"invalid date", SubmissionInput{MerchantName: "Shop", Code: "CODE1", Value: "10%", ExpiresAt: &badDate, SourceKind: "site", SelfChecked: "yes", NotPersonal: true}},
			{"invalid source_kind", SubmissionInput{MerchantName: "Shop", Code: "CODE1", Value: "10%", SourceKind: "vk", SelfChecked: "yes", NotPersonal: true}},
			{"javascript source_url", SubmissionInput{MerchantName: "Shop", Code: "CODE1", Value: "10%", SourceKind: "telegram", SourceURL: &badJS, SelfChecked: "yes", NotPersonal: true}},
			{"invalid self_checked", SubmissionInput{MerchantName: "Shop", Code: "CODE1", Value: "10%", SourceKind: "site", SelfChecked: "maybe", NotPersonal: true}},
			{"not_personal false", SubmissionInput{MerchantName: "Shop", Code: "CODE1", Value: "10%", SourceKind: "site", SelfChecked: "yes", NotPersonal: false}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				_, valErr := ValidateSubmissionInput(tc.in)
				require.ErrorIs(t, valErr, ErrInvalidInput)
			})
		}
	})
}

func TestSubmissionServiceValidationGuards(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	newSvc := func() (*SubmissionService, *MockSubmissionRepository) {
		repo := NewMockSubmissionRepository(t)
		svc := NewSubmissionService(repo)
		svc.now = func() time.Time { return now }
		return svc, repo
	}

	t.Run("ListAdminSubmissions rejects bad status/query before repo", func(t *testing.T) {
		t.Parallel()
		svc, repo := newSvc()
		_, err := svc.ListAdminSubmissions(t.Context(), AdminSubmissionFilter{Status: "deleted"})
		require.ErrorIs(t, err, ErrInvalidInput)
		_, err = svc.ListAdminSubmissions(t.Context(), AdminSubmissionFilter{Query: strings.Repeat("a", maxQueryLen+1)})
		require.ErrorIs(t, err, ErrInvalidInput)
		repo.AssertNumberOfCalls(t, "ListAdminSubmissions", 0)
	})

	t.Run("PublishSubmission enforces ADR-02 and valid benefit", func(t *testing.T) {
		t.Parallel()
		svc, repo := newSvc()
		val := "15"
		_, err := svc.PublishSubmission(t.Context(), uuid.New(), PublishSubmissionInput{
			Category:   "food",
			Benefit:    OfferBenefitInput{Kind: "percent", Value: &val},
			IsPersonal: true,
		}, ModerationActor{Subject: "admin"})
		require.ErrorIs(t, err, ErrInvalidInput)

		_, err = svc.PublishSubmission(t.Context(), uuid.New(), PublishSubmissionInput{
			Category:  "food",
			Benefit:   OfferBenefitInput{Kind: "percent", Value: &val},
			IsOneTime: true,
		}, ModerationActor{Subject: "admin"})
		require.ErrorIs(t, err, ErrInvalidInput)

		overPercent := "101"
		_, err = svc.PublishSubmission(t.Context(), uuid.New(), PublishSubmissionInput{
			Category: "food",
			Benefit:  OfferBenefitInput{Kind: "percent", Value: &overPercent},
		}, ModerationActor{Subject: "admin"})
		require.ErrorIs(t, err, ErrInvalidInput)
		repo.AssertNumberOfCalls(t, "PublishSubmission", 0)
	})

	t.Run("RejectSubmission requires non-empty reason", func(t *testing.T) {
		t.Parallel()
		svc, repo := newSvc()
		_, err := svc.RejectSubmission(t.Context(), uuid.New(), "   ", ModerationActor{Subject: "editor"})
		require.ErrorIs(t, err, ErrInvalidInput)
		repo.AssertNumberOfCalls(t, "RejectSubmission", 0)
	})

	t.Run("CreateAdminMerchant validates site_url and logo_url", func(t *testing.T) {
		t.Parallel()
		repo := NewMockAdminCatalogRepository(t)
		svc := NewAdminCatalogService(repo)
		badLogo := "//evil.example/logo.png"
		_, err := svc.CreateAdminMerchant(t.Context(), CreateMerchantInput{
			Name:    "Shop",
			SiteURL: "https://shop.example",
			LogoURL: &badLogo,
			Visible: true,
		})
		require.ErrorIs(t, err, ErrInvalidInput)

		_, err = svc.CreateAdminMerchant(t.Context(), CreateMerchantInput{
			Name:    "Shop",
			SiteURL: "ftp://shop.example",
			Visible: true,
		})
		require.ErrorIs(t, err, ErrInvalidInput)
		repo.AssertNumberOfCalls(t, "CreateAdminMerchant", 0)
	})

	t.Run("CreateAdminOffer enforces ADR-02 and promo_code code", func(t *testing.T) {
		t.Parallel()
		repo := NewMockAdminCatalogRepository(t)
		svc := NewAdminCatalogService(repo)
		val := "300"
		cur := "RUB"
		_, err := svc.CreateAdminOffer(t.Context(), CreateOfferInput{
			MerchantID: uuid.New(),
			OfferType:  "promo_code",
			Category:   "food",
			Benefit:    OfferBenefitInput{Kind: "fixed", Value: &val, Currency: &cur},
		})
		require.ErrorIs(t, err, ErrInvalidInput)

		code := "PERS1"
		_, err = svc.CreateAdminOffer(t.Context(), CreateOfferInput{
			MerchantID:        uuid.New(),
			OfferType:         "promo_code",
			Code:              &code,
			Category:          "food",
			Benefit:           OfferBenefitInput{Kind: "fixed", Value: &val, Currency: &cur},
			IsPersonal:        true,
			PublicationStatus: PublicationStatusPublished,
		})
		require.ErrorIs(t, err, ErrInvalidInput)
		repo.AssertNumberOfCalls(t, "CreateAdminOffer", 0)
	})

	t.Run("RecordManualCheck rejects future date, bad status, or half min_order", func(t *testing.T) {
		t.Parallel()
		repo := NewMockAdminCatalogRepository(t)
		svc := NewAdminCatalogService(repo)
		svc.now = func() time.Time { return now }
		future := now.Add(time.Minute)
		_, err := svc.RecordManualCheck(t.Context(), uuid.New(), ManualCheckInput{
			Status:    CheckStatusApplied,
			CheckedAt: &future,
		})
		require.ErrorIs(t, err, ErrInvalidInput)

		_, err = svc.RecordManualCheck(t.Context(), uuid.New(), ManualCheckInput{
			Status: "queued",
		})
		require.ErrorIs(t, err, ErrInvalidInput)

		var minor int64 = 1000
		_, err = svc.RecordManualCheck(t.Context(), uuid.New(), ManualCheckInput{
			Status:        CheckStatusApplied,
			MinOrderMinor: &minor,
		})
		require.ErrorIs(t, err, ErrInvalidInput)
		repo.AssertNumberOfCalls(t, "RecordManualCheck", 0)
	})
}
