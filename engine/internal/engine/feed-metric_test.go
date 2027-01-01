package engine_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/internal/assert/wait"
	"github.com/argyll-systems/argyll/engine/internal/engine"
	"github.com/argyll-systems/argyll/engine/internal/event"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

func TestFeedFoldsMetric(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newMeasuredStep("charge", api.AttributeSpecs{
			"tries": metricSpec("work.attempts.total"),
		})
		assert.NoError(t, env.Engine.RegisterStep(charge))
		fold := helpers.ArgEx(`{
			...feed,
			[tries.step]: (feed?.[tries.step] ?? 0) + tries.value,
		}`)
		assert.NoError(t, env.Engine.RegisterFeed(newMetricFeed("tries", "{}", fold)))
		env.MockClient.SetResponse(charge.ID, api.Args{
			"amount": testCharge,
			"tries":  99,
		})

		runChargeFlow(env, "flow-1", charge.ID)
		runChargeFlow(env, "flow-2", charge.ID)
		assert.EqualValues(t, map[string]any{"charge": 2.0}, feedTotal(t, env))
	})
}

func TestUnusedFeed(t *testing.T) {
	now := time.Now()
	deps := engine.Dependencies{Clock: func() time.Time { return now }}
	helpers.WithTestEnvDeps(t, deps, func(env *helpers.TestEngineEnv) {
		charge := newCompensatedMeasuredStep("charge", api.AttributeSpecs{
			"ok": metricSpec("succeeded"),
		})
		goal := newConsumerStep("goal", "amount")
		goal.Attributes["amount"] = &api.AttributeSpec{
			Role:     api.RoleOptional,
			Match:    helpers.ArgEx("false"),
			Optional: &api.OptionalConfig{Deadline: api.Second},
		}
		assert.NoError(t, env.Engine.RegisterSteps(charge, goal))
		assert.NoError(t, env.Engine.RegisterFeed(newTestFeed()))
		metrics := newMetricFeed("ok", "0", helpers.ArgEx("case { ok.value: feed + 1, feed }"))
		metrics.ID = "successes"
		assert.NoError(t, env.Engine.RegisterFeed(metrics))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})
		id := api.FlowID("unused-charge")
		env.WaitFor(wait.FlowDeactivated(id), func() {
			assert.NoError(t, env.Engine.StartFlow(api.CreateFlowRequest{
				ID:    id,
				Goals: api.Goals{Steps: []api.StepID{goal.ID}},
			}))
		})
		fl, err := env.Engine.GetFlowState(id)
		assert.NoError(t, err)
		assert.Equal(t, api.FlowCompleted, fl.Status)
		work := fl.Executions[charge.ID].WorkItems[firstToken(&fl, charge.ID)]
		assert.Equal(t, api.WorkCompensated, work.Status)
		assert.EqualValues(t, 0, feedTotal(t, env))
		res, err := env.Engine.GetFeed(metrics.ID)
		assert.NoError(t, err)
		assert.EqualValues(t, 1, res.State.Value)
	})
}

func TestFeedFoldsMetricsByStep(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		latency := api.AttributeSpecs{
			"latency": metricSpec("elapsed"),
		}
		a := newMeasuredStep("charge-a", latency)
		b := newMeasuredStep("charge-b", latency)
		assert.NoError(t, env.Engine.RegisterSteps(a, b))
		fold := helpers.ArgEx(`{
			...feed,
			[latency.step]: {
				count: (feed?.[latency.step]?.count ?? 0) + 1,
				total: (feed?.[latency.step]?.total ?? 0) + latency.value,
			},
		}`)
		assert.NoError(t, env.Engine.RegisterFeed(newMetricFeed("latency", "{}", fold)))
		env.MockClient.SetResponse(a.ID, api.Args{"amount": testCharge})
		env.MockClient.SetResponse(b.ID, api.Args{"amount": testCharge})

		runChargeFlow(env, "flow-a1", a.ID)
		runChargeFlow(env, "flow-a2", a.ID)
		runChargeFlow(env, "flow-b", b.ID)
		res := feedTotal(t, env).(map[string]any)
		assert.EqualValues(t, 2, res["charge-a"].(map[string]any)["count"])
		assert.EqualValues(t, 1, res["charge-b"].(map[string]any)["count"])
	})
}

