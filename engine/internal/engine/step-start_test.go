package engine_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/internal/assert/wait"
	"github.com/argyll-systems/argyll/engine/internal/engine"
	"github.com/argyll-systems/argyll/engine/internal/event"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/plan"
)

func TestOptionalDefaults(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		st := helpers.NewSimpleStep("default-step")
		st.Attributes = api.AttributeSpecs{
			"input": {
				Role: api.RoleRequired,
			},
			"optional": {
				Role:     api.RoleOptional,
				Optional: &api.OptionalConfig{Default: `"fallback"`},
			},
			"result": {
				Role: api.RoleOutput,
			},
		}

		assert.NoError(t, env.Engine.RegisterStep(st))
		env.MockClient.SetResponse(st.ID, api.Args{"result": "ok"})

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		id := api.FlowID("wf-defaults")
		env.WithConsumer(func(consumer *event.Consumer) {
			w := wait.On(t, consumer)
			err := env.Engine.StartPlan(id, pl.SetInit(api.InitArgs{
				"input": {"value"},
			}))
			assert.NoError(t, err)
			w.ForAll(
				wait.WorkSucceeded(api.FlowStep{
					FlowID: id,
					StepID: st.ID,
				}),
				wait.FlowTerminal(id),
			)
		})
		fl := env.WaitForTerminalFlow(id)
		assert.Equal(t, api.FlowCompleted, fl.Status)

		ex := fl.Executions[st.ID]
		assert.Equal(t, "value", ex.Inputs["input"])
		assert.Equal(t, "fallback", ex.Inputs["optional"])
	})
}

func TestCollectFirst(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		st := helpers.NewSimpleStep("collect-first")
		st.Attributes = api.AttributeSpecs{
			"input": {
				Role: api.RoleRequired,
			},
			"result": {
				Role: api.RoleOutput,
			},
		}

		assert.NoError(t, env.Engine.RegisterStep(st))
		env.MockClient.SetInvoke(st.ID,
			func(_ *api.Step, args api.Args, _ api.Metadata) (api.Args, error) {
				assert.Equal(t, "a", args["input"])
				return api.Args{"result": "ok"}, nil
			},
		)

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		id := api.FlowID("wf-collect-first")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartPlan(id, pl.SetInit(api.InitArgs{
				"input": {"a", "b"},
			}))
			assert.NoError(t, err)
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)
	})
}

func TestCollectLast(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		fixture := collectPlan("last", api.InputCollectLast)
		providerA := fixture.providerA
		providerB := fixture.providerB
		consumer := fixture.consumer
		pl := fixture.plan
		assert.NoError(t, env.Engine.RegisterStep(providerA))
		assert.NoError(t, env.Engine.RegisterStep(providerB))
		assert.NoError(t, env.Engine.RegisterStep(consumer))

		releaseA := make(chan struct{})
		releaseB := make(chan struct{})
		env.MockClient.SetInvoke(providerA.ID,
			func(*api.Step, api.Args, api.Metadata) (api.Args, error) {
				<-releaseA
				return api.Args{"data": "a"}, nil
			},
		)
		env.MockClient.SetInvoke(providerB.ID,
			func(*api.Step, api.Args, api.Metadata) (api.Args, error) {
				<-releaseB
				return api.Args{"data": "b"}, nil
			},
		)
		env.MockClient.SetInvoke(consumer.ID,
			func(_ *api.Step, args api.Args, _ api.Metadata) (api.Args, error) {
				assert.Equal(t, "b", args["data"])
				return api.Args{"result": "ok"}, nil
			},
		)

		id := api.FlowID("wf-collect-last")
		waitForWorkStarted(env, id, []api.StepID{providerA.ID, providerB.ID}, func() {
			assert.NoError(t, env.Engine.StartPlan(id, pl))
		})
		assert.True(t, env.MockClient.WaitForInvocation(providerA.ID, invocationWait))
		assert.True(t, env.MockClient.WaitForInvocation(providerB.ID, invocationWait))

		close(releaseA)
		assert.False(t, env.MockClient.WaitForInvocation(consumer.ID, noInvocationWait))

		close(releaseB)
		fl := env.WaitForTerminalFlow(id)
		assert.Equal(t, api.FlowCompleted, fl.Status)
	})
}

func TestCollectLists(t *testing.T) {
	tests := []struct {
		name    string
		collect api.InputCollect
	}{
		{name: "some", collect: api.InputCollectSome},
		{name: "any", collect: api.InputCollectAny},
		{name: "all", collect: api.InputCollectAll},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
				assert.NoError(t, env.Engine.Start())

				fixture := collectPlan(tt.name, tt.collect)
				providerA := fixture.providerA
				providerB := fixture.providerB
				consumer := fixture.consumer
				pl := fixture.plan
				assert.NoError(t, env.Engine.RegisterStep(providerA))
				assert.NoError(t, env.Engine.RegisterStep(providerB))
				assert.NoError(t, env.Engine.RegisterStep(consumer))

				env.MockClient.SetResponse(providerA.ID, api.Args{"data": "a"})
				env.MockClient.SetResponse(providerB.ID, api.Args{"data": "b"})
				env.MockClient.SetInvoke(consumer.ID, func(
					_ *api.Step, args api.Args, _ api.Metadata,
				) (api.Args, error) {
					assert.ElementsMatch(t, []any{"a", "b"}, args["data"])
					return api.Args{"result": "ok"}, nil
				})

				id := api.FlowID("wf-collect-" + tt.name)
				fl := env.WaitForFlowStatus(id, func() {
					err := env.Engine.StartPlan(id, pl)
					assert.NoError(t, err)
				})
				assert.Equal(t, api.FlowCompleted, fl.Status)
			})
		})
	}
}

