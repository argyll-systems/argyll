package tests

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

const orderRuns = 20

func TestOutputOrder(t *testing.T) {
	init := api.InitArgs{
		"a": {2, 1, 2},
		"b": {"x", "skip", "y"},
	}
	var want []any
	for _, a := range init["a"] {
		for _, b := range []any{"x", "y"} {
			want = append(want, map[string]any{
				"a":   a,
				"b":   b,
				"out": a,
			})
		}
	}

	for _, parallelism := range []int{1, 2, 10} {
		t.Run(strconv.Itoa(parallelism), func(t *testing.T) {
			for range orderRuns {
				s := forEach(provider("s", "out"), parallelism, "a", "b")
				s.Predicate = helpers.ArgEx("b != \"skip\"")
				r := prepare(t, s, requires(service("g"), "out"))
				err := r.environment.Engine.RegisterFeed(&api.Feed{
					ID:         "data",
					Name:       "data",
					Seed:       "[]",
					Fold:       helpers.ArgEx("out"),
					Attributes: api.Slice[api.Name]{"out"},
				})
				assert.NoError(t, err)
				r.begin(goals("g"), init)

				r.retryItem("s", r.activeItem("s"))
				r.elapsed.Add(windowMS)
				r.restart()
				for range want {
					r.completeItem("s")
				}

				assert.Equal(t, api.StepCompleted, r.step("s").Status)
				assert.Equal(t, api.Args{"out": want}, r.step("g").Inputs)
				r.complete("g", nil)
				assert.EqualValues(t, want, r.feed("data"))
			}
		})
	}
}

func (r *run) activeItem(sid api.StepID) api.Token {
	r.test.Helper()
	for tkn, work := range r.step(sid).WorkItems {
		if work.Status == api.WorkActive {
			return tkn
		}
	}
	r.test.Fatal("no active work item")
	return ""
}

// completeItem completes whichever Work Item is active, returning its input a as its output out
func (r *run) completeItem(sid api.StepID) {
	r.test.Helper()
	tkn := r.activeItem(sid)
	fs := api.FlowStep{
		FlowID: r.flowID,
		StepID: sid,
	}
	out := api.Args{"out": r.step(sid).WorkItems[tkn].Inputs["a"]}
	assert.NoError(r.test, r.environment.Engine.CompleteWork(fs, api.Attempt{Token: tkn}, out, nil))
}

func (r *run) retryItem(sid api.StepID, tkn api.Token) {
	r.test.Helper()
	fs := api.FlowStep{
		FlowID: r.flowID,
		StepID: sid,
	}
	att := api.Attempt{
		Token:  tkn,
		Number: r.step(sid).WorkItems[tkn].RetryCount,
	}
	assert.NoError(r.test, r.environment.Engine.RetryWork(fs, att, assert.AnError, nil))
}

func forEach(st *api.Step, parallelism int, names ...api.Name) *api.Step {
	for _, name := range names {
		st.Attributes[name] = &api.AttributeSpec{
			Role: api.RoleRequired,
			Required: &api.RequiredConfig{
				Collect: api.InputCollectAll,
				ForEach: true,
			},
		}
	}
	st.WorkConfig = &api.WorkConfig{
		Parallelism: parallelism,
		MaxRetries:  1,
		InitBackoff: 1,
		MaxBackoff:  1,
	}
	return st
}
