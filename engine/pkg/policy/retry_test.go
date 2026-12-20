package policy_test

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

func TestRetryConfig(t *testing.T) {
	defaults := &api.WorkConfig{
		MaxRetries:  2,
		InitBackoff: 10,
		MaxBackoff:  35,
		BackoffType: api.BackoffTypeLinear,
	}
	step := &api.WorkConfig{
		MaxRetries:  -1,
		InitBackoff: -1,
		MaxBackoff:  -1,
	}
	cfg := policy.RetryConfig(policy.RetryConfigArgs{
		Step:     step,
		Defaults: defaults,
	})
	assert.Equal(t, step.MaxRetries, cfg.MaxRetries)
	assert.Equal(t, defaults.InitBackoff, cfg.InitBackoff)
	assert.Equal(t, defaults.MaxBackoff, cfg.MaxBackoff)
	assert.Equal(t, defaults.BackoffType, cfg.BackoffType)
	assert.Equal(t, int64(-1), step.InitBackoff)
}

func TestShouldRetry(t *testing.T) {
	for _, tt := range []struct {
		name  string
		limit int
		count int
		retry bool
	}{
		{name: "disabled"},
		{name: "below limit", limit: 2, count: 1, retry: true},
		{name: "at limit", limit: 2, count: 2},
		{name: "above limit", limit: 2, count: 3},
		{name: "unlimited", limit: -1, count: math.MaxInt, retry: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := policy.RetryConfig(policy.RetryConfigArgs{
				Defaults: &api.WorkConfig{MaxRetries: tt.limit},
			})
			assert.Equal(t, tt.retry, policy.ShouldRetry(cfg, tt.count))
		})
	}
}

func TestRetryAt(t *testing.T) {
	now := time.Unix(1, 0)
	for _, tt := range []struct {
		strategy string
		count    int
		delay    time.Duration
	}{
		{strategy: api.BackoffTypeFixed, count: 2, delay: 10 * time.Millisecond},
		{strategy: api.BackoffTypeLinear, count: 2, delay: 30 * time.Millisecond},
		{strategy: api.BackoffTypeLinear, count: 3, delay: 35 * time.Millisecond},
		{strategy: api.BackoffTypeLinear, count: math.MaxInt, delay: 35 * time.Millisecond},
		{strategy: api.BackoffTypeExponential, count: 1, delay: 20 * time.Millisecond},
		{strategy: api.BackoffTypeExponential, count: 2, delay: 35 * time.Millisecond},
		{strategy: api.BackoffTypeExponential, count: math.MaxInt, delay: 35 * time.Millisecond},
		{strategy: "unknown", count: 2, delay: 10 * time.Millisecond},
	} {
		t.Run(fmt.Sprintf("%s/%d", tt.strategy, tt.count), func(t *testing.T) {
			cfg := &api.WorkConfig{
				InitBackoff: 10,
				MaxBackoff:  35,
				BackoffType: tt.strategy,
			}
			assert.Equal(t, now.Add(tt.delay), policy.RetryAt(now, cfg, tt.count))
		})
	}
}

func TestRetryDurationLimit(t *testing.T) {
	now := time.Unix(1, 0)
	limit := time.Duration(math.MaxInt64).Milliseconds()
	for _, delay := range []int64{limit - 1, limit, limit + 1, math.MaxInt64} {
		t.Run(strconv.FormatInt(delay, 10), func(t *testing.T) {
			cfg := &api.WorkConfig{
				InitBackoff: delay,
				MaxBackoff:  delay,
			}
			want := time.Duration(min(delay, limit)) * time.Millisecond
			assert.Equal(t, now.Add(want), policy.RetryAt(now, cfg, 0))
		})
	}
}

func TestRetryableHTTPStatus(t *testing.T) {
	for _, tt := range []struct {
		status int
		retry  bool
	}{
		{status: http.StatusBadRequest},
		{status: http.StatusRequestTimeout, retry: true},
		{status: http.StatusTooManyRequests, retry: true},
		{status: 499},
		{status: http.StatusInternalServerError, retry: true},
		{status: http.StatusServiceUnavailable, retry: true},
		{status: 599, retry: true},
		{status: 600},
	} {
		t.Run(strconv.Itoa(tt.status), func(t *testing.T) {
			assert.Equal(t, tt.retry, policy.RetryableHTTPStatus(tt.status))
		})
	}
}

