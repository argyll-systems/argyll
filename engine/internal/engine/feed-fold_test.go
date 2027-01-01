package engine_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/internal/assert/wait"
	"github.com/argyll-systems/argyll/engine/internal/event"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

const (
	testCharge      = 5.0
	concurrentFolds = 8
)

func TestFeedFoldsOnCompletion(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newChargeStep("charge")
		assert.NoError(t, env.Engine.RegisterStep(charge))
		assert.NoError(t, env.Engine.RegisterFeed(newTestFeed()))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})

		fl := runChargeFlow(env, "flow-1", charge.ID)
		assert.Equal(t, api.FlowCompleted, fl.Status)
		assert.EqualValues(t, testCharge, feedTotal(t, env))

		runChargeFlow(env, "flow-2", charge.ID)
		assert.EqualValues(t, 2*testCharge, feedTotal(t, env))
	})
}

func TestFeedFoldsMemoizedResult(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newChargeStep("charge")
		charge.Handling = api.HandlingMemoized
		assert.NoError(t, env.Engine.RegisterStep(charge))
		assert.NoError(t, env.Engine.RegisterFeed(newTestFeed()))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})

		runChargeFlow(env, "flow-1", charge.ID)
		fl := runChargeFlow(env, "flow-2", charge.ID)
		assert.Equal(t, api.FlowCompleted, fl.Status)
		assert.Len(t, env.MockClient.GetInvocations(), 1)
		assert.EqualValues(t, 2*testCharge, feedTotal(t, env))
	})
}

func TestFeedFoldsEveryProvider(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newChargeStep("charge")
		assert.NoError(t, env.Engine.RegisterStep(charge))
		assert.NoError(t, env.Engine.RegisterFeed(newTestFeed()))

		// registered after the Feed, and contributes without changing it
		refund := newChargeStep("refund")
		assert.NoError(t, env.Engine.RegisterStep(refund))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})
		env.MockClient.SetResponse(refund.ID, api.Args{"amount": -1.0})

		runChargeFlow(env, "charge-flow", charge.ID)
		runChargeFlow(env, "refund-flow", refund.ID)
		assert.EqualValues(t, testCharge-1, feedTotal(t, env))
	})
}

func TestFeedFoldsEachAttribute(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newChargeStep("charge")
		refund := helpers.NewStepWithOutputs("refund", "refunded")
		assert.NoError(t, env.Engine.RegisterSteps(charge, refund))
		f := newTestFeed()
		f.Attributes = api.Slice[api.Name]{"amount", "refunded"}
		f.Fold.Source = "feed + (amount ?? 0) - (refunded ?? 0)"
		assert.NoError(t, env.Engine.RegisterFeed(f))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})
		env.MockClient.SetResponse(refund.ID, api.Args{"refunded": 2.0})

		runChargeFlow(env, "charge-flow", charge.ID)
		runChargeFlow(env, "refund-flow", refund.ID)
		assert.EqualValues(t, testCharge-2, feedTotal(t, env))
	})
}

func TestFeedFoldsOnlyItsSpace(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		sp := api.Space{
			ID:   "billing",
			Name: "Billing",
			QBE:  api.SpaceQuery{{"domain:billing"}},
		}
		assert.NoError(t, env.Engine.RegisterSpace(sp))
		charge := newChargeStep("charge")
		charge.Tags = api.Tags{"domain:billing"}
		other := newChargeStep("other")
		assert.NoError(t, env.Engine.RegisterSteps(charge, other))
		f := newTestFeed()
		f.SpaceID = "billing"
		assert.NoError(t, env.Engine.RegisterFeed(f))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})
		env.MockClient.SetResponse(other.ID, api.Args{"amount": 100.0})

		runChargeFlow(env, "charge-flow", charge.ID)
		runChargeFlow(env, "other-flow", other.ID)
		assert.EqualValues(t, testCharge, feedTotal(t, env))
	})
}