func TestFeedFoldsDurationMetric(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newMeasuredStep("charge", api.AttributeSpecs{
			"took": metricSpec("elapsed"),
		})
		assert.NoError(t, env.Engine.RegisterStep(charge))
		fold := helpers.ArgEx("{measured: took.value >= 0, step: took.step}")
		assert.NoError(t, env.Engine.RegisterFeed(newMetricFeed("took", "{}", fold)))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})

		runChargeFlow(env, "flow-1", charge.ID)
		assert.EqualValues(t, map[string]any{
			"measured": true,
			"step":     "charge",
		}, feedTotal(t, env))
	})
}

func TestFeedFoldsFailedMetric(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newMeasuredStep("charge", api.AttributeSpecs{
			"ok": metricSpec("succeeded"),
		})
		assert.NoError(t, env.Engine.RegisterStep(charge))
		fold := helpers.ArgEx("case { ok.value: feed, feed + 1 }")
		assert.NoError(t, env.Engine.RegisterFeed(newMetricFeed("ok", "0", fold)))

		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})
		runChargeFlow(env, "flow-ok", charge.ID)
		assert.EqualValues(t, 0, feedTotal(t, env))

		env.MockClient.SetError(charge.ID, errors.New("boom"))
		fl := runChargeFlow(env, "flow-failed", charge.ID)
		assert.Equal(t, api.FlowFailed, fl.Status)
		assert.EqualValues(t, 1, feedTotal(t, env))
	})
}

func TestMatchErrorFailsWithoutMetric(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		broken := newMeasuredStep("broken", api.AttributeSpecs{
			"ok": metricSpec("succeeded"),
			"value": {
				Role:  api.RoleRequired,
				Match: helpers.ArgEx("value.nonexistent.field == 1"),
			},
		})
		assert.NoError(t, env.Engine.RegisterStep(broken))
		fold := helpers.ArgEx("case { ok.value: feed, feed + 1 }")
		assert.NoError(t, env.Engine.RegisterFeed(newMetricFeed("ok", "0", fold)))

		fl := env.WaitForFlowStatus("flow-broken", func() {
			err := env.Engine.StartFlow(api.CreateFlowRequest{
				ID:    "flow-broken",
				Goals: api.Goals{Steps: []api.StepID{broken.ID}},
				Init:  api.InitArgs{"value": {map[string]any{}}},
			})
			assert.NoError(t, err)
		})
		assert.Equal(t, api.FlowFailed, fl.Status)
		ex := fl.Executions[broken.ID]
		assert.Equal(t, api.StepFailed, ex.Status)
		assert.Contains(t, ex.Error, "input value")
		assert.EqualValues(t, 0, feedTotal(t, env))
	})
}

func TestFeedFoldsCompensatedMetric(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())
		charge := newCompensatedMeasuredStep("charge", api.AttributeSpecs{
			"ok": metricSpec("succeeded"),
		})
		fail := helpers.NewTestStepWithArgs(helpers.StepArgs{Required: []api.Name{"amount"}})
		assert.NoError(t, env.Engine.RegisterSteps(charge, fail))
		fold := helpers.ArgEx("case { ok.value: feed + 1, feed }")
		assert.NoError(t, env.Engine.RegisterFeed(newMetricFeed("ok", "0", fold)))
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
		work := fl.Executions[charge.ID].WorkItems[firstToken(&fl, charge.ID)]
		assert.Equal(t, api.WorkCompensated, work.Status)
		assert.EqualValues(t, 1, feedTotal(t, env))
	})
}

func TestRegisterFeedAcceptsMetric(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		f := newMetricFeed("tries", "{}", helpers.ArgEx("feed"))
		assert.ErrorIs(t, env.Engine.RegisterFeed(f), api.ErrFeedAttributeUnknown)

		st := newMeasuredStep("charge", api.AttributeSpecs{
			"tries": metricSpec("work.attempts.total"),
		})
		assert.NoError(t, env.Engine.RegisterStep(st))
		assert.NoError(t, env.Engine.RegisterFeed(f))
	})
}