func TestOptionalAnyEmpty(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		provider := collectProvider("provider-any")
		consumer := &api.Step{
			ID:   "consumer-any",
			Name: "Consumer",
			Type: api.StepTypeService,
			Attributes: api.AttributeSpecs{
				"data": {
					Role: api.RoleOptional,
					Optional: &api.OptionalConfig{
						Collect:  api.InputCollectAny,
						Default:  `"fallback"`,
						Deadline: optionalLongWindowMS,
					},
				},
				"result": {Role: api.RoleOutput},
			},
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{Endpoint: "http://example.com"},
			},
		}
		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{consumer.ID}},
			Steps: api.Steps{
				provider.ID: provider,
				consumer.ID: consumer,
			},
			Attributes: api.AttributeGraph{
				"data": {
					Providers: []api.StepID{provider.ID},
					Consumers: []api.StepID{consumer.ID},
				},
				"result": {
					Providers: []api.StepID{consumer.ID},
					Consumers: []api.StepID{},
				},
			},
		}

		assert.NoError(t, env.Engine.RegisterStep(provider))
		assert.NoError(t, env.Engine.RegisterStep(consumer))
		env.MockClient.SetResponse(provider.ID, api.Args{})
		env.MockClient.SetInvoke(consumer.ID,
			func(_ *api.Step, args api.Args, _ api.Metadata) (api.Args, error) {
				assert.Equal(t, []any{}, args["data"])
				return api.Args{"result": "ok"}, nil
			},
		)

		id := api.FlowID("wf-collect-any")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartPlan(id, pl)
			assert.NoError(t, err)
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)
	})
}

func TestCollectAnyProviderNoValue(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		provider := helpers.NewStepWithOutputs("provider-any-empty", "data")
		consumer := &api.Step{
			ID:   "consumer-any-empty",
			Name: "Consumer",
			Type: api.StepTypeService,
			Attributes: api.AttributeSpecs{
				"data": {
					Role: api.RoleRequired,
					Required: &api.RequiredConfig{
						Collect: api.InputCollectAny,
					},
				},
				"result": {Role: api.RoleOutput},
			},
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{Endpoint: "http://example.com"},
			},
		}
		assert.NoError(t, env.Engine.RegisterStep(provider))
		assert.NoError(t, env.Engine.RegisterStep(consumer))
		env.MockClient.SetResponse(provider.ID, api.Args{})
		env.MockClient.SetResponse(consumer.ID, api.Args{"result": "ok"})

		cat, err := env.Engine.GetCatalogState()
		assert.NoError(t, err)
		pl, err := plan.Create(&plan.Request{
			Match:    env.Engine.Matcher,
			Children: env.Engine.Children,
			Steps:    cat.Steps,
			Goals:    api.Goals{Steps: []api.StepID{consumer.ID}},
			Init:     api.InitArgs{},
		})
		assert.NoError(t, err)

		id := api.FlowID("wf-collect-any-empty")
		fl := env.WaitForFlowStatus(id, func() {
			assert.NoError(t, env.Engine.StartPlan(id, pl))
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)
		assert.Equal(t, api.StepCompleted, fl.Executions[provider.ID].Status)
		assert.Equal(t, api.StepCompleted, fl.Executions[consumer.ID].Status)
		assert.Equal(t, []any{}, fl.Executions[consumer.ID].Inputs["data"])
	})
}

func TestCollectAnyNoProvider(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		st := &api.Step{
			ID:   "consumer-any-no-provider",
			Name: "Consumer",
			Type: api.StepTypeService,
			Attributes: api.AttributeSpecs{
				"data": {
					Role: api.RoleRequired,
					Required: &api.RequiredConfig{
						Collect: api.InputCollectAny,
					},
				},
				"result": {Role: api.RoleOutput},
			},
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{Endpoint: "http://example.com"},
			},
		}
		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		assert.NoError(t, env.Engine.RegisterStep(st))
		env.MockClient.SetInvoke(st.ID,
			func(_ *api.Step, args api.Args, _ api.Metadata) (api.Args, error) {
				assert.Equal(t, []any{}, args["data"])
				return api.Args{"result": "ok"}, nil
			},
		)

		id := api.FlowID("wf-collect-any-no-provider")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartPlan(id, pl)
			assert.NoError(t, err)
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)
	})
}