func TestFeedFoldIgnoresUnconsumedOutput(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newChargeStep("charge")
		charge.Attributes["tag"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}
		reader := helpers.NewStepWithOutputs("reader", "ran")
		reader.Attributes["tag"] = &api.AttributeSpec{
			Role: api.RoleRequired,
		}
		assert.NoError(t, env.Engine.RegisterSteps(charge, reader))
		assert.NoError(t, env.Engine.RegisterFeed(newTestFeed()))
		env.MockClient.SetResponse(charge.ID, api.Args{
			"amount": testCharge,
			"tag":    "t",
		})
		env.MockClient.SetResponse(reader.ID, api.Args{"ran": "yes"})

		// Nothing in this Flow reads amount, so the Flow drops it. The Feed must still fold what
		// the Step produced
		fl := runChargeFlow(env, "flow-unconsumed", reader.ID)
		assert.Equal(t, api.FlowCompleted, fl.Status)
		assert.NotContains(t, fl.GetAttributes(), api.Name("amount"))
		assert.EqualValues(t, testCharge, feedTotal(t, env))
	})
}

func TestFeedFoldsCompensatedStepAtDeactivation(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())
		charge := newCompensatedChargeStep("charge")
		assert.NoError(t, env.Engine.RegisterStep(charge))
		assert.NoError(t, env.Engine.RegisterFeed(newTestFeed()))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})

		env.WithConsumer(func(consumer *event.Consumer) {
			w := wait.On(t, consumer)
			err := env.Engine.StartFlow(api.CreateFlowRequest{
				ID:    "flow-comp",
				Goals: api.Goals{Steps: []api.StepID{charge.ID}},
			})
			assert.NoError(t, err)
			w.ForEvent(wait.FlowDeactivated("flow-comp"))
		})
		fl, err := env.Engine.GetFlowState("flow-comp")
		assert.NoError(t, err)
		assert.Equal(t, api.FlowCompleted, fl.Status)
		assert.EqualValues(t, testCharge, feedTotal(t, env))
	})
}

func TestFeedSkipsCompensatedWork(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())
		charge := newCompensatedChargeStep("charge")
		charge.Attributes["amount"].Compensated = true
		fail := helpers.NewSimpleStep("fail")
		fail.Attributes["amount"] = &api.AttributeSpec{
			Role: api.RoleRequired,
		}
		fail.Attributes["done"] = &api.AttributeSpec{
			Role: api.RoleOutput,
		}
		assert.NoError(t, env.Engine.RegisterSteps(charge, fail))
		assert.NoError(t, env.Engine.RegisterFeed(newTestFeed()))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})
		env.MockClient.SetError(fail.ID, errors.New("boom"))

		env.WithConsumer(func(consumer *event.Consumer) {
			w := wait.On(t, consumer)
			err := env.Engine.StartFlow(api.CreateFlowRequest{
				ID:    "flow-rollback",
				Goals: api.Goals{Steps: []api.StepID{fail.ID}},
			})
			assert.NoError(t, err)
			w.ForEvent(wait.FlowDeactivated("flow-rollback"))
		})
		fl, err := env.Engine.GetFlowState("flow-rollback")
		assert.NoError(t, err)
		assert.Equal(t, api.FlowFailed, fl.Status)
		work := fl.Executions[charge.ID].WorkItems[firstToken(&fl, charge.ID)]
		assert.Equal(t, api.WorkCompensated, work.Status)
		assert.EqualValues(t, 0, feedTotal(t, env))
	})
}

