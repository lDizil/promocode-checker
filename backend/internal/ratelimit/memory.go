package ratelimit

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

const numShards = 64

type shard struct {
	mu      sync.Mutex
	entries map[[16]byte]int64
}

type MemoryLimiter struct {
	ephemeralHashKey [32]byte
	shards           [numShards]shard
	maxPerShard      int
	cleanInterval    time.Duration
	now              func() time.Time
	stop             chan struct{}
	closeOnce        sync.Once
	wg               sync.WaitGroup
}

var _ Limiter = (*MemoryLimiter)(nil)

func NewMemoryLimiter(maxKeys int, cleanInterval time.Duration, now func() time.Time) (*MemoryLimiter, error) {
	if maxKeys < 1 {
		return nil, errors.New("rate limit maxKeys must be positive")
	}
	if cleanInterval <= 0 {
		return nil, errors.New("rate limit cleanInterval must be positive")
	}
	if now == nil {
		now = time.Now
	}

	var hashKey [32]byte
	if _, err := rand.Read(hashKey[:]); err != nil {
		return nil, fmt.Errorf("generate rate limit hash key: %w", err)
	}

	m := &MemoryLimiter{
		ephemeralHashKey: hashKey,
		maxPerShard:      max(1, (maxKeys+numShards-1)/numShards),
		cleanInterval:    cleanInterval,
		now:              now,
		stop:             make(chan struct{}),
	}
	for i := range numShards {
		m.shards[i].entries = make(map[[16]byte]int64)
	}

	m.wg.Go(m.cleanerLoop)
	return m, nil
}

type preparedCheck struct {
	check    Check
	key      [16]byte
	shardIdx int
	interval time.Duration
	tau      time.Duration
}

func (m *MemoryLimiter) AllowAll(ctx context.Context, checks []Check) (Decision, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return Decision{}, err
		}
	}
	if len(checks) == 0 {
		return Decision{Allowed: true}, nil
	}

	prepared, shardOrder, err := m.prepareChecks(checks)
	if err != nil {
		return Decision{}, err
	}

	for _, idx := range shardOrder {
		m.shards[idx].mu.Lock()
	}
	defer func() {
		for _, idx := range slices.Backward(shardOrder) {
			m.shards[idx].mu.Unlock()
		}
	}()

	nowNs := m.now().UTC().UnixNano()
	dec, pending := m.evaluateChecksLocked(prepared, nowNs)
	if !dec.Allowed {
		return dec, nil
	}

	for _, item := range prepared {
		sh := &m.shards[item.shardIdx]
		m.setShardEntry(sh, item.key, pending[item.key], nowNs)
	}
	return dec, nil
}

func (m *MemoryLimiter) evaluateChecksLocked(prepared []preparedCheck, nowNs int64) (dec Decision, pending map[[16]byte]int64) {
	pending = make(map[[16]byte]int64, len(prepared))
	var (
		hasDenied    bool
		worstDenied  Decision
		tightestPass Decision
	)

	for i, item := range prepared {
		storedTAT, exists := pending[item.key]
		if !exists {
			storedTAT, exists = m.shards[item.shardIdx].entries[item.key]
		}
		dec, nextTAT := evaluateGCRA(item.check.Policy, item.interval, item.tau, nowNs, storedTAT, exists, false)
		if !dec.Allowed {
			if isMoreRestrictive(dec, worstDenied, hasDenied) {
				worstDenied = dec
			}
			hasDenied = true
			continue
		}
		pending[item.key] = nextTAT
		if i == 0 || (!hasDenied && dec.Remaining < tightestPass.Remaining) {
			tightestPass = dec
		}
	}

	if hasDenied {
		return worstDenied, nil
	}
	return tightestPass, pending
}

func isMoreRestrictive(candidate, current Decision, hasCurrent bool) bool {
	if !hasCurrent {
		return true
	}
	if candidate.RetryAfter != current.RetryAfter {
		return candidate.RetryAfter > current.RetryAfter
	}
	return candidate.ResetAfter > current.ResetAfter
}

func (m *MemoryLimiter) Peek(ctx context.Context, check Check) (Decision, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return Decision{}, err
		}
	}
	if err := ValidatePolicy(check.Policy); err != nil {
		return Decision{}, err
	}

	interval := check.Policy.Window / time.Duration(check.Policy.Limit)
	tau := time.Duration(check.Policy.Burst-1) * interval
	key := m.bucketKey(check.Scope, check.Policy.Name, check.Key)
	sh := &m.shards[int(key[0]&(numShards-1))]

	sh.mu.Lock()
	storedTAT, exists := sh.entries[key]
	sh.mu.Unlock()

	nowNs := m.now().UTC().UnixNano()
	dec, _ := evaluateGCRA(check.Policy, interval, tau, nowNs, storedTAT, exists, true)
	return dec, nil
}