func TestCollectAnyInit(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		st := &api.Step{
			ID:   "consumer-any-init-no-provider",
			Name: "Consumer",
			Type: api.StepTypeService,
			Attributes: api.AttributeSpecs{
				"data": {
					Role: api.RoleRequired,
					Required: &api.RequiredConfig{
						Collect: api.InputCollectAny,
					},
				},
				"result": {Role: api.RoleOutput},
			},
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{Endpoint: "http://example.com"},
			},
		}
		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		assert.NoError(t, env.Engine.RegisterStep(st))
		env.MockClient.SetInvoke(st.ID,
			func(_ *api.Step, args api.Args, _ api.Metadata) (api.Args, error) {
				assert.Equal(t, []any{"ready"}, args["data"])
				return api.Args{"result": "ok"}, nil
			},
		)

		id := api.FlowID("wf-collect-any-init-no-provider")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartPlan(id, pl.SetInit(api.InitArgs{
				"data": {"ready"},
			}))
			assert.NoError(t, err)
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)
	})
}

func TestEmptyInit(t *testing.T) {
	tests := []struct {
		collect api.InputCollect
		status  api.FlowStatus
	}{
		{collect: api.InputCollectAny, status: api.FlowCompleted},
		{collect: api.InputCollectAll, status: api.FlowCompleted},
		{collect: api.InputCollectFirst, status: api.FlowFailed},
		{collect: api.InputCollectLast, status: api.FlowFailed},
		{collect: api.InputCollectSome, status: api.FlowFailed},
	}

	for _, tt := range tests {
		name := string(tt.collect)
		t.Run(name, func(t *testing.T) {
			helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
				assert.NoError(t, env.Engine.Start())

				st := &api.Step{
					ID:   api.StepID("consumer-empty-init-" + name),
					Name: "Consumer",
					Type: api.StepTypeService,
					Attributes: api.AttributeSpecs{
						"data": {
							Role: api.RoleRequired,
							Required: &api.RequiredConfig{
								Collect: tt.collect,
							},
						},
						"result": {Role: api.RoleOutput},
					},
					HTTP: &api.HTTPConfig{
						Invoke: api.HTTPAction{Endpoint: "http://example.com"},
					},
				}
				pl := &api.ExecutionPlan{
					Goals: api.Goals{Steps: []api.StepID{st.ID}},
					Steps: api.Steps{st.ID: st},
					Attributes: api.AttributeGraph{
						"data": {Consumers: []api.StepID{st.ID}},
					},
				}

				assert.NoError(t, env.Engine.RegisterStep(st))
				env.MockClient.SetInvoke(st.ID, func(
					_ *api.Step, args api.Args, _ api.Metadata,
				) (api.Args, error) {
					assert.Equal(t, []any{}, args["data"])
					return api.Args{"result": "ok"}, nil
				})

				id := api.FlowID("wf-empty-init-" + name)
				fl := env.WaitForFlowStatus(id, func() {
					err := env.Engine.StartPlan(id, pl.SetInit(api.InitArgs{
						"data": {},
					}))
					assert.NoError(t, err)
				})
				assert.Equal(t, tt.status, fl.Status)
			})
		})
	}
}

func TestInitFrozen(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		provider := helpers.NewStepWithOutputs("frozen-provider", "data")
		consumer := helpers.NewSimpleStep("frozen-consumer")
		consumer.Attributes = api.AttributeSpecs{
			"data": {
				Role: api.RoleRequired,
				Required: &api.RequiredConfig{
					Collect: api.InputCollectAll,
				},
			},
		}
		assert.NoError(t, env.Engine.RegisterSteps(provider, consumer))
		env.MockClient.SetResponse(provider.ID, api.Args{"data": "provided"})
		env.MockClient.SetInvoke(consumer.ID,
			func(_ *api.Step, args api.Args, _ api.Metadata) (api.Args, error) {
				assert.Equal(t, []any{"init"}, args["data"])
				return api.Args{}, nil
			},
		)

		id := api.FlowID("wf-init-frozen")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartFlow(api.CreateFlowRequest{
				ID: id,
				Goals: api.Goals{
					Steps: []api.StepID{provider.ID, consumer.ID},
				},
				Init: api.InitArgs{"data": {"init"}},
			})
			assert.NoError(t, err)
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)
		assert.Len(t, fl.Attributes["data"], 1)
		assert.NotContains(t, fl.Executions[provider.ID].Outputs, "data")
	})
}

func TestConstObject(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		st := helpers.NewSimpleStep("const-object")
		st.Attributes = api.AttributeSpecs{
			"config": {
				Role:  api.RoleConst,
				Const: &api.ConstConfig{Value: `{"name":"cfg","count":2}`},
			},
			"result": {
				Role: api.RoleOutput,
			},
		}

		assert.NoError(t, env.Engine.RegisterStep(st))
		env.MockClient.SetResponse(st.ID, api.Args{"result": "ok"})

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		id := api.FlowID("wf-const-object")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartPlan(id, pl)
			assert.NoError(t, err)
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)

		ex := fl.Executions[st.ID]
		cfg, ok := ex.Inputs["config"].(map[string]any)
		assert.True(t, ok)
		assert.Equal(t, map[string]any{"name": "cfg", "count": float64(2)}, cfg)
	})
}