func TestFeedPartialFanOut(t *testing.T) {
	for _, handling := range []api.Handling{api.HandlingStandard, api.HandlingCompensated} {
		t.Run(string(handling), func(t *testing.T) {
			helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
				charge := newCompensatedChargeStep("charge")
				charge.HTTP.Invoke.Mode = api.ActionModeAsync
				charge.HTTP.Compensate.Mode = api.ActionModeAsync
				if handling == api.HandlingStandard {
					charge.Handling = handling
					charge.HTTP.Compensate = nil
				}
				charge.WorkConfig = &api.WorkConfig{Parallelism: 2}
				charge.Attributes["order"] = &api.AttributeSpec{
					Role: api.RoleRequired,
					Required: &api.RequiredConfig{
						Collect: api.InputCollectAll,
						ForEach: true,
					},
				}
				goal := helpers.NewSimpleStep("goal")
				goal.HTTP.Invoke.Mode = api.ActionModeAsync
				assert.NoError(t, env.Engine.RegisterSteps(charge, goal))
				f := newTestFeed()
				f.Fold.Source = "amount | map item: item.order"
				assert.NoError(t, env.Engine.RegisterFeed(f))
				id := api.FlowID("partial")
				assert.NoError(t, env.Engine.StartFlow(api.CreateFlowRequest{
					ID:    id,
					Goals: api.Goals{Steps: []api.StepID{charge.ID, goal.ID}},
					Init:  api.InitArgs{"order": {"one", "two"}},
				}))
				fl, err := env.Engine.GetFlowState(id)
				assert.NoError(t, err)
				tokens := map[any]api.Token{}
				for tkn, work := range fl.Executions[charge.ID].WorkItems {
					tokens[work.Inputs["order"]] = tkn
				}
				fs := api.FlowStep{
					FlowID: id,
					StepID: charge.ID,
				}
				goalStep := api.FlowStep{
					FlowID: id,
					StepID: goal.ID,
				}
				complete := func(order string) {
					attempt := api.Attempt{Token: tokens[order]}
					out := api.Args{"amount": testCharge}
					assert.NoError(t, env.Engine.CompleteWork(fs, attempt, out, nil))
				}
				failGoal := func() {
					attempt := api.Attempt{Token: firstToken(&fl, goal.ID)}
					assert.NoError(t, env.Engine.FailWork(goalStep, attempt, assert.AnError, nil))
				}

				complete("one")
				if handling == api.HandlingStandard {
					failGoal()
					complete("two")
				} else {
					complete("two")
					failGoal()
					assert.NoError(t, env.Engine.FailCompensation(fs, tokens["one"], "stuck"))
					assert.NoError(t, env.Engine.CompleteCompensation(fs, tokens["two"]))
				}
				fl, err = env.Engine.GetFlowState(id)
				assert.NoError(t, err)
				assert.False(t, fl.DeactivatedAt.IsZero())
				assert.Equal(t, []any{"one"}, feedTotal(t, env))
			})
		})
	}
}

func TestFeedIgnoresFailedStep(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newChargeStep("charge")
		assert.NoError(t, env.Engine.RegisterStep(charge))
		assert.NoError(t, env.Engine.RegisterFeed(newTestFeed()))
		env.MockClient.SetError(charge.ID, errors.New("boom"))

		fl := runChargeFlow(env, "flow-failed", charge.ID)
		assert.Equal(t, api.FlowFailed, fl.Status)
		assert.EqualValues(t, 0, feedTotal(t, env))
	})
}

func TestFeedFoldFailureKeepsValue(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newChargeStep("charge")
		assert.NoError(t, env.Engine.RegisterStep(charge))
		f := newTestFeed()
		f.Seed = `{"charges":["initial"]}`
		f.Fold.Source = `case { amount < 0: 1/0, {...feed, charges: ["positive"]} }`
		assert.NoError(t, env.Engine.RegisterFeed(f))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})

		runChargeFlow(env, "flow-good-fold", charge.ID)
		want := map[string]any{"charges": []any{"positive"}}
		assert.Equal(t, want, feedTotal(t, env))

		env.MockClient.SetResponse(charge.ID, api.Args{"amount": -testCharge})
		fl := runChargeFlow(env, "flow-bad-fold", charge.ID)
		assert.Equal(t, api.FlowCompleted, fl.Status)
		assert.Equal(t, want, feedTotal(t, env))
	})
}

func TestFeedNonFiniteResult(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		st := newChargeStep("charge")
		assert.NoError(t, env.Engine.RegisterStep(st))
		f := newTestFeed()
		f.Fold.Source = "0/0"
		assert.NoError(t, env.Engine.RegisterFeed(f))
		env.MockClient.SetResponse(st.ID, api.Args{"amount": testCharge})

		fl := runChargeFlow(env, "bad-result", st.ID)
		assert.Equal(t, api.FlowCompleted, fl.Status)
		key := events.FeedKey(f.ID, f.Version())
		state, seq, err := env.Engine.GetFeedStateSeq(key)
		assert.NoError(t, err)
		assert.EqualValues(t, 1, seq)
		assert.Empty(t, state.Version)
		assert.EqualValues(t, 0, feedTotal(t, env))
	})
}