func TestRecoverableDeadline(t *testing.T) {
	now := time.Unix(10, 0)
	later := time.Unix(20, 0)

	_, ok := policy.RecoverableDeadline(
		&api.ExecutionState{Status: api.StepActive}, &api.WorkState{Status: api.WorkActive}, now,
	)
	assert.False(t, ok)

	at, ok := policy.RecoverableDeadline(
		&api.ExecutionState{Status: api.StepPending},
		&api.WorkState{
			Status:      api.WorkPending,
			NextRetryAt: later,
		}, now,
	)
	assert.True(t, ok)
	assert.Equal(t, later, at)

	at, ok = policy.RecoverableDeadline(
		&api.ExecutionState{Status: api.StepActive}, &api.WorkState{Status: api.WorkPending}, now,
	)
	assert.True(t, ok)
	assert.Equal(t, now, at)

	_, ok = policy.RecoverableDeadline(
		&api.ExecutionState{Status: api.StepPending},
		&api.WorkState{
			Status:      api.WorkFailed,
			NextRetryAt: later,
		}, now,
	)
	assert.False(t, ok)

	_, ok = policy.RecoverableDeadline(
		&api.ExecutionState{Status: api.StepActive}, &api.WorkState{Status: api.WorkNotCompleted},
		now,
	)
	assert.False(t, ok)

	_, ok = policy.RecoverableDeadline(
		&api.ExecutionState{Status: api.StepPending}, &api.WorkState{Status: api.WorkPending}, now,
	)
	assert.False(t, ok)
}

func TestRetryStartDecision(t *testing.T) {
	now := time.Unix(10, 0)
	later := time.Unix(20, 0)

	action, at := policy.RetryStartDecision(
		&api.WorkState{
			Status:      api.WorkPending,
			NextRetryAt: later,
		}, now,
	)
	assert.Equal(t, policy.RetryStartWait, action)
	assert.Equal(t, later, at)

	action, _ = policy.RetryStartDecision(
		&api.WorkState{Status: api.WorkPending}, now,
	)
	assert.Equal(t, policy.RetryStartCheckPending, action)

	action, _ = policy.RetryStartDecision(
		&api.WorkState{
			Status:      api.WorkFailed,
			NextRetryAt: now.Add(-time.Second),
		},
		now,
	)
	assert.Equal(t, policy.RetryStartIgnore, action)

	action, _ = policy.RetryStartDecision(
		&api.WorkState{Status: api.WorkSucceeded}, now,
	)
	assert.Equal(t, policy.RetryStartIgnore, action)

	action, _ = policy.RetryStartDecision(
		&api.WorkState{Status: api.WorkActive}, now,
	)
	assert.Equal(t, policy.RetryStartIgnore, action)

	// Not-completed work is settled by the same command that reports it, so retry handling never
	// finds one to restart
	action, _ = policy.RetryStartDecision(
		&api.WorkState{Status: api.WorkNotCompleted}, now,
	)
	assert.Equal(t, policy.RetryStartIgnore, action)
}

func TestCompRetryAt(t *testing.T) {
	now := time.Unix(10, 0)
	later := time.Unix(20, 0)

	at, ok := policy.CompRetryAt(
		&api.WorkState{
			Status:      api.WorkCompPending,
			NextRetryAt: later,
		}, now,
	)
	assert.True(t, ok)
	assert.Equal(t, later, at)

	at, ok = policy.CompRetryAt(
		&api.WorkState{Status: api.WorkCompPending}, now,
	)
	assert.True(t, ok)
	assert.Equal(t, now, at)

	_, ok = policy.CompRetryAt(
		&api.WorkState{Status: api.WorkCompensating}, now,
	)
	assert.False(t, ok)

	_, ok = policy.CompRetryAt(
		&api.WorkState{Status: api.WorkCompensated}, now,
	)
	assert.False(t, ok)
}

func TestRetryDerivation(t *testing.T) {
	now := time.Unix(10, 0)
	skewed := now.Add(time.Hour)
	// Beyond the skew, so the retry time is still pending on the second call
	later := skewed.Add(time.Hour)

	t.Run("pending retry ignores the clock", func(t *testing.T) {
		at, ok := policy.RecoverableDeadline(
			&api.ExecutionState{Status: api.StepPending},
			&api.WorkState{
				Status:      api.WorkPending,
				NextRetryAt: later,
			}, now,
		)
		assert.True(t, ok)

		again, ok := policy.RecoverableDeadline(
			&api.ExecutionState{Status: api.StepPending},
			&api.WorkState{
				Status:      api.WorkPending,
				NextRetryAt: later,
			}, skewed,
		)
		assert.True(t, ok)
		assert.Equal(t, at, again)
	})

	t.Run("pending compensation ignores the clock", func(t *testing.T) {
		work := &api.WorkState{
			Status:      api.WorkCompPending,
			NextRetryAt: later,
		}
		at, ok := policy.CompRetryAt(work, now)
		assert.True(t, ok)

		again, ok := policy.CompRetryAt(work, skewed)
		assert.True(t, ok)
		assert.Equal(t, at, again)
	})
}
