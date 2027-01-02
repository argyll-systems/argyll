package tests

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/internal/assert/wait"
	"github.com/argyll-systems/argyll/engine/internal/engine"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

const duplicateCount = 8

// TestCompleteUnstartedAttempt rejects a result for work still waiting for capacity
func TestCompleteUnstartedAttempt(t *testing.T) {
	st := forEach(service("s", "y"), 1, "x")
	r := start(t, goals("s"), api.InitArgs{"x": {1, 2}}, st)
	fs := api.FlowStep{
		FlowID: r.flowID,
		StepID: st.ID,
	}
	for tkn, work := range r.step(st.ID).WorkItems {
		if work.Status != api.WorkPending {
			continue
		}
		err := r.environment.Engine.CompleteWork(fs, api.Attempt{Token: tkn}, nil, nil)
		assert.ErrorIs(t, err, api.ErrInvalidWorkTransition)
		return
	}
	assert.Fail(t, "no queued Work Item")
}

// TestUnknownWork checks that an invalid token or Step leaves the real attempt active
func TestUnknownWork(t *testing.T) {
	r := start(t, goals("s"), nil, service("s"))
	e := r.environment.Engine
	fs, tkn := r.item("s")
	err := e.RetryWork(fs, api.Attempt{Token: "missing"}, assert.AnError, nil)
	assert.ErrorIs(t, err, api.ErrWorkItemNotFound)
	fs.StepID = "missing"
	err = e.CompleteWork(fs, api.Attempt{Token: tkn}, nil, nil)
	assert.ErrorIs(t, err, engine.ErrStepNotInPlan)
	r.check("s", api.WorkActive)
}

// TestFailUnissuedAttempt keeps the active attempt open when a report names an invalid attempt
func TestFailUnissuedAttempt(t *testing.T) {
	r := start(t, goals("s"), nil, service("s", "y"))
	fs, tkn := r.item("s")
	for _, number := range []int{-1, 1} {
		attempt := api.Attempt{
			Token:  tkn,
			Number: number,
		}
		err := r.environment.Engine.FailWork(fs, attempt, assert.AnError, nil)
		assert.ErrorIs(t, err, api.ErrInvalidWorkTransition)
		r.check("s", api.WorkActive)
	}
}

// TestRetryExhaustion tests that Steps with MaxRetries eventually fail after exhausting retries
func TestRetryExhaustion(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		st := helpers.NewStepWithOutputs("failing-step", "result")
		st.WorkConfig = &api.WorkConfig{
			MaxRetries:  3,
			InitBackoff: 10,
			BackoffType: api.BackoffTypeFixed,
		}

		assert.NoError(t, env.Engine.RegisterStep(st))

		env.MockClient.SetError(st.ID, api.ErrWorkNotCompleted)

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		id := api.FlowID("test-retry-exhaustion")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartPlan(id, pl)
			assert.NoError(t, err)
		})
		assert.Equal(t, api.FlowFailed, fl.Status)

		assert.Equal(t, api.StepFailed, fl.Executions[st.ID].Status)

		invocations := env.MockClient.GetInvocations()
		assert.Len(t, invocations, 4)
	})
}

// TestDuplicateRetry tests that a retryable failure counts once per attempt, however often and
// whenever it is delivered
func TestDuplicateRetry(t *testing.T) {
	s := service("s", "y")
	s.WorkConfig = &api.WorkConfig{
		MaxRetries:  1,
		InitBackoff: 1,
		MaxBackoff:  1,
	}
	r := start(t, goals("s"), nil, s)
	fs, tkn := r.item("s")
	first := api.Attempt{Token: tkn}
	busy := api.Usage{"cost": 3}

	r.environment.ConflictOnNextAppend(r.flowID)
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for range duplicateCount {
		wg.Go(func() {
			err := r.environment.Engine.RetryWork(fs, first, assert.AnError, busy)
			if err == nil {
				accepted.Add(1)
				return
			}
			assert.ErrorIs(t, err, api.ErrInvalidWorkTransition)
		})
	}
	wg.Wait()
	assert.True(t, r.environment.ConflictFired())
	assert.EqualValues(t, 1, accepted.Load())

	r.elapsed.Add(windowMS)
	r.restart()
	r.check("s", api.WorkPending)
	assert.NoError(t, r.environment.Engine.Start())
	assert.Eventually(t, func() bool {
		return r.step("s").WorkItems[tkn].Status == api.WorkActive
	}, wait.DefaultTimeout, time.Millisecond)

	err := r.environment.Engine.RetryWork(fs, first, assert.AnError, busy)
	assert.ErrorIs(t, err, api.ErrInvalidWorkTransition)
	r.check("s", api.WorkActive)

	second := api.Attempt{
		Token:  tkn,
		Number: 1,
	}
	assert.NoError(t,
		r.environment.Engine.CompleteWork(fs, second, api.Args{"y": 1}, api.Usage{"cost": 7}))
	assert.Equal(t, api.FlowCompleted, r.state().Status)
	assert.Equal(t, api.Usage{"cost": 10}, r.step("s").WorkItems[tkn].Usage)
}