func TestFeedFoldsMatchingOutputsTogether(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		st := helpers.NewStepWithOutputs("source", "a", "b")
		assert.NoError(t, env.Engine.RegisterStep(st))
		f := newTestFeed()
		f.Attributes = api.Slice[api.Name]{"b", "a"}
		f.Seed = `{"pair":"left:right","count":1}`
		f.Fold.Source = `{pair: a + ":" + b, count: 1}`
		assert.NoError(t, env.Engine.RegisterFeed(f))
		key := events.FeedKey(f.ID, f.Version())
		run := func(id api.FlowID, a string, wantSeq int64) api.FeedState {
			env.MockClient.SetResponse(st.ID, api.Args{
				"a": a,
				"b": "right",
			})
			runChargeFlow(env, id, st.ID)
			state, seq, err := env.Engine.GetFeedStateSeq(key)
			assert.NoError(t, err)
			assert.Equal(t, wantSeq, seq)
			return state
		}
		run("matches-seed", "left", 0)
		changed := run("changes-pair", "new", 1)
		assert.Equal(t, "new:right", changed.Value.(map[string]any)["pair"])
		assert.Equal(t, changed, run("matches-current", "new", 1))
	})
}

func TestFeedSnapshotGatesPredicate(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newChargeStep("charge")
		assert.NoError(t, env.Engine.RegisterStep(charge))
		assert.NoError(t, env.Engine.RegisterFeed(newTestFeed()))
		gate := helpers.NewStepWithPredicate("gate", "total < 5", "ran")
		gate.Attributes["total"] = &api.AttributeSpec{
			Role: api.RoleFeed,
			Feed: &api.FeedConfig{ID: "order-total"},
		}
		assert.NoError(t, env.Engine.RegisterStep(gate))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})
		env.MockClient.SetResponse(gate.ID, api.Args{"ran": "yes"})

		before := runChargeFlow(env, "gate-before", gate.ID)
		assert.Equal(t, api.FlowCompleted, before.Status)
		assert.EqualValues(t, 0, before.Plan.FeedValues["order-total"])
		assert.Equal(t, api.StepCompleted, before.Executions[gate.ID].Status)

		runChargeFlow(env, "charge-flow", charge.ID)

		after := runChargeFlow(env, "gate-after", gate.ID)
		assert.EqualValues(t, testCharge, after.Plan.FeedValues["order-total"])
		assert.Equal(t, api.StepSkipped, after.Executions[gate.ID].Status)

		// the first Flow's snapshot is unchanged by later folds
		again, err := env.Engine.GetFlowState("gate-before")
		assert.NoError(t, err)
		assert.EqualValues(t, 0, again.Plan.FeedValues["order-total"])
	})
}

func TestFeedMatchGatesStep(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newChargeStep("charge")
		assert.NoError(t, env.Engine.RegisterStep(charge))
		assert.NoError(t, env.Engine.RegisterFeed(newTestFeed()))
		gate := helpers.NewStepWithOutputs("gate", "ran")
		gate.Attributes["total"] = &api.AttributeSpec{
			Role:  api.RoleFeed,
			Feed:  &api.FeedConfig{ID: "order-total"},
			Match: helpers.ArgEx("value < 5"),
		}
		assert.NoError(t, env.Engine.RegisterStep(gate))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})
		env.MockClient.SetResponse(gate.ID, api.Args{"ran": "yes"})

		before := runChargeFlow(env, "match-before", gate.ID)
		assert.EqualValues(t, 0, before.Plan.FeedValues["order-total"])
		assert.Equal(t, api.StepCompleted, before.Executions[gate.ID].Status)

		runChargeFlow(env, "match-charge", charge.ID)

		after := runChargeFlow(env, "match-after", gate.ID)
		assert.EqualValues(t, testCharge, after.Plan.FeedValues["order-total"])
		ex := after.Executions[gate.ID]
		assert.True(t, policy.StepPrunedByRequiredMatch(ex.Status, ex.Error))
	})
}

