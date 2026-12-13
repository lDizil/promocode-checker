package catalog

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
)

type FeedbackVerdict string

const (
	FeedbackVerdictWorked FeedbackVerdict = "worked"
	FeedbackVerdictFailed FeedbackVerdict = "failed"
)

type FailReason string

const (
	FailReasonExpired           FailReason = "expired"
	FailReasonMinOrder          FailReason = "min_order"
	FailReasonProducts          FailReason = "products"
	FailReasonNewCustomers      FailReason = "new_customers"
	FailReasonNotStackable      FailReason = "not_stackable"
	FailReasonSmallerDiscount   FailReason = "smaller_discount"
	FailReasonOfferEnded        FailReason = "offer_ended"
	FailReasonCardRejected      FailReason = "card_rejected"
	FailReasonIneligible        FailReason = "ineligible"
	FailReasonRegionUnavailable FailReason = "region_unavailable"
	FailReasonOther             FailReason = "other"

	maxFeedbackCommentLen = 200
)

var (
	ErrOfferEnded = errors.New("offer is no longer active")

	validFailReasons = []FailReason{
		FailReasonExpired,
		FailReasonMinOrder,
		FailReasonProducts,
		FailReasonNewCustomers,
		FailReasonNotStackable,
		FailReasonSmallerDiscount,
		FailReasonOfferEnded,
		FailReasonCardRejected,
		FailReasonIneligible,
		FailReasonRegionUnavailable,
		FailReasonOther,
	}
)

type FeedbackInput struct {
	Verdict FeedbackVerdict
	Reason  *FailReason
	Comment *string
}

type SubmitFeedbackParams struct {
	OfferID        uuid.UUID
	GuestSessionID *uuid.UUID
	NewGuest       *NewGuestSessionParams
	Input          FeedbackInput
}

type FeedbackResult struct {
	OfferID        uuid.UUID
	GuestSessionID uuid.UUID
	Verdict        FeedbackVerdict
	Reason         *FailReason
	Score          int32
}

type FeedbackRepository interface {
	CheckOfferForFeedback(ctx context.Context, offerID uuid.UUID) error
	UpsertOfferFeedback(ctx context.Context, params SubmitFeedbackParams) (FeedbackResult, error)
}

type FeedbackService struct {
	repo FeedbackRepository
}

func NewFeedbackService(repo FeedbackRepository) *FeedbackService {
	return &FeedbackService{repo: repo}
}

func (s *FeedbackService) CheckOfferForFeedback(ctx context.Context, offerID uuid.UUID) error {
	if s == nil || s.repo == nil {
		return errors.New("feedback repository is not configured")
	}
	return s.repo.CheckOfferForFeedback(ctx, offerID)
}

func (s *FeedbackService) SubmitFeedback(ctx context.Context, params SubmitFeedbackParams) (FeedbackResult, error) {
	if s == nil || s.repo == nil {
		return FeedbackResult{}, errors.New("feedback repository is not configured")
	}
	normalized, err := ValidateFeedbackInput(params.Input)
	if err != nil {
		return FeedbackResult{}, err
	}
	if (params.GuestSessionID != nil) == (params.NewGuest != nil) {
		return FeedbackResult{}, errors.New("feedback requires either an existing guest session or new guest session parameters")
	}
	if params.NewGuest != nil && len(params.NewGuest.TokenHash) != 32 {
		return FeedbackResult{}, errors.New("new guest session token hash must be 32 bytes")
	}
	params.Input = normalized
	return s.repo.UpsertOfferFeedback(ctx, params)
}

func ValidateFeedbackInput(input FeedbackInput) (FeedbackInput, error) {
	if input.Comment != nil {
		if !validTextFilter(*input.Comment, maxFeedbackCommentLen) {
			return FeedbackInput{}, validationError("comment must be valid UTF-8 without NUL bytes and at most 200 characters")
		}
		trimmed := strings.TrimSpace(*input.Comment)
		if trimmed == "" {
			input.Comment = nil
		} else {
			input.Comment = &trimmed
		}
	}

	switch input.Verdict {
	case FeedbackVerdictWorked:
		if input.Reason != nil {
			return FeedbackInput{}, validationError("reason is not allowed when verdict is worked")
		}
		if input.Comment != nil {
			return FeedbackInput{}, validationError("comment is not allowed when verdict is worked")
		}
		return input, nil
	case FeedbackVerdictFailed:
		if input.Reason == nil || !slices.Contains(validFailReasons, *input.Reason) {
			return FeedbackInput{}, validationError("reason must be one of the supported failure reasons")
		}
		if input.Comment != nil && *input.Reason != FailReasonOther {
			return FeedbackInput{}, validationError("comment is only allowed when reason is other")
		}
		return input, nil
	default:
		return FeedbackInput{}, validationError("verdict must be worked or failed")
	}
}
