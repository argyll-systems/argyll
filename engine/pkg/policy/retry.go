package policy

import (
	"math"
	"net/http"
	"time"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// RetryStartAction describes what retry task handling should do with a work item when its scheduled
// retry callback fires
type RetryStartAction int

const (
	// RetryStartIgnore means the work item is already in a state retry handling should not touch
	RetryStartIgnore RetryStartAction = iota

	// RetryStartWait means retry handling should schedule another callback at the returned time,
	// which is the work item's pending retry timestamp
	RetryStartWait

	// RetryStartCheckPending means pending work may start only after normal predicate and
	// parallelism checks are applied by the executor
	RetryStartCheckPending
)

const maxServerErrorStatus = 599

// RetryConfigArgs pairs optional Step settings with the engine's work defaults
type RetryConfigArgs struct {
	Step     *api.WorkConfig
	Defaults *api.WorkConfig
}

// RetryConfig applies work defaults and ignores negative delays on unvalidated Steps
func RetryConfig(args RetryConfigArgs) *api.WorkConfig {
	res := args.Step.WithDefaults(args.Defaults)
	if res.InitBackoff < 0 {
		res.InitBackoff = args.Defaults.InitBackoff
	}
	if res.MaxBackoff < 0 {
		res.MaxBackoff = args.Defaults.MaxBackoff
	}
	return res
}

// ShouldRetry applies the retry limit shared by invocation and compensation
func ShouldRetry(config *api.WorkConfig, count int) bool {
	if config.MaxRetries < 0 {
		return true
	}
	return config.MaxRetries > 0 && count < config.MaxRetries
}

// RetryAt returns the capped retry time. Unknown backoff strategies use a fixed delay
func RetryAt(when time.Time, config *api.WorkConfig, count int) time.Time {
	return when.Add(time.Duration(retryDelay(config, count)) * time.Millisecond)
}

// RetryableHTTPStatus reports whether a Step response or callback warrants another attempt
func RetryableHTTPStatus(status int) bool {
	if status >= http.StatusInternalServerError && status <= maxServerErrorStatus {
		return true
	}
	return status == http.StatusRequestTimeout || status == http.StatusTooManyRequests
}

// RetryStartDecision classifies retry task handling for a work item at the supplied time. It keeps
// the state/timestamp policy separate from executor concerns such as predicates, dispatch locality,
// and event raising
func RetryStartDecision(work *api.WorkState, when time.Time) (RetryStartAction, time.Time) {
	if !WorkPending(work.Status) {
		return RetryStartIgnore, time.Time{}
	}
	if !work.NextRetryAt.IsZero() && work.NextRetryAt.After(when) {
		return RetryStartWait, work.NextRetryAt
	}
	return RetryStartCheckPending, time.Time{}
}

// RecoverableDeadline returns when recovery should schedule a work item for retry handling. Only
// pending work qualifies, at NextRetryAt when one exists, with active-step pending work also
// recoverable immediately
func RecoverableDeadline(
	ex *api.ExecutionState, work *api.WorkState, when time.Time,
) (time.Time, bool) {
	if !WorkPending(work.Status) {
		return time.Time{}, false
	}
	if !work.NextRetryAt.IsZero() {
		return work.NextRetryAt, true
	}
	if ex.Status == api.StepActive {
		return when, true
	}
	return time.Time{}, false
}

// CompRetryAt returns when a pending compensation should next be attempted, and whether it is
// waiting for one. A lapsed time means attempt it now
func CompRetryAt(work *api.WorkState, when time.Time) (time.Time, bool) {
	if !WorkCompPending(work.Status) {
		return time.Time{}, false
	}
	if work.NextRetryAt.After(when) {
		return work.NextRetryAt, true
	}
	return when, true
}

func retryDelay(config *api.WorkConfig, count int) int64 {
	limit := min(config.MaxBackoff, time.Duration(math.MaxInt64).Milliseconds())
	delay := min(config.InitBackoff, limit)
	if delay <= 0 || count <= 0 {
		return delay
	}

	switch config.BackoffType {
	case api.BackoffTypeLinear:
		if int64(count) >= limit/delay {
			return limit
		}
		delay *= int64(count) + 1
	case api.BackoffTypeExponential:
		if delay > limit>>count {
			return limit
		}
		delay <<= count
	}
	return delay
}