func TestFeedMatchGatesHealth(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newChargeStep("charge")
		assert.NoError(t, env.Engine.RegisterStep(charge))
		assert.NoError(t, env.Engine.RegisterFeed(newTestFeed()))
		load := helpers.NewStepWithOutputs("load", "data")
		gate := helpers.NewStepWithOutputs("gate", "ran")
		gate.Attributes["data"] = &api.AttributeSpec{Role: api.RoleRequired}
		gate.Attributes["total"] = &api.AttributeSpec{
			Role:  api.RoleFeed,
			Feed:  &api.FeedConfig{ID: "order-total"},
			Match: helpers.ArgEx("value < 5"),
		}
		wrap := &api.Step{
			ID:   "wrap",
			Name: "Wrap",
			Type: api.StepTypeFlow,
			Flow: &api.FlowConfig{
				Goals: api.Goals{Steps: []api.StepID{gate.ID}},
			},
			Attributes: api.AttributeSpecs{
				"ran": {Role: api.RoleOutput},
			},
		}
		assert.NoError(t, env.Engine.RegisterSteps(load, gate, wrap))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})
		base := map[api.StepID]api.HealthState{
			load.ID: {Status: api.HealthUnhealthy, Error: "endpoint down"},
		}
		health := func() api.HealthState {
			cat, err := env.Engine.GetCatalogState()
			assert.NoError(t, err)
			return env.Engine.ResolveHealth(helpers.Matcher(), &cat, base)[wrap.ID]
		}

		assert.Equal(t, api.HealthUnhealthy, health().Status)

		runChargeFlow(env, "health-charge", charge.ID)

		assert.Equal(t, api.HealthHealthy, health().Status)
	})
}

func TestDispatchSavedFeedSnapshot(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		eng := env.Engine
		charge := newChargeStep("charge")
		assert.NoError(t, eng.RegisterStep(charge))
		assert.NoError(t, eng.RegisterFeed(newTestFeed()))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})

		remote := helpers.NewSimpleStep("remote")
		remote.Attributes["total"] = &api.AttributeSpec{
			Role:  api.RoleFeed,
			Feed:  &api.FeedConfig{ID: "order-total"},
			Match: helpers.ArgEx("value > 0"),
		}
		fallback := helpers.NewScriptStep("fallback", helpers.Lua("return {ok = true}"), "ok")
		wrap := newSubFlowStep("wrap", remote.ID)
		wrap.Flow.Goals.Else = &api.Goals{Steps: []api.StepID{fallback.ID}}
		assert.NoError(t, eng.RegisterSteps(remote, fallback, wrap))
		req := api.ExecutionPlanRequest{Goals: api.Goals{Steps: []api.StepID{wrap.ID}}}
		pl, err := eng.CreatePlan(req)
		if !assert.NoError(t, err) {
			return
		}

		runChargeFlow(env, "change-total", charge.ID)
		cat, err := eng.GetCatalogState()
		assert.NoError(t, err)
		assert.NoError(t, eng.RefreshStepHealth(&cat, map[api.StepID]api.HealthState{
			remote.ID: {Status: api.HealthUnhealthy, Error: "offline"},
		}))
		h, err := eng.GetStepHealth(wrap.ID)
		assert.NoError(t, err)
		assert.Equal(t, api.HealthUnhealthy, h.Status)

		assert.NoError(t, eng.StartPlan("saved", pl))
		saved, err := eng.GetFlowState("saved")
		assert.NoError(t, err)
		assert.Equal(t, api.FlowCompleted, saved.Status)

		assert.NoError(t, eng.StartFlow(api.CreateFlowRequest{
			ID:    "fresh",
			Goals: req.Goals,
		}))
		fresh, err := eng.GetFlowState("fresh")
		assert.NoError(t, err)
		childID := api.FlowID("fresh:wrap:" + string(firstToken(&fresh, wrap.ID)))
		child, err := eng.GetFlowState(childID)
		if assert.NoError(t, err) {
			assert.Equal(t, api.FlowActive, child.Status)
			assert.EqualValues(t, testCharge, child.Plan.FeedValues["order-total"])
			assert.Equal(t, api.StepActive, child.Executions[remote.ID].Status)
			for _, item := range child.Executions[remote.ID].WorkItems {
				assert.Equal(t, api.WorkPending, item.Status)
			}
		}
	})
}

