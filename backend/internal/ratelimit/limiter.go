package ratelimit

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type Scope string

const (
	ScopeIP      Scope = "ip"
	ScopeSubnet  Scope = "subnet"
	ScopeSession Scope = "session"
	ScopeGlobal  Scope = "global"
)

type Policy struct {
	Name   string
	Limit  int64
	Window time.Duration
	Burst  int64 // 1 <= Burst <= Limit
}

type Check struct {
	Scope  Scope
	Key    string // normalized prefix for ScopeIP/ScopeSubnet; "" for ScopeGlobal
	Policy Policy
}

type Decision struct {
	Allowed    bool
	Policy     Policy
	Remaining  int64
	RetryAfter time.Duration // >= 1s when Allowed == false
	ResetAfter time.Duration // >= RetryAfter when Allowed == false
}

type Limiter interface {
	AllowAll(ctx context.Context, checks []Check) (Decision, error)
	Peek(ctx context.Context, check Check) (Decision, error)
	Close()
}

var (
	ReadIPPolicy                    = Policy{Name: "read_ip", Limit: 120, Window: time.Minute, Burst: 30}
	ReadSubnetPolicy                = Policy{Name: "read_subnet", Limit: 600, Window: time.Minute, Burst: 120}
	SearchIPPolicy                  = Policy{Name: "search_ip", Limit: 40, Window: time.Minute, Burst: 15}
	SearchSubnetPolicy              = Policy{Name: "search_subnet", Limit: 200, Window: time.Minute, Burst: 40}
	GuestEndpointIPPolicy           = Policy{Name: "guest_endpoint_ip", Limit: 30, Window: time.Minute, Burst: 10}
	GuestEndpointSubnetPolicy       = Policy{Name: "guest_endpoint_subnet", Limit: 150, Window: time.Minute, Burst: 50}
	GuestCreateIPHourlyPolicy       = Policy{Name: "guest_create_ip_1h", Limit: 5, Window: time.Hour, Burst: 3}
	GuestCreateIPDailyPolicy        = Policy{Name: "guest_create_ip_24h", Limit: 15, Window: 24 * time.Hour, Burst: 15}
	GuestCreateSubnetHourlyPolicy   = Policy{Name: "guest_create_subnet_1h", Limit: 30, Window: time.Hour, Burst: 30}
	GuestCreateGlobalPolicy         = Policy{Name: "guest_create_global_1m", Limit: 500, Window: time.Minute, Burst: 500}
	AuthFailIPPolicy                = Policy{Name: "auth_fail_ip", Limit: 20, Window: 5 * time.Minute, Burst: 20}
	SubmissionSessionHourlyPolicy   = Policy{Name: "submission_session_1h", Limit: 3, Window: time.Hour, Burst: 2}
	SubmissionSessionDailyPolicy    = Policy{Name: "submission_session_24h", Limit: 10, Window: 24 * time.Hour, Burst: 10}
	SubmissionIPHourlyPolicy        = Policy{Name: "submission_ip_1h", Limit: 5, Window: time.Hour, Burst: 2}
	SubmissionIPDailyPolicy         = Policy{Name: "submission_ip_24h", Limit: 15, Window: 24 * time.Hour, Burst: 15}
	SubmissionSubnetHourlyPolicy    = Policy{Name: "submission_subnet_1h", Limit: 20, Window: time.Hour, Burst: 20}
	SubmissionGlobalHourlyPolicy    = Policy{Name: "submission_global_1h", Limit: 200, Window: time.Hour, Burst: 200}
	FeedbackIPPolicy                = Policy{Name: "feedback_ip_1h", Limit: 15, Window: time.Hour, Burst: 5}
	FeedbackSubnetPolicy            = Policy{Name: "feedback_subnet_1h", Limit: 60, Window: time.Hour, Burst: 60}
	FeedbackOfferIPPolicy           = Policy{Name: "feedback_offer_ip_24h", Limit: 3, Window: 24 * time.Hour, Burst: 3}
	FeedbackOfferSubnetPolicy       = Policy{Name: "feedback_offer_subnet_24h", Limit: 15, Window: 24 * time.Hour, Burst: 15}
	FeedbackSessionHourlyPolicy     = Policy{Name: "feedback_session_1h", Limit: 10, Window: time.Hour, Burst: 5}
	FeedbackSessionDailyPolicy      = Policy{Name: "feedback_session_24h", Limit: 30, Window: 24 * time.Hour, Burst: 30}
	FeedbackOfferSessionDailyPolicy = Policy{Name: "feedback_offer_session_24h", Limit: 3, Window: 24 * time.Hour, Burst: 3}
	CheckSessionHourlyPolicy        = Policy{Name: "check_session_1h", Limit: 5, Window: time.Hour, Burst: 2}
	CheckSessionDailyPolicy         = Policy{Name: "check_session_24h", Limit: 15, Window: 24 * time.Hour, Burst: 15}
	CheckIPHourlyPolicy             = Policy{Name: "check_ip_1h", Limit: 8, Window: time.Hour, Burst: 2}
	CheckIPDailyPolicy              = Policy{Name: "check_ip_24h", Limit: 20, Window: 24 * time.Hour, Burst: 20}
	CheckSubnetHourlyPolicy         = Policy{Name: "check_subnet_1h", Limit: 30, Window: time.Hour, Burst: 30}
	CheckFarmGlobalPolicy           = Policy{Name: "check_farm_global_1m", Limit: 30, Window: time.Minute, Burst: 30}
	CheckGuestActivePolicy          = Policy{Name: "check_guest_active", Limit: 2, Window: time.Minute, Burst: 2}
	CheckGlobalActivePolicy         = Policy{Name: "check_global_active", Limit: 100, Window: time.Minute, Burst: 100}
	CheckStatusSessionPolicy        = Policy{Name: "check_status_session_1m", Limit: 30, Window: time.Minute, Burst: 10}
	CheckStatusIPPolicy             = Policy{Name: "check_status_ip_1m", Limit: 60, Window: time.Minute, Burst: 15}
	CheckStatusSubnetPolicy         = Policy{Name: "check_status_subnet_1m", Limit: 300, Window: time.Minute, Burst: 300}
)

func ValidatePolicy(p Policy) error {
	if p.Name == "" {
		return errors.New("rate limit policy name must not be empty")
	}
	if p.Limit <= 0 {
		return fmt.Errorf("rate limit policy %q limit must be positive", p.Name)
	}
	if p.Window <= 0 {
		return fmt.Errorf("rate limit policy %q window must be positive", p.Name)
	}
	if p.Burst < 1 || p.Burst > p.Limit {
		return fmt.Errorf("rate limit policy %q burst must be between 1 and limit", p.Name)
	}
	if p.Window/time.Duration(p.Limit) <= 0 {
		return fmt.Errorf("rate limit policy %q emission interval must be positive", p.Name)
	}
	return nil
}

type NoopLimiter struct{}

var _ Limiter = NoopLimiter{}

func (NoopLimiter) AllowAll(_ context.Context, checks []Check) (Decision, error) {
	if len(checks) == 0 {
		return Decision{Allowed: true}, nil
	}
	return Decision{
		Allowed:   true,
		Policy:    checks[0].Policy,
		Remaining: checks[0].Policy.Burst,
	}, nil
}

func (NoopLimiter) Peek(_ context.Context, check Check) (Decision, error) {
	return Decision{
		Allowed:   true,
		Policy:    check.Policy,
		Remaining: check.Policy.Burst,
	}, nil
}

func (NoopLimiter) Close() {}
