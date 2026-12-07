package catalog

import (
	"context"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrInvalidValidityPeriod error = validationError("valid_until must not be before valid_from")

type Change[T any] struct {
	Set   bool
	Value T
}

type MerchantPatch struct {
	Name        *string
	SiteURL     *string
	Description Change[*string]
}

type PromoCodePatch struct {
	Benefit    *Benefit
	Conditions *Conditions
	ValidFrom  Change[*time.Time]
	ValidUntil Change[*time.Time]
	TargetURL  Change[*string]
}

type WriteRepository interface {
	UpdateMerchant(context.Context, string, MerchantPatch) error
	UpdatePromoCode(context.Context, string, PromoCodePatch) error
	HideMerchant(context.Context, string) error
	HidePromoCode(context.Context, string) error
}

type Editor struct {
	repo WriteRepository
}

var _ WriteRepository = (*Editor)(nil)

func NewEditor(repo WriteRepository) *Editor {
	return &Editor{repo: repo}
}

func (e *Editor) UpdateMerchant(ctx context.Context, id string, patch MerchantPatch) error {
	if !idPattern.MatchString(id) {
		return validationError("merchant ID must be a UUID")
	}
	if patch.Name == nil && patch.SiteURL == nil && !patch.Description.Set {
		return validationError("merchant patch must contain at least one field")
	}

	if patch.Name != nil {
		name := strings.TrimSpace(*patch.Name)
		if name == "" || !validPatchText(name) {
			return validationError("name must be non-empty text without NUL bytes")
		}
		patch.Name = &name
	}
	if patch.SiteURL != nil {
		site := strings.TrimSpace(*patch.SiteURL)
		if !validPatchURL(site) {
			return validationError("site_url must be an absolute HTTP(S) URL without credentials")
		}
		patch.SiteURL = &site
	}
	if patch.Description.Set && patch.Description.Value != nil && !validPatchText(*patch.Description.Value) {
		return validationError("description must be valid UTF-8 without NUL bytes")
	}

	return e.repo.UpdateMerchant(ctx, id, patch)
}

func (e *Editor) UpdatePromoCode(ctx context.Context, id string, patch PromoCodePatch) error {
	if !idPattern.MatchString(id) {
		return validationError("promo code ID must be a UUID")
	}
	if patch.Benefit == nil && patch.Conditions == nil && !patch.ValidFrom.Set && !patch.ValidUntil.Set && !patch.TargetURL.Set {
		return validationError("promo code patch must contain at least one field")
	}

	from, until := patch.ValidFrom.Value, patch.ValidUntil.Value
	if patch.ValidFrom.Set && !validPatchDate(from) || patch.ValidUntil.Set && !validPatchDate(until) {
		return validationError("validity dates must be between years 1 and 9999")
	}
	if patch.ValidFrom.Set && patch.ValidUntil.Set && from != nil && until != nil && until.Before(*from) {
		return ErrInvalidValidityPeriod
	}
	if patch.TargetURL.Set && patch.TargetURL.Value != nil {
		target := strings.TrimSpace(*patch.TargetURL.Value)
		if !validPatchURL(target) {
			return validationError("target_url must be an absolute HTTP(S) URL without credentials")
		}
		patch.TargetURL.Value = &target
	}
	if c := patch.Conditions; c != nil {
		for _, products := range [][]string{c.IncludeProducts, c.ExcludeProducts} {
			for _, product := range products {
				if !validPatchText(product) {
					return validationError("product names must be valid UTF-8 without NUL bytes")
				}
			}
		}
	}

	return e.repo.UpdatePromoCode(ctx, id, patch)
}

func (e *Editor) HideMerchant(ctx context.Context, id string) error {
	if !idPattern.MatchString(id) {
		return validationError("merchant ID must be a UUID")
	}
	return e.repo.HideMerchant(ctx, id)
}

func (e *Editor) HidePromoCode(ctx context.Context, id string) error {
	if !idPattern.MatchString(id) {
		return validationError("promo code ID must be a UUID")
	}
	return e.repo.HidePromoCode(ctx, id)
}

func validPatchText(value string) bool {
	return utf8.ValidString(value) && strings.IndexByte(value, 0) < 0
}

func validPatchURL(value string) bool {
	if !validPatchText(value) || strings.Contains(value, "\\") {
		return false
	}
	u, err := url.Parse(value)
	return err == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "http" || u.Scheme == "https")
}

func validPatchDate(value *time.Time) bool {
	if value == nil {
		return true
	}
	year := value.UTC().Year()
	return year >= 1 && year <= 9999
}