func (m *MemoryLimiter) Close() {
	m.closeOnce.Do(func() {
		close(m.stop)
		m.wg.Wait()
	})
}

func (m *MemoryLimiter) cleanerLoop() {
	ticker := time.NewTicker(m.cleanInterval)
	defer ticker.Stop()

	for {
		select {
		case <-m.stop:
			return
		case <-ticker.C:
			m.cleanup(m.now().UTC().UnixNano())
		}
	}
}

func (m *MemoryLimiter) cleanup(nowNs int64) {
	for i := range numShards {
		sh := &m.shards[i]
		sh.mu.Lock()
		for k, tat := range sh.entries {
			if tat <= nowNs {
				delete(sh.entries, k)
			}
		}
		sh.mu.Unlock()
	}
}

func (m *MemoryLimiter) prepareChecks(checks []Check) ([]preparedCheck, []int, error) {
	prepared := make([]preparedCheck, len(checks))
	shardOrder := make([]int, 0, len(checks))

	for i, c := range checks {
		if err := ValidatePolicy(c.Policy); err != nil {
			return nil, nil, err
		}
		interval := c.Policy.Window / time.Duration(c.Policy.Limit)
		tau := time.Duration(c.Policy.Burst-1) * interval
		key := m.bucketKey(c.Scope, c.Policy.Name, c.Key)
		idx := int(key[0] & (numShards - 1))

		prepared[i] = preparedCheck{
			check:    c,
			key:      key,
			shardIdx: idx,
			interval: interval,
			tau:      tau,
		}
		if !slices.Contains(shardOrder, idx) {
			shardOrder = append(shardOrder, idx)
		}
	}

	slices.Sort(shardOrder)
	return prepared, shardOrder, nil
}

func (m *MemoryLimiter) setShardEntry(sh *shard, key [16]byte, tat, nowNs int64) {
	if _, exists := sh.entries[key]; exists {
		sh.entries[key] = tat
		return
	}
	if len(sh.entries) >= m.maxPerShard {
		for k, existingTAT := range sh.entries {
			if existingTAT <= nowNs {
				delete(sh.entries, k)
			}
		}
	}
	if len(sh.entries) >= m.maxPerShard {
		var (
			hasMin bool
			minKey [16]byte
			minTAT int64
		)
		for k, existingTAT := range sh.entries {
			if !hasMin || existingTAT < minTAT {
				hasMin = true
				minKey = k
				minTAT = existingTAT
			}
		}
		if hasMin {
			delete(sh.entries, minKey)
		}
	}
	sh.entries[key] = tat
}

func (m *MemoryLimiter) bucketKey(scope Scope, policyName, key string) [16]byte {
	mac := hmac.New(sha256.New, m.ephemeralHashKey[:])
	_, _ = mac.Write([]byte(scope))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(policyName))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(key))
	sum := mac.Sum(nil)

	var out [16]byte
	copy(out[:], sum[:16])
	return out
}

func evaluateGCRA(
	policy Policy,
	interval, tau time.Duration,
	nowNs, storedTAT int64,
	exists bool,
	peek bool,
) (dec Decision, nextTAT int64) {
	baseTAT := nowNs
	if exists && storedTAT > baseTAT {
		baseTAT = storedTAT
	}
	allowAt := baseTAT - int64(tau)
	if nowNs < allowAt {
		retryAfter := max(time.Second, ceilSeconds(time.Duration(allowAt-nowNs)))
		resetAfter := max(retryAfter, ceilSeconds(time.Duration(baseTAT-nowNs)))
		return Decision{
			Allowed:    false,
			Policy:     policy,
			Remaining:  0,
			RetryAfter: retryAfter,
			ResetAfter: resetAfter,
		}, storedTAT
	}

	effectiveTAT := baseTAT
	if !peek {
		effectiveTAT = baseTAT + int64(interval)
	}
	diff := time.Duration(effectiveTAT - nowNs)
	remaining := min(policy.Burst, max(0, int64((tau-diff+interval)/interval)))

	return Decision{
		Allowed:    true,
		Policy:     policy,
		Remaining:  remaining,
		ResetAfter: ceilSeconds(diff),
	}, effectiveTAT
}

func ceilSeconds(d time.Duration) time.Duration {
	if d <= 0 {
		return 0
	}
	secs := int64(d+time.Second-1) / int64(time.Second)
	return time.Duration(secs) * time.Second
}
