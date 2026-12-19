package ratelimit

import (
	"runtime"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMemoryLimiterGCRAAndHeadersMath(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	limiter, err := NewMemoryLimiter(1000, time.Minute, func() time.Time { return now })
	require.NoError(t, err)
	defer limiter.Close()

	// Submissions-like example from spec §4.3: 3/hour, burst 2 -> T = 1200s, tau = 1200s.
	policy := Policy{Name: "test_sub", Limit: 3, Window: time.Hour, Burst: 2}
	check := Check{Scope: ScopeIP, Key: "203.0.113.5/32", Policy: policy}

	// Peek on clean bucket returns full burst and 0 ResetAfter without consuming.
	peeked, err := limiter.Peek(t.Context(), check)
	require.NoError(t, err)
	assert.True(t, peeked.Allowed)
	assert.Equal(t, int64(2), peeked.Remaining)
	assert.Equal(t, time.Duration(0), peeked.ResetAfter)

	// 1st request at t=0: allowed, remaining=1, reset=1200s.
	d1, err := limiter.AllowAll(t.Context(), []Check{check})
	require.NoError(t, err)
	assert.True(t, d1.Allowed)
	assert.Equal(t, int64(1), d1.Remaining)
	assert.Equal(t, 1200*time.Second, d1.ResetAfter)

	// 2nd request at t=0 (burst 2): allowed, remaining=0, reset=2400s.
	d2, err := limiter.AllowAll(t.Context(), []Check{check})
	require.NoError(t, err)
	assert.True(t, d2.Allowed)
	assert.Equal(t, int64(0), d2.Remaining)
	assert.Equal(t, 2400*time.Second, d2.ResetAfter)

	// Peek at t = 1200s - 41.2s (allowAt - now = 41.2s -> RetryAfter=42s, ResetAfter=1242s).
	now = now.Add(1200*time.Second - 41200*time.Millisecond)
	peekDenied, err := limiter.Peek(t.Context(), check)
	require.NoError(t, err)
	assert.False(t, peekDenied.Allowed)
	assert.Equal(t, int64(0), peekDenied.Remaining)
	assert.Equal(t, 42*time.Second, peekDenied.RetryAfter)
	assert.Equal(t, 1242*time.Second, peekDenied.ResetAfter)

	// AllowAll at same time: rejected with identical RetryAfter=42s, ResetAfter=1242s.
	d3, err := limiter.AllowAll(t.Context(), []Check{check})
	require.NoError(t, err)
	assert.False(t, d3.Allowed)
	assert.Equal(t, int64(0), d3.Remaining)
	assert.Equal(t, 42*time.Second, d3.RetryAfter)
	assert.Equal(t, 1242*time.Second, d3.ResetAfter)

	// Advance past allowAt (+42s): next slot opens, remaining=0, allowed=true.
	now = now.Add(42 * time.Second)
	d4, err := limiter.AllowAll(t.Context(), []Check{check})
	require.NoError(t, err)
	assert.True(t, d4.Allowed)
	assert.Equal(t, int64(0), d4.Remaining)
}

func TestMemoryLimiterAllowAllIsAtomicAndReturnsWorstRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	limiter, err := NewMemoryLimiter(1000, time.Minute, func() time.Time { return now })
	require.NoError(t, err)
	defer limiter.Close()

	p1 := Policy{Name: "fast", Limit: 60, Window: time.Minute, Burst: 1}  // T = 1s
	p2 := Policy{Name: "slow", Limit: 1, Window: time.Minute, Burst: 1}   // T = 60s
	p3 := Policy{Name: "medium", Limit: 6, Window: time.Minute, Burst: 1} // T = 10s

	c1 := Check{Scope: ScopeIP, Key: "198.51.100.1/32", Policy: p1}
	c2 := Check{Scope: ScopeSubnet, Key: "198.51.100.0/24", Policy: p2}
	c3 := Check{Scope: ScopeGlobal, Key: "", Policy: p3}

	// Exhaust c2 and c3 beforehand so both deny at t=0.
	res, err := limiter.AllowAll(t.Context(), []Check{c2, c3})
	require.NoError(t, err)
	require.True(t, res.Allowed)

	// Now c1 is fresh (would allow!), while c2 (RetryAfter 60s) and c3 (RetryAfter 10s) both deny.
	denied, err := limiter.AllowAll(t.Context(), []Check{c1, c2, c3})
	require.NoError(t, err)
	assert.False(t, denied.Allowed)
	assert.Equal(t, p2.Name, denied.Policy.Name)
	assert.Equal(t, 60*time.Second, denied.RetryAfter)

	// c1 MUST NOT have been burned!
	peekC1, err := limiter.Peek(t.Context(), c1)
	require.NoError(t, err)
	assert.True(t, peekC1.Allowed)
	assert.Equal(t, int64(1), peekC1.Remaining)
}