func TestConstNullDefault(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		st := helpers.NewSimpleStep("const-invalid")
		st.Attributes = api.AttributeSpecs{
			"config": {
				Role:  api.RoleConst,
				Const: &api.ConstConfig{Value: "null"},
			},
			"result": {
				Role: api.RoleOutput,
			},
		}

		assert.NoError(t, env.Engine.RegisterStep(st))
		env.MockClient.SetInvoke(st.ID,
			func(_ *api.Step, args api.Args, _ api.Metadata) (api.Args, error) {
				assert.Nil(t, args["config"])
				return api.Args{"result": "ok"}, nil
			},
		)

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		id := api.FlowID("wf-const-null-default")
		fl := env.WaitForFlowStatus(id, func() {
			assert.NoError(t, env.Engine.StartPlan(id, pl))
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)
	})
}

func TestOptionalNullDefault(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		st := helpers.NewSimpleStep("optional-invalid")
		st.Attributes = api.AttributeSpecs{
			"opt": {
				Role: api.RoleOptional,
				Optional: &api.OptionalConfig{
					Default: "null",
				},
			},
			"result": {
				Role: api.RoleOutput,
			},
		}

		assert.NoError(t, env.Engine.RegisterStep(st))
		env.MockClient.SetInvoke(st.ID,
			func(_ *api.Step, args api.Args, _ api.Metadata) (api.Args, error) {
				assert.Nil(t, args["opt"])
				return api.Args{"result": "ok"}, nil
			},
		)

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		id := api.FlowID("wf-optional-null-default")
		fl := env.WaitForFlowStatus(id, func() {
			assert.NoError(t, env.Engine.StartPlan(id, pl))
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)
	})
}

func TestInputMapping(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		st := helpers.NewSimpleStep("mapped-input-step")
		st.Attributes = api.AttributeSpecs{
			"input": {
				Role: api.RoleRequired,
				Required: &api.RequiredConfig{
					Mapping: &api.MappingConfig{
						Selector: &api.ScriptConfig{
							Language: api.ScriptLangArgyll,
							Source:   "input.foo",
						},
					},
				},
			},
			"result": {
				Role: api.RoleOutput,
			},
		}

		assert.NoError(t, env.Engine.RegisterStep(st))
		env.MockClient.SetResponse(st.ID, api.Args{"result": "ok"})

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		id := api.FlowID("wf-input-mapping")
		fl := env.WaitForFlowStatus(id, func() {
			args := api.InitArgs{"input": {map[string]any{"foo": "value"}}}
			assert.NoError(t, env.Engine.StartPlan(id, pl.SetInit(args)))
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)

		ex := fl.Executions[st.ID]
		assert.Equal(t, "value", ex.Inputs["input"])
	})
}
func TestInputRename(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		st := helpers.NewSimpleStep("rename-input")
		st.Attributes = api.AttributeSpecs{
			"user_email": {
				Role: api.RoleRequired,
				Required: &api.RequiredConfig{
					Mapping: &api.MappingConfig{Name: "email"},
				},
			},
			"result": {
				Role: api.RoleOutput,
			},
		}

		assert.NoError(t, env.Engine.RegisterStep(st))
		env.MockClient.SetResponse(st.ID, api.Args{"result": "ok"})

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		id := api.FlowID("wf-input-rename")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartPlan(id, pl.SetInit(api.InitArgs{
				"user_email": {"test@example.com"},
			}))
			assert.NoError(t, err)
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)
	})
}

func TestPredicateFailure(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		st := helpers.NewStepWithPredicate("predicate", "1/0 > 0", "result")
		st.Attributes["tier"] = &api.AttributeSpec{
			Role:  api.RoleConst,
			Const: &api.ConstConfig{Value: `"gold"`},
		}
		assert.NoError(t, env.Engine.RegisterStep(st))
		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		assert.NoError(t, env.Engine.StartPlan("predicate", pl))
		fl, err := env.Engine.GetFlowState("predicate")
		assert.NoError(t, err)
		assert.Equal(t, api.FlowFailed, fl.Status)
		ex := fl.Executions[st.ID]
		assert.Equal(t, api.StepFailed, ex.Status)
		assert.Contains(t, ex.Error, engine.ErrPredicateEvalFailed.Error())
		assert.Equal(t, api.InputSources{"tier": {Type: api.InputSourceConst}}, ex.Sources)
		assert.Empty(t, env.MockClient.GetInvocations())
	})
}

func TestRequiredMatchError(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
			st := helpers.NewStepWithOutputs("match-error", "result")
			st.Attributes["value"] = &api.AttributeSpec{
				Role:  api.RoleRequired,
				Match: helpers.ArgEx("value.nonexistent.field == 1"),
			}
			other := helpers.NewStepWithOutputs("fallback", "other")
			pl := &api.ExecutionPlan{
				Goals: api.Goals{Steps: []api.StepID{st.ID}},
				Steps: api.Steps{st.ID: st},
			}
			if fallback {
				pl.Goals.Else = &api.Goals{Steps: []api.StepID{other.ID}}
				pl.Steps[other.ID] = other
				env.MockClient.SetResponse(other.ID, api.Args{"other": "ok"})
			}
			args := api.InitArgs{"value": {map[string]any{}}}
			assert.NoError(t, env.Engine.StartPlan("match-error", pl.SetInit(args)))
			fl, err := env.Engine.GetFlowState("match-error")
			assert.NoError(t, err)
			assert.Equal(t, api.StepFailed, fl.Executions[st.ID].Status)
			assert.NotEmpty(t, fl.Executions[st.ID].Error)
			if fallback {
				fl = env.WaitForTerminalFlow(fl.ID)
				assert.Equal(t, api.FlowCompleted, fl.Status)
				return
			}
			assert.Equal(t, api.FlowFailed, fl.Status)
			assert.False(t, fl.DeactivatedAt.IsZero())
		})
	}
}