func TestFeedFoldsWholeMetrics(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newMeasuredStep("charge", api.AttributeSpecs{
			"work": metricSpec(`{
				ok: succeeded,
				work: work,
			}`),
		})
		assert.NoError(t, env.Engine.RegisterStep(charge))
		f := newMetricFeed("work", "{}", helpers.ArgEx("work.value"))
		assert.NoError(t, env.Engine.RegisterFeed(f))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})

		runChargeFlow(env, "flow-1", charge.ID)
		assert.EqualValues(t, map[string]any{
			"ok": true,
			"work": map[string]any{
				"items":  1.0,
				"failed": 0.0,
				"attempts": map[string]any{
					"total":   1.0,
					"average": 1.0,
					"min":     1.0,
					"max":     1.0,
				},
			},
		}, feedTotal(t, env))
	})
}

func TestAttemptsCountStarts(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		st := newMeasuredStep("charge", api.AttributeSpecs{
			"work": metricSpec("work"),
			"item": {
				Role: api.RoleRequired,
				Required: &api.RequiredConfig{
					ForEach: true,
					Collect: api.InputCollectAll,
				},
			},
		})
		st.HTTP.Invoke.Mode = api.ActionModeAsync
		st.WorkConfig = &api.WorkConfig{
			Parallelism: 2,
			MaxRetries:  3,
			InitBackoff: api.Minute,
			MaxBackoff:  api.Minute,
		}
		assert.NoError(t, env.Engine.RegisterStep(st))

		id := api.FlowID("attempts")
		assert.NoError(t, env.Engine.StartFlow(api.CreateFlowRequest{
			ID:    id,
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Init:  api.InitArgs{"item": {1, 2, 3, 4}},
		}))
		fl, err := env.Engine.GetFlowState(id)
		assert.NoError(t, err)
		var active []api.Token
		for tkn, work := range fl.Executions[st.ID].WorkItems {
			if work.Status == api.WorkActive {
				active = append(active, tkn)
			}
		}
		if !assert.Len(t, active, 2) {
			return
		}

		fs := api.FlowStep{
			FlowID: id,
			StepID: st.ID,
		}
		attempt := api.Attempt{Token: active[0]}
		assert.NoError(t, env.Engine.RetryWork(fs, attempt, errors.New("busy"), nil))
		attempt.Token = active[1]
		assert.NoError(t, env.Engine.FailWork(fs, attempt, errors.New("boom"), nil))

		fl, err = env.Engine.GetFlowState(id)
		assert.NoError(t, err)
		assert.Equal(t, api.StepFailed, fl.Executions[st.ID].Status)
		assert.Equal(t, map[string]any{
			"step": "charge",
			"value": map[string]any{
				"items":  4.0,
				"failed": 1.0,
				"attempts": map[string]any{
					"total":   3.0,
					"average": 1.0,
					"min":     1.0,
					"max":     1.0,
				},
			},
		}, fl.GetAttributes()["work"])
	})
}

func TestFeedOmitsFailedSelector(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newMeasuredStep("charge", api.AttributeSpecs{
			"bad": metricSpec("work.missing.field"),
		})
		assert.NoError(t, env.Engine.RegisterStep(charge))
		assert.NoError(t, env.Engine.RegisterFeed(newMetricFeed("bad", "0", helpers.ArgEx("1"))))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})

		fl := runChargeFlow(env, "flow-1", charge.ID)
		assert.Equal(t, api.FlowCompleted, fl.Status)
		assert.EqualValues(t, 0, feedTotal(t, env))
	})
}

func TestDownstreamConsumesMetric(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newMeasuredStep("charge", api.AttributeSpecs{
			"tries": metricSpec("work.attempts.total"),
		})
		audit := newConsumerStep("audit", "tries")
		assert.NoError(t, env.Engine.RegisterSteps(charge, audit))
		env.MockClient.SetResponse(charge.ID, api.Args{"amount": testCharge})
		env.MockClient.SetResponse(audit.ID, api.Args{"handled": true})

		fl := runChargeFlow(env, "flow-audit", audit.ID)
		assert.Equal(t, api.FlowCompleted, fl.Status)
		assert.Equal(t, map[string]any{
			"step":  "charge",
			"value": 1.0,
		}, fl.Executions[audit.ID].Inputs["tries"])
	})
}