func TestMemoryLimiterEvictsMinTATWhenShardFull(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	shortPolicy := Policy{Name: "short", Limit: 1, Window: 10 * time.Second, Burst: 1}
	longPolicy := Policy{Name: "long", Limit: 1, Window: time.Hour, Burst: 1}

	// With maxPerShard=2 (maxKeys=128), insert longKey (tat=now+1h) and shortKey (tat=now+10s).
	limiter, err := NewMemoryLimiter(128, time.Minute, func() time.Time { return now })
	require.NoError(t, err)
	defer limiter.Close()

	findKeyInShard0 := func(policyName string, exclude ...string) string {
		for i := range 10000 {
			candidate := policyName + "-" + time.Duration(i).String()
			if slices.Contains(exclude, candidate) {
				continue
			}
			if int(limiter.bucketKey(ScopeIP, policyName, candidate)[0]&(numShards-1)) == 0 {
				return candidate
			}
		}
		t.Fatalf("failed to find key in shard 0 for policy %s", policyName)
		return ""
	}

	longKey := findKeyInShard0(longPolicy.Name)
	shortKey := findKeyInShard0(shortPolicy.Name)
	thirdKey := findKeyInShard0(shortPolicy.Name, shortKey)

	longCheck := Check{Scope: ScopeIP, Key: longKey, Policy: longPolicy}
	shortCheck := Check{Scope: ScopeIP, Key: shortKey, Policy: shortPolicy}
	thirdCheck := Check{Scope: ScopeIP, Key: thirdKey, Policy: shortPolicy}

	_, err = limiter.AllowAll(t.Context(), []Check{longCheck})
	require.NoError(t, err)
	_, err = limiter.AllowAll(t.Context(), []Check{shortCheck})
	require.NoError(t, err)
	// Inserting thirdCheck into full shard 0 must evict shortCheck (min tat = now+10s), NOT longCheck (tat = now+1h)!
	_, err = limiter.AllowAll(t.Context(), []Check{thirdCheck})
	require.NoError(t, err)

	peekLong, err := limiter.Peek(t.Context(), longCheck)
	require.NoError(t, err)
	assert.False(t, peekLong.Allowed, "long-window block must not be evicted before shorter-window entries")

	peekShort, err := limiter.Peek(t.Context(), shortCheck)
	require.NoError(t, err)
	assert.True(t, peekShort.Allowed, "shortest-tat entry should be evicted")
}

func TestMemoryLimiterCleanupAndCloseNoLeak(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	curNow := now
	limiter, err := NewMemoryLimiter(1000, 10*time.Millisecond, func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return curNow
	})
	require.NoError(t, err)

	check := Check{Scope: ScopeIP, Key: "192.0.2.5/32", Policy: ReadIPPolicy}
	_, err = limiter.AllowAll(t.Context(), []Check{check})
	require.NoError(t, err)

	mu.Lock()
	curNow = now.Add(time.Hour)
	mu.Unlock()

	require.Eventually(t, func() bool {
		limiter.cleanup(curNow.UnixNano())
		total := 0
		for i := range numShards {
			limiter.shards[i].mu.Lock()
			total += len(limiter.shards[i].entries)
			limiter.shards[i].mu.Unlock()
		}
		return total == 0
	}, time.Second, 10*time.Millisecond)

	before := runtime.NumGoroutine()
	limiter.Close()
	limiter.Close() // idempotent
	require.Eventually(t, func() bool {
		return runtime.NumGoroutine() <= before
	}, time.Second, 10*time.Millisecond)
}

func TestMemoryLimiterConcurrentAccessAndValidation(t *testing.T) {
	_, err := NewMemoryLimiter(0, time.Minute, nil)
	require.Error(t, err)
	_, err = NewMemoryLimiter(100, 0, nil)
	require.Error(t, err)

	limiter, err := NewMemoryLimiter(1000, time.Minute, nil)
	require.NoError(t, err)
	defer limiter.Close()

	_, err = limiter.AllowAll(t.Context(), []Check{{Scope: ScopeIP, Key: "k", Policy: Policy{Name: "bad", Limit: 10, Window: time.Minute, Burst: 11}}})
	require.Error(t, err)

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 25 {
				c1 := Check{Scope: ScopeIP, Key: "192.0.2.1/32", Policy: ReadIPPolicy}
				c2 := Check{Scope: ScopeSubnet, Key: "192.0.2.0/24", Policy: ReadSubnetPolicy}
				_, _ = limiter.AllowAll(t.Context(), []Check{c1, c2})
				_, _ = limiter.Peek(t.Context(), Check{Scope: ScopeIP, Key: strconv.Itoa(g) + "-" + strconv.Itoa(i), Policy: SearchIPPolicy})
			}
		})
	}
	wg.Wait()
}

func TestBuiltinFeedbackPoliciesAreValid(t *testing.T) {
	policies := []Policy{
		ReadIPPolicy, ReadSubnetPolicy,
		SearchIPPolicy, SearchSubnetPolicy,
		GuestEndpointIPPolicy, GuestEndpointSubnetPolicy,
		GuestCreateIPHourlyPolicy, GuestCreateIPDailyPolicy, GuestCreateSubnetHourlyPolicy, GuestCreateGlobalPolicy,
		AuthFailIPPolicy,
		SubmissionSessionHourlyPolicy, SubmissionSessionDailyPolicy, SubmissionIPHourlyPolicy, SubmissionIPDailyPolicy,
		SubmissionSubnetHourlyPolicy, SubmissionGlobalHourlyPolicy,
		FeedbackIPPolicy, FeedbackSubnetPolicy, FeedbackOfferIPPolicy, FeedbackOfferSubnetPolicy,
		FeedbackSessionHourlyPolicy, FeedbackSessionDailyPolicy, FeedbackOfferSessionDailyPolicy,
		CheckSessionHourlyPolicy, CheckSessionDailyPolicy, CheckIPHourlyPolicy, CheckIPDailyPolicy,
		CheckSubnetHourlyPolicy, CheckFarmGlobalPolicy, CheckGuestActivePolicy, CheckGlobalActivePolicy,
		CheckStatusSessionPolicy, CheckStatusIPPolicy, CheckStatusSubnetPolicy,
	}
	for _, p := range policies {
		require.NoError(t, ValidatePolicy(p))
	}
}