func TestArgExNullMatch(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		st := helpers.NewStepWithPredicate("argex-null", "flag == null", "result")
		st.Attributes["flag"] = &api.AttributeSpec{
			Role: api.RoleOptional,
		}

		assert.NoError(t, env.Engine.RegisterStep(st))
		env.MockClient.SetResponse(st.ID, api.Args{"result": "ok"})

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		fl := env.WaitForFlowStatus("wf-argex-null", func() {
			err := env.Engine.StartPlan("wf-argex-null", pl.SetInit(api.InitArgs{
				"flag": {nil},
			}))
			assert.NoError(t, err)
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)
		assert.Equal(t, api.StepCompleted, fl.Executions[st.ID].Status)

		assert.True(t, env.MockClient.WasInvoked(st.ID))
	})
}

func TestMatchRoutes(t *testing.T) {
	tests := []struct {
		name           string
		route          string
		init           api.InitArgs
		wantEmail      bool
		wantCustomer   bool
		wantPostal     bool
		wantFlowStatus api.FlowStatus
	}{
		{
			name:  "email",
			route: "email",
			init: api.InitArgs{
				"email_address": {"user@example.com"},
			},
			wantEmail:      true,
			wantFlowStatus: api.FlowCompleted,
		},
		{
			name:  "postal",
			route: "postal",
			init: api.InitArgs{
				"customer_id": {"cust-1"},
			},
			wantCustomer:   true,
			wantPostal:     true,
			wantFlowStatus: api.FlowCompleted,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
				assert.NoError(t, env.Engine.Start())

				steps := routingSteps()
				route := steps.route
				customer := steps.customer
				email := steps.email
				postal := steps.postal
				for _, st := range []*api.Step{route, customer, email, postal} {
					assert.NoError(t, env.Engine.RegisterStep(st))
				}
				env.MockClient.SetResponse(route.ID, api.Args{"notification_type": tt.route})
				env.MockClient.SetResponse(customer.ID,
					api.Args{"customer": map[string]any{"id": "cust-1"}},
				)
				env.MockClient.SetResponse(email.ID, api.Args{"email_result": "sent"})
				env.MockClient.SetResponse(postal.ID, api.Args{"postal_result": "sent"})

				cat := api.CatalogState{
					Steps: api.Steps{
						route.ID:    route,
						customer.ID: customer,
						email.ID:    email,
						postal.ID:   postal,
					},
					Attributes: api.AttributeGraph{}.
						AddStep(route).
						AddStep(customer).
						AddStep(email).
						AddStep(postal),
				}
				pl, err := plan.Create(&plan.Request{
					Match:    env.Engine.Matcher,
					Children: env.Engine.Children,
					Steps:    cat.Steps,
					Goals: api.Goals{
						Steps: []api.StepID{email.ID, postal.ID},
					},
					Init: tt.init,
				})
				assert.NoError(t, err)

				id := api.FlowID("wf-match-" + tt.name)
				fl := env.WaitForFlowStatus(id, func() {
					err := env.Engine.StartPlan(id, pl.SetInit(tt.init))
					assert.NoError(t, err)
				})
				assert.Equal(t, tt.wantFlowStatus, fl.Status)
				assert.Equal(t, tt.wantEmail, env.MockClient.WasInvoked(email.ID))
				assert.Equal(t, tt.wantCustomer, env.MockClient.WasInvoked(customer.ID))
				assert.Equal(t, tt.wantPostal, env.MockClient.WasInvoked(postal.ID))
			})
		})
	}
}

func TestMatchFilters(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		fixture := collectPlan("match-any", api.InputCollectAny)
		providerA := fixture.providerA
		providerB := fixture.providerB
		consumer := fixture.consumer
		pl := fixture.plan
		consumer.Attributes["data"].Match = helpers.ArgEx(`value == "a"`)

		assert.NoError(t, env.Engine.RegisterStep(providerA))
		assert.NoError(t, env.Engine.RegisterStep(providerB))
		assert.NoError(t, env.Engine.RegisterStep(consumer))

		env.MockClient.SetResponse(providerA.ID, api.Args{"data": "a"})
		env.MockClient.SetResponse(providerB.ID, api.Args{"data": "b"})
		env.MockClient.SetInvoke(consumer.ID,
			func(_ *api.Step, args api.Args, _ api.Metadata) (api.Args, error) {
				assert.Equal(t, []any{"a"}, args["data"])
				return api.Args{"result": "ok"}, nil
			},
		)

		id := api.FlowID("wf-match-any")
		fl := env.WaitForFlowStatus(id, func() {
			assert.NoError(t, env.Engine.StartPlan(id, pl))
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)
	})
}