func TestFeedChildFlowSnapshot(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newChargeStep("charge")
		assert.NoError(t, env.Engine.RegisterStep(charge))
		assert.NoError(t, env.Engine.RegisterFeed(newTestFeed()))
		reader := helpers.NewScriptStep(
			"child-reader", helpers.Lua("return {seen = total}"), "seen",
		)
		reader.Attributes["total"] = &api.AttributeSpec{
			Role: api.RoleFeed,
			Feed: &api.FeedConfig{ID: "order-total"},
		}
		sub := &api.Step{
			ID:   "sub",
			Name: "Sub",
			Type: api.StepTypeFlow,
			Flow: &api.FlowConfig{
				Goals: api.Goals{Steps: []api.StepID{reader.ID}},
			},
			Attributes: api.AttributeSpecs{
				"amount": {Role: api.RoleRequired},
			},
		}
		peek := helpers.NewStepWithOutputs("peek", "ran")
		peek.Attributes["total"] = &api.AttributeSpec{
			Role: api.RoleFeed,
			Feed: &api.FeedConfig{ID: "order-total"},
		}
		assert.NoError(t, env.Engine.RegisterSteps(reader, sub, peek))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})
		env.MockClient.SetResponse(peek.ID, api.Args{"ran": "yes"})

		fl := env.WaitForFlowStatus("parent-feed", func() {
			err := env.Engine.StartFlow(api.CreateFlowRequest{
				ID:    "parent-feed",
				Goals: api.Goals{Steps: []api.StepID{sub.ID, peek.ID}},
			})
			assert.NoError(t, err)
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)
		assert.EqualValues(t, 0, fl.Plan.FeedValues["order-total"])

		child, err := env.Engine.GetFlowState(
			api.FlowID("parent-feed:sub:" + string(firstToken(&fl, sub.ID))),
		)
		assert.NoError(t, err)
		assert.EqualValues(t, 0, child.Plan.FeedValues["order-total"])
	})
}

func TestFeedSurvivesRestart(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newChargeStep("charge")
		assert.NoError(t, env.Engine.RegisterStep(charge))
		assert.NoError(t, env.Engine.RegisterFeed(newTestFeed()))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})
		runChargeFlow(env, "before-restart", charge.ID)
		assert.NoError(t, env.Engine.Stop())

		eng, err := env.NewEngineInstance()
		assert.NoError(t, err)
		res, err := eng.GetFeed("order-total")
		assert.NoError(t, err)
		assert.EqualValues(t, testCharge, res.State.Value)
		assert.NoError(t, eng.Stop())
	})
}

func TestFeedConcurrentFolds(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newChargeStep("charge")
		assert.NoError(t, env.Engine.RegisterStep(charge))
		assert.NoError(t, env.Engine.RegisterFeed(newTestFeed()))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})

		ids := make([]api.FlowID, concurrentFolds)
		for i := range ids {
			ids[i] = api.FlowID(fmt.Sprintf("concurrent-%d", i))
		}
		var wg sync.WaitGroup
		for _, id := range ids {
			wg.Go(func() {
				err := env.Engine.StartFlow(api.CreateFlowRequest{
					ID:    id,
					Goals: api.Goals{Steps: []api.StepID{charge.ID}},
				})
				assert.NoError(t, err)
			})
		}
		wg.Wait()
		env.WaitForTerminalFlows(ids, wait.DefaultTimeout)
		assert.EqualValues(t, concurrentFolds*testCharge, feedTotal(t, env))
	})
}

func newChargeStep(id api.StepID) *api.Step {
	st := helpers.NewStepWithOutputs(id, "amount")
	return st
}

func newCompensatedChargeStep(id api.StepID) *api.Step {
	st := newCompensatingStep(id)
	st.Attributes["amount"] = &api.AttributeSpec{
		Role: api.RoleOutput,
	}
	return st
}

func feedTotal(t *testing.T, env *helpers.TestEngineEnv) any {
	t.Helper()
	res, err := env.Engine.GetFeed("order-total")
	assert.NoError(t, err)
	return res.State.Value
}

func runChargeFlow(env *helpers.TestEngineEnv, id api.FlowID, sid api.StepID) api.FlowState {
	return env.WaitForFlowStatus(id, func() {
		err := env.Engine.StartFlow(api.CreateFlowRequest{
			ID:    id,
			Goals: api.Goals{Steps: []api.StepID{sid}},
		})
		assert.NoError(env.T, err)
	})
}

func firstToken(fl *api.FlowState, sid api.StepID) api.Token {
	for tkn := range fl.Executions[sid].WorkItems {
		return tkn
	}
	return ""
}