// TestStaleUsage tests that a result from an attempt that ended settles the work without its usage
func TestStaleUsage(t *testing.T) {
	for _, active := range []bool{true, false} {
		for _, succeeded := range []bool{true, false} {
			t.Run(fmt.Sprintf("active %t succeeded %t", active, succeeded), func(t *testing.T) {
				cost := func() *api.AttributeSpec {
					return &api.AttributeSpec{
						Role: api.RoleMetric,
						Metric: &api.MetricConfig{
							Selector: helpers.ArgEx("work.usage.cost"),
						},
					}
				}
				s := service("s")
				s.WorkConfig = &api.WorkConfig{
					MaxRetries:  1,
					InitBackoff: 1,
					MaxBackoff:  1,
				}
				s.Attributes["cost"] = cost()
				p := nested("p", "s")
				p.Attributes["cost"] = cost()
				r := prepare(t, s, p)
				assert.NoError(t, r.environment.Engine.RegisterFeed(&api.Feed{
					ID:         "cost",
					Name:       "Cost",
					Seed:       "[]",
					Fold:       helpers.ArgEx("[...feed, cost.value]"),
					Attributes: api.Slice[api.Name]{"cost"},
				}))
				r.begin(goals("p"), nil)
				child := r.child("p")
				fs, tkn := child.item("s")
				first := api.Attempt{Token: tkn}
				eng := r.environment.Engine
				assert.NoError(t, eng.RetryWork(fs, first, assert.AnError, api.Usage{"cost": 3}))
				if active {
					r.elapsed.Add(windowMS)
					assert.NoError(t, eng.Start())
					assert.Eventually(t, func() bool {
						return child.step("s").WorkItems[tkn].Status == api.WorkActive
					}, wait.DefaultTimeout, time.Millisecond)
				}

				late := api.Usage{"cost": 5}
				if succeeded {
					assert.NoError(t, eng.CompleteWork(fs, first, nil, late))
					r.settled()
				} else {
					assert.NoError(t, eng.FailWork(fs, first, assert.AnError, late))
					r.deactivated()
				}
				_, parent := r.item("p")
				counted := api.Usage{"cost": 3}
				assert.Equal(t, counted, child.step("s").WorkItems[tkn].Usage)
				assert.Equal(t, counted, r.step("p").WorkItems[parent].Usage)
				assert.EqualValues(t, []any{3.0, 3.0}, r.feed("cost"))
			})
		}
	}
}

// TestLateResult tests that a terminal result arriving during backoff cancels the retry
func TestLateResult(t *testing.T) {
	for _, compensating := range []bool{false, true} {
		for _, succeeded := range []bool{true, false} {
			name := fmt.Sprintf("compensating %t succeeded %t", compensating, succeeded)
			t.Run(name, func(t *testing.T) {
				s := provider("s", "y")
				s.WorkConfig = &api.WorkConfig{
					MaxRetries:  1,
					InitBackoff: windowMS,
					MaxBackoff:  windowMS,
				}
				r := start(t, goals("s", "b"), nil, s, service("b"))
				fs, tkn := r.item("s")
				attempt := api.Attempt{Token: tkn}
				eng := r.environment.Engine
				if compensating {
					r.complete("s", api.Args{"y": 1})
					r.fail("b")
					assert.NoError(t, eng.NotCompleteCompensation(fs, attempt, "busy"))
				} else {
					r.complete("b", nil)
					assert.NoError(t, eng.RetryWork(fs, attempt, errors.New("busy"), nil))
				}
				work := r.step("s").WorkItems[tkn]
				assert.Equal(t, "busy", work.Error)
				assert.False(t, work.NextRetryAt.IsZero())

				switch {
				case compensating && succeeded:
					assert.NoError(t, eng.CompleteCompensation(fs, tkn))
				case compensating:
					assert.NoError(t, eng.FailCompensation(fs, tkn, "stop"))
				case succeeded:
					r.complete("s", api.Args{"y": 1})
				default:
					assert.NoError(t, eng.FailWork(fs, attempt, errors.New("stop"), nil))
				}
				r.restart()
				r.deactivated()
				work = r.step("s").WorkItems[tkn]
				assert.True(t, work.NextRetryAt.IsZero())
				if succeeded {
					assert.Empty(t, work.Error)
				} else {
					assert.Equal(t, "stop", work.Error)
				}
			})
		}
	}
}

// TestDuplicateUndo tests that a compensation attempt's retryable failure counts once
func TestDuplicateUndo(t *testing.T) {
	s := provider("s", "y")
	s.WorkConfig = &api.WorkConfig{
		MaxRetries:  1,
		InitBackoff: 1,
		MaxBackoff:  1,
	}
	r := start(t, goals("s", "bad"), nil, s, service("bad"))
	r.complete("s", api.Args{"y": 1})
	r.fail("bad")
	fs, tkn := r.item("s")
	r.check("s", api.WorkCompensating)

	first := api.Attempt{Token: tkn}
	assert.NoError(t, r.environment.Engine.NotCompleteCompensation(fs, first, "busy"))
	r.elapsed.Add(windowMS)
	assert.NoError(t, r.environment.Engine.Start())
	assert.Eventually(t, func() bool {
		return r.step("s").WorkItems[tkn].Status == api.WorkCompensating
	}, wait.DefaultTimeout, time.Millisecond)

	assert.NoError(t, r.environment.Engine.NotCompleteCompensation(fs, first, "busy"))
	r.undo("s")
	r.deactivated()
}

// TestExhaustedRetry tests that an item running out of retries fails its Step without starting
// another item
func TestExhaustedRetry(t *testing.T) {
	r := start(t, goals("s"), api.InitArgs{"a": {1, 2, 3}}, forEach(service("s", "out"), 1, "a"))
	first := r.activeItem("s")
	r.retryItem("s", first)
	r.elapsed.Add(windowMS)
	r.completeItem("s")
	assert.Equal(t, first, r.activeItem("s"))
	r.retryItem("s", first)

	assert.Equal(t, api.StepFailed, r.step("s").Status)
	assert.Len(t, r.events[api.WorkStartedEvent](api.EventTypeWorkStarted), 3)
	r.deactivated()
}