func TestMatchFiltersForEachItems(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		fixture := collectPlan("match-foreach", api.InputCollectAny)
		providerA := fixture.providerA
		providerB := fixture.providerB
		consumer := fixture.consumer
		pl := fixture.plan
		consumer.Attributes["data"].Required.ForEach = true
		consumer.Attributes["data"].Match = helpers.ArgEx(`value > 0`)

		assert.NoError(t, env.Engine.RegisterStep(providerA))
		assert.NoError(t, env.Engine.RegisterStep(providerB))
		assert.NoError(t, env.Engine.RegisterStep(consumer))

		env.MockClient.SetResponse(providerA.ID, api.Args{"data": 1})
		env.MockClient.SetResponse(providerB.ID, api.Args{"data": -1})
		env.MockClient.SetResponse(consumer.ID, api.Args{"result": "ok"})

		id := api.FlowID("match-foreach")
		fl := env.WaitForFlowStatus(id, func() {
			assert.NoError(t, env.Engine.StartPlan(id, pl))
		})

		ex := fl.Executions[consumer.ID]
		assert.Equal(t, api.StepCompleted, ex.Status)
		assert.Len(t, ex.WorkItems, 1)
		items := make([]any, 0, len(ex.WorkItems))
		for _, work := range ex.WorkItems {
			items = append(items, work.Inputs["data"])
		}
		assert.ElementsMatch(t, []any{1}, items)
	})
}

func TestMatchFirstPending(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		fixture := collectPlan("match-first", api.InputCollectFirst)
		providerA := fixture.providerA
		providerB := fixture.providerB
		consumer := fixture.consumer
		pl := fixture.plan
		consumer.Attributes["data"].Match = helpers.ArgEx(`value == "a"`)

		assert.NoError(t, env.Engine.RegisterStep(providerA))
		assert.NoError(t, env.Engine.RegisterStep(providerB))
		assert.NoError(t, env.Engine.RegisterStep(consumer))

		env.MockClient.SetResponse(providerA.ID, api.Args{"data": "b"})
		env.MockClient.SetResponse(providerB.ID, api.Args{"data": "a"})
		env.MockClient.SetInvoke(consumer.ID,
			func(_ *api.Step, args api.Args, _ api.Metadata) (api.Args, error) {
				assert.Equal(t, "a", args["data"])
				return api.Args{"result": "ok"}, nil
			},
		)

		id := api.FlowID("wf-match-first")
		fl := env.WaitForFlowStatus(id, func() {
			assert.NoError(t, env.Engine.StartPlan(id, pl))
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)
	})
}

func TestMatchAllPrunes(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		fixture := collectPlan("match-all", api.InputCollectAll)
		providerA := fixture.providerA
		providerB := fixture.providerB
		consumer := fixture.consumer
		pl := fixture.plan
		consumer.Attributes["data"].Match = helpers.ArgEx(`value == "a"`)

		assert.NoError(t, env.Engine.RegisterStep(providerA))
		assert.NoError(t, env.Engine.RegisterStep(providerB))
		assert.NoError(t, env.Engine.RegisterStep(consumer))

		env.MockClient.SetResponse(providerA.ID, api.Args{"data": "a"})
		env.MockClient.SetResponse(providerB.ID, api.Args{"data": "b"})
		env.MockClient.SetResponse(consumer.ID, api.Args{"result": "ok"})

		id := api.FlowID("wf-match-all")
		err := env.Engine.StartPlan(id, pl)
		assert.NoError(t, err)
		fl := env.WaitForTerminalFlow(id)
		assert.False(t, env.MockClient.WasInvoked(consumer.ID))
		assert.Equal(t, api.FlowFailed, fl.Status)
		assert.Equal(t, api.StepSkipped, fl.Executions[consumer.ID].Status)
		assert.Equal(t, []api.Name{"data"}, fl.Executions[consumer.ID].Unsatisfied)
	})
}

func TestOptionalMatchAllFallsBack(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		fixture := collectPlan("opt-match-all", api.InputCollectAll)
		providerA := fixture.providerA
		providerB := fixture.providerB
		consumer := fixture.consumer
		pl := fixture.plan
		consumer.Attributes["data"] = &api.AttributeSpec{
			Role: api.RoleOptional,
			Optional: &api.OptionalConfig{
				Collect: api.InputCollectAll,
				Default: `"fallback"`,
			},
			Match: helpers.ArgEx(`value == "a"`),
		}

		assert.NoError(t, env.Engine.RegisterStep(providerA))
		assert.NoError(t, env.Engine.RegisterStep(providerB))
		assert.NoError(t, env.Engine.RegisterStep(consumer))

		env.MockClient.SetResponse(providerA.ID, api.Args{"data": "a"})
		env.MockClient.SetResponse(providerB.ID, api.Args{"data": "b"})
		env.MockClient.SetResponse(consumer.ID, api.Args{"result": "ok"})

		id := api.FlowID("wf-opt-match-all")
		err := env.Engine.StartPlan(id, pl)
		assert.NoError(t, err)
		fl := env.WaitForTerminalFlow(id)
		assert.True(t, env.MockClient.WasInvoked(consumer.ID))
		assert.Equal(t, api.FlowCompleted, fl.Status)
		ex := fl.Executions[consumer.ID]
		assert.Equal(t, api.StepCompleted, ex.Status)
		assert.Equal(t, "fallback", ex.Inputs["data"])
		assert.Equal(t, api.InputSources{"data": {Type: api.InputSourceDefault}}, ex.Sources)
	})
}