func TestFailedStepMetricActivatesConsumer(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := newMeasuredStep("charge", api.AttributeSpecs{
			"ok": metricSpec("succeeded"),
		})
		recovery := newConsumerStep("recovery", "ok")
		assert.NoError(t, env.Engine.RegisterSteps(charge, recovery))
		env.MockClient.SetError(charge.ID, errors.New("boom"))
		env.MockClient.SetResponse(recovery.ID, api.Args{"handled": true})

		fl := runChargeFlow(env, "flow-recover", recovery.ID)
		assert.Equal(t, api.FlowCompleted, fl.Status)
		assert.Equal(t, api.StepFailed, fl.Executions[charge.ID].Status)
		assert.Equal(t, map[string]any{
			"step":  "charge",
			"value": false,
		}, fl.Executions[recovery.ID].Inputs["ok"])
	})
}

func TestSkippedStepMetricActivatesConsumer(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		charge := &api.Step{
			ID:        "charge",
			Name:      "Skipped Charge",
			Type:      api.StepTypeService,
			Predicate: helpers.ArgEx("false"),
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{Endpoint: "http://test:8080"},
			},
			Attributes: api.AttributeSpecs{
				"amount": {Role: api.RoleOutput},
				"skip":   metricSpec("skipped"),
			},
		}
		notice := newConsumerStep("notice", "skip")
		assert.NoError(t, env.Engine.RegisterSteps(charge, notice))
		fold := helpers.ArgEx("case { skip.value: feed + 1, feed }")
		assert.NoError(t, env.Engine.RegisterFeed(newMetricFeed("skip", "0", fold)))
		env.MockClient.SetResponse(notice.ID, api.Args{"handled": true})

		fl := runChargeFlow(env, "flow-skip", notice.ID)
		assert.Equal(t, api.FlowCompleted, fl.Status)
		assert.Equal(t, api.StepSkipped, fl.Executions[charge.ID].Status)
		assert.Equal(t, map[string]any{
			"step":  "charge",
			"value": true,
		}, fl.Executions[notice.ID].Inputs["skip"])
		assert.EqualValues(t, 1, feedTotal(t, env))
	})
}

func TestRegisterStepRejectsBadSelector(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		st := newMeasuredStep("charge", api.AttributeSpecs{
			"tries": metricSpec("work["),
		})
		assert.Error(t, env.Engine.RegisterStep(st))
	})
}

func metricSpec(src string) *api.AttributeSpec {
	return &api.AttributeSpec{
		Role:   api.RoleMetric,
		Metric: &api.MetricConfig{Selector: helpers.ArgEx(src)},
	}
}

// newMeasuredStep builds a Step that outputs amount alongside the given Metric Attributes
func newMeasuredStep(id api.StepID, metrics api.AttributeSpecs) *api.Step {
	return &api.Step{
		ID:   id,
		Name: "Measured Step",
		Type: api.StepTypeService,
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: "http://test:8080"},
		},
		Attributes: api.Apply(api.AttributeSpecs{
			"amount": {Role: api.RoleOutput},
		}, metrics),
	}
}

// newConsumerStep builds a Step that requires the given Attribute and outputs handled
func newConsumerStep(id api.StepID, input api.Name) *api.Step {
	return &api.Step{
		ID:   id,
		Name: "Consumer Step",
		Type: api.StepTypeService,
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: "http://test:8080"},
		},
		Attributes: api.AttributeSpecs{
			input:     {Role: api.RoleRequired},
			"handled": {Role: api.RoleOutput},
		},
	}
}

// newCompensatedMeasuredStep builds a compensated Step whose compensated amount output sits
// alongside the given Metric Attributes
func newCompensatedMeasuredStep(id api.StepID, metrics api.AttributeSpecs) *api.Step {
	return &api.Step{
		ID:       id,
		Name:     "Compensated Measured Step",
		Type:     api.StepTypeService,
		Handling: api.HandlingCompensated,
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: "http://test:8080/work"},
			Compensate: &api.HTTPAction{
				Endpoint: "http://test:8080/compensate",
			},
		},
		Attributes: api.Apply(api.AttributeSpecs{
			"amount": {
				Role:        api.RoleOutput,
				Compensated: true,
			},
		}, metrics),
	}
}

func newMetricFeed(name api.Name, seed string, fold *api.ScriptConfig) *api.Feed {
	return &api.Feed{
		ID:         "order-total",
		Name:       "Order Total",
		Seed:       seed,
		Fold:       fold,
		Attributes: api.Slice[api.Name]{name},
	}
}