func TestInputSources(t *testing.T) {
	for _, tt := range []struct {
		name   string
		err    error
		status api.StepStatus
	}{
		{name: "completed", status: api.StepCompleted},
		{name: "failed", err: errors.New("boom"), status: api.StepFailed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
				assert.NoError(t, env.Engine.Start())

				fixture := collectPlan("sources", api.InputCollectAll)
				consumer := fixture.consumer
				consumer.Attributes["order"] = &api.AttributeSpec{Role: api.RoleRequired}
				consumer.Attributes["lines"] = &api.AttributeSpec{
					Role:     api.RoleRequired,
					Required: &api.RequiredConfig{Collect: api.InputCollectAny},
				}
				consumer.Attributes["region"] = &api.AttributeSpec{
					Role:     api.RoleOptional,
					Optional: &api.OptionalConfig{Default: `"us"`},
				}
				consumer.Attributes["note"] = &api.AttributeSpec{Role: api.RoleOptional}
				consumer.Attributes["tier"] = &api.AttributeSpec{
					Role:  api.RoleConst,
					Const: &api.ConstConfig{Value: `"gold"`},
				}
				consumer.Attributes["total"] = &api.AttributeSpec{
					Role: api.RoleFeed,
					Feed: &api.FeedConfig{ID: "order-total"},
				}

				env.MockClient.SetResponse(fixture.providerA.ID, api.Args{"data": "a"})
				env.MockClient.SetResponse(fixture.providerB.ID, api.Args{"data": "b"})
				env.MockClient.SetResponse(consumer.ID, api.Args{"result": "ok"})
				env.MockClient.SetError(consumer.ID, tt.err)

				id := api.FlowID("wf-sources")
				pl := fixture.plan.SetInit(api.InitArgs{
					"order": {"order-1"},
					"lines": {},
				})
				assert.NoError(t, env.Engine.StartPlan(id, pl))

				ex := env.WaitForTerminalFlow(id).Executions[consumer.ID]
				assert.Equal(t, tt.status, ex.Status)
				assert.Len(t, ex.Sources, 6)
				assert.Equal(t, api.InputSourceStep, ex.Sources["data"].Type)
				providers := []api.StepID{fixture.providerA.ID, fixture.providerB.ID}
				assert.ElementsMatch(t, providers, ex.Sources["data"].Steps)
				for name, source := range map[api.Name]api.InputSourceType{
					"order":  api.InputSourceInit,
					"lines":  api.InputSourceInit,
					"region": api.InputSourceDefault,
					"tier":   api.InputSourceConst,
					"total":  api.InputSourceFeed,
				} {
					assert.Equal(t, api.InputSource{Type: source}, ex.Sources[name])
				}
			})
		})
	}
}

func TestLateValueSource(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		seed := helpers.NewStepWithOutputs("seed", "order")
		late := helpers.NewScriptStep("late", helpers.Lua("return {config = 1}"), "config")
		late.Attributes["order"] = &api.AttributeSpec{Role: api.RoleRequired}
		reader := helpers.NewStepWithOutputs("reader", "result")
		reader.Attributes["order"] = &api.AttributeSpec{Role: api.RoleRequired}
		reader.Attributes["config"] = &api.AttributeSpec{
			Role:     api.RoleOptional,
			Optional: &api.OptionalConfig{Default: "2"},
		}
		assert.NoError(t, env.Engine.RegisterSteps(seed, late, reader))
		env.MockClient.SetResponse(seed.ID, api.Args{"order": "order-1"})
		env.MockClient.SetResponse(reader.ID, api.Args{"result": "ok"})

		id := api.FlowID("wf-late-source")
		fl := env.WaitForFlowStatus(id, func() {
			err := env.Engine.StartFlow(api.CreateFlowRequest{
				ID:    id,
				Goals: api.Goals{Steps: []api.StepID{late.ID, reader.ID}},
			})
			assert.NoError(t, err)
		})
		assert.Equal(t, api.FlowCompleted, fl.Status)

		ex := fl.Executions[reader.ID]
		assert.EqualValues(t, 2, ex.Inputs["config"])
		expected := api.InputSources{
			"order":  {Type: api.InputSourceStep, Steps: []api.StepID{seed.ID}},
			"config": {Type: api.InputSourceDefault},
		}
		assert.Equal(t, expected, ex.Sources)
	})
}

func TestMatchSkipInputs(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		assert.NoError(t, env.Engine.Start())

		consumer := helpers.NewSimpleStep("notification")
		consumer.Attributes = api.AttributeSpecs{
			"user_info": {
				Role: api.RoleRequired,
			},
			"payment_result": {
				Role:  api.RoleRequired,
				Match: helpers.ArgEx(`value == "paid"`),
			},
		}

		assert.NoError(t, env.Engine.RegisterStep(consumer))

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{consumer.ID}},
			Steps: api.Steps{consumer.ID: consumer},
		}

		id := api.FlowID("wf-required-match-skip-inputs")
		args := api.InitArgs{
			"user_info":      {"resolved-user"},
			"payment_result": {"declined"},
		}
		assert.NoError(t, env.Engine.StartPlan(id, pl.SetInit(args)))

		fl := env.WaitForTerminalFlow(id)
		ex := fl.Executions[consumer.ID]
		assert.Equal(t, api.StepSkipped, ex.Status)
		assert.Equal(t, "resolved-user", ex.Inputs["user_info"])
		assert.NotContains(t, ex.Inputs, "payment_result")
		assert.Equal(t, api.InputSources{"user_info": {Type: api.InputSourceInit}}, ex.Sources)
		assert.Equal(t, []api.Name{"payment_result"}, ex.Unsatisfied)
	})
}

func TestPredicateExecution(t *testing.T) {
	for _, tt := range []struct {
		src    string
		status api.StepStatus
	}{
		{src: "true", status: api.StepCompleted},
		{src: "false", status: api.StepSkipped},
	} {
		t.Run(tt.src, func(t *testing.T) {
			helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
				assert.NoError(t, env.Engine.Start())
				st := helpers.NewStepWithPredicate("predicate", tt.src, "output")
				assert.NoError(t, env.Engine.RegisterStep(st))
				env.MockClient.SetResponse(st.ID, api.Args{"output": "executed"})

				ex := env.WaitForStepStatus("flow", st.ID, func() {
					err := env.Engine.StartFlow(api.CreateFlowRequest{
						ID:    "flow",
						Goals: api.Goals{Steps: []api.StepID{st.ID}},
					})
					assert.NoError(t, err)
				})
				assert.Equal(t, tt.status, ex.Status)
				assert.Equal(t, tt.status == api.StepCompleted, env.MockClient.WasInvoked(st.ID))
			})
		})
	}
}

type routingStepsRes struct {
	route    *api.Step
	customer *api.Step
	email    *api.Step
	postal   *api.Step
}

func routingSteps() routingStepsRes {
	route := &api.Step{
		ID:   "route",
		Name: "Route",
		Type: api.StepTypeService,
		Attributes: api.AttributeSpecs{
			"notification_type": {
				Role: api.RoleOutput,
			},
		},
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: "http://example.com"},
		},
	}
	customer := &api.Step{
		ID:   "customer-lookup",
		Name: "Customer Lookup",
		Type: api.StepTypeService,
		Attributes: api.AttributeSpecs{
			"customer_id": {
				Role: api.RoleRequired,
			},
			"customer": {
				Role: api.RoleOutput,
			},
		},
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: "http://example.com"},
		},
	}
	email := &api.Step{
		ID:   "send-email",
		Name: "Send Email",
		Type: api.StepTypeService,
		Attributes: api.AttributeSpecs{
			"notification_type": {
				Role:  api.RoleRequired,
				Match: helpers.ArgEx(`value == "email"`),
			},
			"email_address": {
				Role: api.RoleRequired,
			},
			"email_result": {
				Role: api.RoleOutput,
			},
		},
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: "http://example.com"},
		},
	}
	postal := &api.Step{
		ID:   "send-postal",
		Name: "Send Postal",
		Type: api.StepTypeService,
		Attributes: api.AttributeSpecs{
			"notification_type": {
				Role:  api.RoleRequired,
				Match: helpers.ArgEx(`value == "postal"`),
			},
			"customer": {
				Role: api.RoleRequired,
			},
			"postal_result": {
				Role: api.RoleOutput,
			},
		},
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: "http://example.com"},
		},
	}
	return routingStepsRes{
		route:    route,
		customer: customer,
		email:    email,
		postal:   postal,
	}
}

type collectPlanRes struct {
	providerA *api.Step
	providerB *api.Step
	consumer  *api.Step
	plan      *api.ExecutionPlan
}

func collectPlan(sfx string, collect api.InputCollect) collectPlanRes {
	providerA := collectProvider(api.StepID("provider-a-" + sfx))
	providerB := collectProvider(api.StepID("provider-b-" + sfx))
	consumer := &api.Step{
		ID:   api.StepID("consumer-" + sfx),
		Name: "Consumer",
		Type: api.StepTypeService,
		Attributes: api.AttributeSpecs{
			"data": {
				Role:     api.RoleRequired,
				Required: &api.RequiredConfig{Collect: collect},
			},
			"result": {Role: api.RoleOutput},
		},
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: "http://example.com"},
		},
	}
	pl := &api.ExecutionPlan{
		Goals: api.Goals{Steps: []api.StepID{consumer.ID}},
		Steps: api.Steps{
			providerA.ID: providerA,
			providerB.ID: providerB,
			consumer.ID:  consumer,
		},
		Attributes: api.AttributeGraph{
			"data": {
				Providers: []api.StepID{providerA.ID, providerB.ID},
				Consumers: []api.StepID{consumer.ID},
			},
			"result": {
				Providers: []api.StepID{consumer.ID},
				Consumers: []api.StepID{},
			},
		},
	}
	return collectPlanRes{
		providerA: providerA,
		providerB: providerB,
		consumer:  consumer,
		plan:      pl,
	}
}

func collectProvider(id api.StepID) *api.Step {
	return &api.Step{
		ID:   id,
		Name: "Provider",
		Type: api.StepTypeService,
		Attributes: api.AttributeSpecs{
			"data": {Role: api.RoleOutput},
		},
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{Endpoint: "http://example.com"},
		},
	}
}
