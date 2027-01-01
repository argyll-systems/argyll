package engine_test

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argyll-systems/timebox"
	"github.com/argyll-systems/timebox/memory"
	testify "github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert"
	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/internal/assert/wait"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
	"github.com/argyll-systems/argyll/engine/pkg/plan"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
)

type (
	parentWriteBackend struct {
		timebox.Backend
		beforeAppend func(timebox.AppendRequest) error
	}

	barrierBackend struct {
		timebox.Backend
		release chan struct{}
		writers []timebox.AggregateID
		commits []commitAttempt
		pending int
		mu      sync.Mutex
	}

	commitAttempt struct {
		err    error
		writes []timebox.AggregateID
		reads  []timebox.AggregateID
	}
)

var (
	ErrParentWrite   = errors.New("parent write unavailable")
	ErrCommitBarrier = errors.New("timeout waiting for competing commits")

	errLeafDeclined = errors.New("agent declined: unsure")
)

func TestCompleteFlow(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		a := assert.New(t)

		testify.NoError(t, env.Engine.Start())

		st := helpers.NewStepWithOutputs("complete-step", "result")

		err := env.Engine.RegisterStep(st)
		testify.NoError(t, err)

		env.MockClient.SetResponse("complete-step", api.Args{"result": "final"})

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{"complete-step"}},
			Steps: api.Steps{st.ID: st},
		}

		fl := env.WaitForFlowStatus("wf-complete", func() {
			err = env.Engine.StartPlan("wf-complete", pl)
			testify.NoError(t, err)
		})
		a.FlowStatus(&fl, api.FlowCompleted)
	})
}

func TestFailFlow(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		a := assert.New(t)

		testify.NoError(t, env.Engine.Start())

		st := helpers.NewSimpleStep("fail-step")

		err := env.Engine.RegisterStep(st)
		testify.NoError(t, err)

		env.MockClient.SetError("fail-step", errors.New("test error"))

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{"fail-step"}},
			Steps: api.Steps{st.ID: st},
		}

		env.WaitFor(wait.FlowFailed("wf-fail"), func() {
			err = env.Engine.StartPlan("wf-fail", pl)
			testify.NoError(t, err)
		})

		fl, err := env.Engine.GetFlowState("wf-fail")
		testify.NoError(t, err)
		a.FlowStatus(&fl, api.FlowFailed)
		testify.Contains(t, fl.Error, "test error")
	})
}

func TestFlowStepChildSuccess(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		testify.NoError(t, env.Engine.Start())

		child := &api.Step{
			ID:   "child-step",
			Name: "Child Step",
			Type: api.StepTypeScript,
			Script: &api.ScriptConfig{
				Language: api.ScriptLangLua,
				Source:   "return {}",
			},
			Attributes: api.AttributeSpecs{},
		}

		parent := &api.Step{
			ID:   "subflow-step",
			Name: "Subflow Step",
			Type: api.StepTypeFlow,
			Flow: &api.FlowConfig{
				Goals: api.Goals{Steps: []api.StepID{child.ID}},
			},
			Attributes: api.AttributeSpecs{},
		}

		testify.NoError(t, env.Engine.RegisterStep(child))
		testify.NoError(t, env.Engine.RegisterStep(parent))

		cat, err := env.Engine.GetCatalogState()
		testify.NoError(t, err)
		pl, err := plan.Create(&plan.Request{
			Match:    env.Engine.Matcher,
			Children: env.Engine.Children,
			Steps:    cat.Steps,
			Goals:    api.Goals{Steps: []api.StepID{parent.ID}},
			Init:     api.InitArgs{},
		})
		testify.NoError(t, err)

		fl := env.WaitForFlowStatus("parent-flow", func() {
			err = env.Engine.StartPlan("parent-flow", pl)
			testify.NoError(t, err)
		})
		testify.Equal(t, api.FlowCompleted, fl.Status)

		ex := fl.Executions[parent.ID]
		if testify.NotNil(t, ex) && testify.NotNil(t, ex.WorkItems) {
			var tkn api.Token
			for t := range ex.WorkItems {
				tkn = t
				break
			}

			childID := api.FlowID(fmt.Sprintf("%s:%s:%s", "parent-flow", parent.ID, tkn))
			childState, err := env.Engine.GetFlowState(childID)
			testify.NoError(t, err)
			testify.Equal(t, api.FlowCompleted, childState.Status)

			testify.Equal(t, api.FlowID("parent-flow"), metaFlowID(childState.Metadata))
			testify.Equal(t, parent.ID, metaStepID(childState.Metadata))
			testify.Equal(t, tkn, metaToken(childState.Metadata))
		}
	})
}

func TestChildFlowLease(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		testify.NoError(t, env.Engine.Start())

		child := &api.Step{
			ID:   "held-child-step",
			Name: "Held Child Step",
			Type: api.StepTypeScript,
			Script: &api.ScriptConfig{
				Language: api.ScriptLangLua,
				Source:   "return {}",
			},
			Attributes: api.AttributeSpecs{},
		}

		parent := &api.Step{
			ID:   "held-subflow-step",
			Name: "Held Subflow Step",
			Type: api.StepTypeFlow,
			Flow: &api.FlowConfig{
				Goals: api.Goals{Steps: []api.StepID{child.ID}},
			},
			Attributes: api.AttributeSpecs{},
		}

		testify.NoError(t, env.Engine.RegisterStep(child))
		testify.NoError(t, env.Engine.RegisterStep(parent))

		cat, err := env.Engine.GetCatalogState()
		testify.NoError(t, err)
		pl, err := plan.Create(&plan.Request{
			Match:    env.Engine.Matcher,
			Children: env.Engine.Children,
			Steps:    cat.Steps,
			Goals:    api.Goals{Steps: []api.StepID{parent.ID}},
			Init:     api.InitArgs{},
		})
		testify.NoError(t, err)

		id := api.FlowID("held-parent-flow")
		env.WaitFor(wait.FlowDeactivated(id), func() {
			testify.NoError(t, env.Engine.StartPlan(id, pl))
		})

		fl, err := env.Engine.GetFlowState(id)
		testify.NoError(t, err)

		var tkn api.Token
		for t := range fl.Executions[parent.ID].WorkItems {
			tkn = t
			break
		}
		childID := api.FlowID(fmt.Sprintf("%s:%s:%s", id, parent.ID, tkn))

		childFl := helpers.WaitForFlowState(t, env.Engine, helpers.FlowStateQuery{
			FlowID:  childID,
			Timeout: time.Second,
			Accept: func(fl api.FlowState) bool {
				return !fl.DeactivatedAt.IsZero()
			},
		})
		testify.False(t, childFl.DeactivatedAt.Before(fl.DeactivatedAt))
	})
}

func TestChildFlowReleaseRecovery(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		st := helpers.NewSimpleStep("orphan-child-step")
		parentID := api.FlowID("orphan-parent")
		childID := api.FlowID("orphan-parent:sub:work-a")

		pl := &api.ExecutionPlan{
			Goals: api.Goals{Steps: []api.StepID{st.ID}},
			Steps: api.Steps{st.ID: st},
		}

		// Parent already deactivated; the child never got its release
		testify.NoError(t, env.RaiseFlowEvents(parentID,
			helpers.FlowEvent{
				Type: api.EventTypeFlowStarted,
				Data: api.FlowStartedEvent{
					FlowID: parentID,
					Plan:   pl,
				},
			},
			helpers.FlowEvent{
				Type: api.EventTypeFlowCompleted,
				Data: api.FlowCompletedEvent{FlowID: parentID},
			},
			helpers.FlowEvent{
				Type: api.EventTypeFlowDeactivated,
				Data: api.FlowDeactivatedEvent{
					FlowID: parentID,
					Status: api.FlowCompleted,
				},
			},
		))

		testify.NoError(t, env.RaiseFlowEvents(childID,
			helpers.FlowEvent{
				Type: api.EventTypeFlowStarted,
				Data: api.FlowStartedEvent{
					FlowID: childID,
					Plan:   pl,
					Metadata: api.Metadata{
						api.MetaParentFlowID:    string(parentID),
						api.MetaParentStepID:    "sub",
						api.MetaParentWorkToken: "work-a",
					},
				},
			},
			helpers.FlowEvent{
				Type: api.EventTypeFlowCompleted,
				Data: api.FlowCompletedEvent{FlowID: childID},
			},
		))

		fl, err := env.Engine.GetFlowState(childID)
		testify.NoError(t, err)
		testify.True(t, fl.DeactivatedAt.IsZero())

		testify.NoError(t, env.Engine.RecoverFlow(childID))

		fl, err = env.Engine.GetFlowState(childID)
		testify.NoError(t, err)
		testify.False(t, fl.DeactivatedAt.IsZero())
	})
}

func TestFlowStepChildFailureParentFails(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		testify.NoError(t, env.Engine.Start())

		child := &api.Step{
			ID:   "child-fail",
			Name: "Child Fail",
			Type: api.StepTypeScript,
			Script: &api.ScriptConfig{
				Language: api.ScriptLangLua,
				Source:   "error('boom')",
			},
			Attributes: api.AttributeSpecs{},
		}

		parent := &api.Step{
			ID:   "subflow-fail",
			Name: "Subflow Fail",
			Type: api.StepTypeFlow,
			Flow: &api.FlowConfig{
				Goals: api.Goals{Steps: []api.StepID{child.ID}},
			},
			Attributes: api.AttributeSpecs{},
		}

		testify.NoError(t, env.Engine.RegisterStep(child))
		testify.NoError(t, env.Engine.RegisterStep(parent))

		cat, err := env.Engine.GetCatalogState()
		testify.NoError(t, err)
		pl, err := plan.Create(&plan.Request{
			Match:    env.Engine.Matcher,
			Children: env.Engine.Children,
			Steps:    cat.Steps,
			Goals:    api.Goals{Steps: []api.StepID{parent.ID}},
			Init:     api.InitArgs{},
		})
		testify.NoError(t, err)

		fl := env.WaitForFlowStatus("parent-fail", func() {
			err = env.Engine.StartPlan("parent-fail", pl)
			testify.NoError(t, err)
		})
		testify.Equal(t, api.FlowFailed, fl.Status)
	})
}

func TestFlowStepMissingGoalParentFails(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		testify.NoError(t, env.Engine.Start())

		parent := &api.Step{
			ID:   "subflow-missing",
			Name: "Subflow Missing",
			Type: api.StepTypeFlow,
			Flow: &api.FlowConfig{
				Goals: api.Goals{Steps: []api.StepID{"missing-goal"}},
			},
			Attributes: api.AttributeSpecs{},
		}

		testify.NoError(t, env.Engine.RegisterStep(parent))

		cat, err := env.Engine.GetCatalogState()
		testify.NoError(t, err)
		_, err = plan.Create(&plan.Request{
			Match:    env.Engine.Matcher,
			Children: env.Engine.Children,
			Steps:    cat.Steps,
			Goals:    api.Goals{Steps: []api.StepID{parent.ID}},
			Init:     api.InitArgs{},
		})
		testify.Error(t, err)
	})
}

func TestFlowStepMapping(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		testify.NoError(t, env.Engine.Start())

		child := &api.Step{
			ID:   "child-mapped",
			Name: "Child Mapped",
			Type: api.StepTypeScript,
			Script: &api.ScriptConfig{
				Language: api.ScriptLangLua,
				Source:   "return {child_out = child_in}",
			},
			Attributes: api.AttributeSpecs{
				"child_in":  {Role: api.RoleRequired},
				"child_out": {Role: api.RoleOutput},
			},
		}

		parent := &api.Step{
			ID:   "subflow-mapped",
			Name: "Subflow Mapped",
			Type: api.StepTypeFlow,
			Flow: &api.FlowConfig{
				Goals: api.Goals{Steps: []api.StepID{child.ID}},
			},
			Attributes: api.AttributeSpecs{
				"input": {
					Role: api.RoleRequired,
					Required: &api.RequiredConfig{
						Mapping: &api.MappingConfig{Name: "child_in"},
					},
				},
				"output": {
					Role: api.RoleOutput,
					Output: &api.OutputConfig{
						Mapping: &api.MappingConfig{Name: "child_out"},
					},
				},
			},
		}

		testify.NoError(t, env.Engine.RegisterStep(child))
		testify.NoError(t, env.Engine.RegisterStep(parent))

		cat, err := env.Engine.GetCatalogState()
		testify.NoError(t, err)
		pl, err := plan.Create(&plan.Request{
			Match:    env.Engine.Matcher,
			Children: env.Engine.Children,
			Steps:    cat.Steps,
			Goals:    api.Goals{Steps: []api.StepID{parent.ID}},
			Init:     api.InitArgs{},
		})
		testify.NoError(t, err)

		fl := env.WaitForFlowStatus("parent-mapped", func() {
			err = env.Engine.StartPlan("parent-mapped", pl.SetInit(api.InitArgs{
				"input": {float64(7)},
			}))
			testify.NoError(t, err)
		})
		testify.Equal(t, api.FlowCompleted, fl.Status)

		ex := fl.Executions[parent.ID]
		if testify.NotNil(t, ex) {
			testify.Equal(t, 7, ex.Outputs["output"])
		}
	})
}

func TestFlowStepMissingOutput(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		testify.NoError(t, env.Engine.Start())

		child := &api.Step{
			ID:   "child-empty",
			Name: "Child Empty",
			Type: api.StepTypeScript,
			Script: &api.ScriptConfig{
				Language: api.ScriptLangLua,
				Source:   "return {}",
			},
			Attributes: api.AttributeSpecs{
				"child_out": {Role: api.RoleOutput},
			},
		}

		parent := &api.Step{
			ID:   "subflow-missing-output",
			Name: "Subflow Missing Output",
			Type: api.StepTypeFlow,
			Flow: &api.FlowConfig{
				Goals: api.Goals{Steps: []api.StepID{child.ID}},
			},
			Attributes: api.AttributeSpecs{
				"output": {
					Role: api.RoleOutput,
					Output: &api.OutputConfig{
						Mapping: &api.MappingConfig{Name: "child_out"},
					},
				},
			},
		}

		testify.NoError(t, env.Engine.RegisterStep(child))
		testify.NoError(t, env.Engine.RegisterStep(parent))

		cat, err := env.Engine.GetCatalogState()
		testify.NoError(t, err)
		pl, err := plan.Create(&plan.Request{
			Match:    env.Engine.Matcher,
			Children: env.Engine.Children,
			Steps:    cat.Steps,
			Goals:    api.Goals{Steps: []api.StepID{parent.ID}},
			Init:     api.InitArgs{},
		})
		testify.NoError(t, err)

		fl := env.WaitForFlowStatus("parent-missing-output", func() {
			err = env.Engine.StartPlan("parent-missing-output", pl)
			testify.NoError(t, err)
		})
		testify.Equal(t, api.FlowFailed, fl.Status)
	})
}

func TestParentNotificationRetries(t *testing.T) {
	var fail atomic.Bool
	checked := make(chan struct{}, 1)
	parentID := api.FlowID("notification-parent")
	childID := api.FlowID("notification-parent:sub:token")
	backend := &parentWriteBackend{
		Backend: memory.Open(),
		beforeAppend: func(req timebox.AppendRequest) error {
			if !fail.Load() || req.ID != events.FlowKey(parentID) ||
				len(req.Events) == 0 {
				return nil
			}
			checked <- struct{}{}
			return ErrParentWrite
		},
	}
	helpers.WithTestBackend(t, backend, func(env *helpers.TestEngineEnv) {
		sub := &api.Step{
			ID:   "sub",
			Type: api.StepTypeFlow,
		}
		testify.NoError(t,
			env.SeedStartedWork(
				api.FlowStep{
					FlowID: parentID,
					StepID: sub.ID,
				},
				&api.ExecutionPlan{
					Goals: api.Goals{Steps: []api.StepID{sub.ID}},
					Steps: api.Steps{sub.ID: sub},
				}, "token",
			))
		testify.NoError(t,
			env.RaiseFlowEvents(childID,
				helpers.FlowEvent{
					Type: api.EventTypeFlowStarted,
					Data: api.FlowStartedEvent{
						FlowID: childID,
						Plan:   &api.ExecutionPlan{},
						Metadata: api.Metadata{
							api.MetaParentFlowID:    string(parentID),
							api.MetaParentStepID:    "sub",
							api.MetaParentWorkToken: "token",
						},
					},
				},
				helpers.FlowEvent{
					Type: api.EventTypeFlowCompleted,
					Data: api.FlowCompletedEvent{FlowID: childID},
				},
			))
		fail.Store(true)
		testify.ErrorIs(t, env.Engine.RecoverFlow(childID), ErrParentWrite)
		child, err := env.Engine.GetFlowState(childID)
		testify.NoError(t, err)
		testify.True(t, child.DeactivatedAt.IsZero())
		testify.NoError(t, env.Engine.Start())
		<-checked
		fail.Store(false)
		fl := env.WaitForTerminalFlow(parentID)
		testify.Equal(t, api.FlowCompleted, fl.Status)
		testify.NoError(t, env.Engine.RecoverFlow(childID))
		child, err = env.Engine.GetFlowState(childID)
		testify.NoError(t, err)
		testify.False(t, child.DeactivatedAt.IsZero())
	})
}

// TestParentSettledAtomically proves the child's outcome and the parent's Work Item now commit
// together. A failing parent write must leave the child unchanged, rather than committing the child
// and losing the notification
func TestParentSettledAtomically(t *testing.T) {
	var fail atomic.Bool
	parentID := api.FlowID("atomic-parent")
	childID := api.FlowID("atomic-parent:sub:token")
	backend := &parentWriteBackend{
		Backend: memory.Open(),
		beforeAppend: func(req timebox.AppendRequest) error {
			if fail.Load() && req.ID == events.FlowKey(parentID) &&
				len(req.Events) != 0 {
				return ErrParentWrite
			}
			return nil
		},
	}
	helpers.WithTestBackend(t, backend, func(env *helpers.TestEngineEnv) {
		sub := &api.Step{
			ID:   "sub",
			Type: api.StepTypeFlow,
		}
		testify.NoError(t, env.SeedStartedWork(
			api.FlowStep{
				FlowID: parentID,
				StepID: sub.ID,
			},
			&api.ExecutionPlan{
				Goals: api.Goals{Steps: []api.StepID{sub.ID}},
				Steps: api.Steps{sub.ID: sub},
			}, "token",
		))

		leaf := &api.Step{
			ID:   "leaf",
			Type: api.StepTypeScript,
		}
		testify.NoError(t, env.RaiseFlowEvents(childID,
			helpers.FlowEvent{
				Type: api.EventTypeFlowStarted,
				Data: api.FlowStartedEvent{
					FlowID: childID,
					Plan: &api.ExecutionPlan{
						Goals: api.Goals{Steps: []api.StepID{leaf.ID}},
						Steps: api.Steps{leaf.ID: leaf},
					},
					Metadata: api.Metadata{
						api.MetaParentFlowID:    string(parentID),
						api.MetaParentStepID:    "sub",
						api.MetaParentWorkToken: "token",
					},
				},
			},
			helpers.FlowEvent{
				Type: api.EventTypeStepStarted,
				Data: api.StepStartedEvent{
					FlowID:    childID,
					StepID:    leaf.ID,
					Inputs:    api.Args{},
					WorkItems: map[api.Token]api.Args{"w": {}},
				},
			},
			helpers.FlowEvent{
				Type: api.EventTypeWorkStarted,
				Data: api.WorkStartedEvent{
					FlowID: childID,
					StepID: leaf.ID,
					Token:  "w",
					Inputs: api.Args{},
				},
			},
		))

		childStep := api.FlowStep{
			FlowID: childID,
			StepID: leaf.ID,
		}
		before, err := env.Engine.GetFlowState(childID)
		testify.NoError(t, err)

		// the parent write fails, so neither half may land
		fail.Store(true)
		attempt := api.Attempt{Token: "w"}
		testify.ErrorIs(t,
			env.Engine.CompleteWork(childStep, attempt, api.Args{}, nil), ErrParentWrite)

		after, err := env.Engine.GetFlowState(childID)
		testify.NoError(t, err)
		testify.Equal(t, before.Status, after.Status)
		testify.True(t, after.DeactivatedAt.IsZero())

		parent, err := env.Engine.GetFlowState(parentID)
		testify.NoError(t, err)
		testify.True(t, policy.WorkAcceptsResult(
			parent.Executions[sub.ID].WorkItems["token"].Status,
		))

		// with the write allowed, both halves land in one commit
		fail.Store(false)
		testify.NoError(t, env.Engine.CompleteWork(childStep, attempt, api.Args{}, nil))

		child, err := env.Engine.GetFlowState(childID)
		testify.NoError(t, err)
		testify.Equal(t, api.FlowCompleted, child.Status)

		parent, err = env.Engine.GetFlowState(parentID)
		testify.NoError(t, err)
		testify.Equal(t, api.WorkSucceeded, parent.Executions[sub.ID].WorkItems["token"].Status)
	})
}

func TestFlowStepRollsUpUsage(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		testify.NoError(t, env.Engine.Start())

		leaf := newAsyncLeafStep("leaf")
		inner := newSubFlowStep("inner", leaf.ID)
		outer := newSubFlowStep("outer", inner.ID)
		err := env.Engine.RegisterSteps(leaf, inner, outer)
		testify.NoError(t, err)

		work := startLeafWork(t, env, "usage-flow", outer.ID)[leaf.ID]
		usage := api.Usage{
			"input_tokens": 10,
			"cost":         0.5,
		}
		fl := env.WaitForFlowStatus("usage-flow", func() {
			testify.NoError(t, completeLeaf(env, work, usage))
		})
		testify.Equal(t, api.FlowCompleted, fl.Status)
		testify.Len(t, fl.Executions[outer.ID].WorkItems, 1)
		for _, item := range fl.Executions[outer.ID].WorkItems {
			testify.Equal(t, usage, item.Usage)
		}
	})
}

func TestFailedFlowStepRollsUpUsage(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		testify.NoError(t, env.Engine.Start())

		leaf := newAsyncLeafStep("leaf")
		outer := newSubFlowStep("outer", leaf.ID)
		err := env.Engine.RegisterSteps(leaf, outer)
		testify.NoError(t, err)

		work := startLeafWork(t, env, "failed-usage-flow", outer.ID)[leaf.ID]
		usage := api.Usage{"input_tokens": 3}
		fl := env.WaitForFlowStatus("failed-usage-flow", func() {
			testify.NoError(t, failLeaf(env, work, usage))
		})
		testify.Equal(t, api.FlowFailed, fl.Status)
		testify.Len(t, fl.Executions[outer.ID].WorkItems, 1)
		for _, item := range fl.Executions[outer.ID].WorkItems {
			testify.Equal(t, api.WorkFailed, item.Status)
			testify.Equal(t, usage, item.Usage)
		}
	})
}

func TestLateChildUsageReported(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		testify.NoError(t, env.Engine.Start())

		fast := newAsyncLeafStep("leaf")
		slow := newAsyncLeafStep("leaf-slow")
		outer := &api.Step{
			ID:   "outer",
			Name: "Sub-flow",
			Type: api.StepTypeFlow,
			Flow: &api.FlowConfig{
				Goals: api.Goals{Steps: []api.StepID{fast.ID, slow.ID}},
			},
			Attributes: api.AttributeSpecs{
				"spend": metricSpec("work.usage"),
			},
		}
		err := env.Engine.RegisterSteps(fast, slow, outer)
		testify.NoError(t, err)
		err = env.Engine.RegisterFeed(newMetricFeed("spend", "{}", helpers.ArgEx("spend.value")))
		testify.NoError(t, err)

		works := startLeafWork(t, env, "late-usage-flow", outer.ID)
		env.WaitForFlowStatus("late-usage-flow", func() {
			testify.NoError(t, failLeaf(env, works[fast.ID], api.Usage{"input_tokens": 3}))
		})
		testify.Equal(t, map[string]any{}, feedTotal(t, env))

		env.WaitFor(wait.FlowDeactivated(works[slow.ID].FlowID), func() {
			testify.NoError(t, failLeaf(env, works[slow.ID], api.Usage{"input_tokens": 4}))
		})

		fl, err := env.Engine.GetFlowState("late-usage-flow")
		testify.NoError(t, err)
		testify.Len(t, fl.Executions[outer.ID].WorkItems, 1)
		for _, item := range fl.Executions[outer.ID].WorkItems {
			testify.Equal(t, api.WorkFailed, item.Status)
			testify.Equal(t, api.Usage{"input_tokens": 7}, item.Usage)
		}
		testify.EqualValues(t, map[string]any{"input_tokens": 7.0}, feedTotal(t, env))
	})
}

func TestFlowStepMetricsFoldAfterChildDeactivates(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		testify.NoError(t, env.Engine.Start())

		leaf := newAsyncLeafStep("leaf")
		outer := &api.Step{
			ID:   "outer",
			Name: "Sub-flow",
			Type: api.StepTypeFlow,
			Flow: &api.FlowConfig{
				Goals: api.Goals{Steps: []api.StepID{leaf.ID}},
			},
			Attributes: api.AttributeSpecs{
				"spend": metricSpec("work.usage"),
			},
		}
		err := env.Engine.RegisterSteps(leaf, outer)
		testify.NoError(t, err)
		err = env.Engine.RegisterFeed(newMetricFeed("spend", "{}", helpers.ArgEx("spend.value")))
		testify.NoError(t, err)

		work := startLeafWork(t, env, "fold-flow", outer.ID)[leaf.ID]
		env.WaitFor(wait.FlowDeactivated(work.FlowID), func() {
			testify.NoError(t, completeLeaf(env, work, api.Usage{"input_tokens": 10}))
		})
		testify.EqualValues(t, map[string]any{"input_tokens": 10.0}, feedTotal(t, env))
	})
}

func TestLateUsageFolds(t *testing.T) {
	for _, tt := range []struct {
		name   string
		nested []api.StepID
		finish func(*helpers.TestEngineEnv, api.WorkStartedEvent, api.Usage) error
	}{
		{
			name:   "failure",
			nested: []api.StepID{"outer", "inner"},
			finish: failLeaf,
		},
		{
			name:   "success",
			nested: []api.StepID{"outer", "inner"},
			finish: completeLeaf,
		},
		{
			name:   "retry",
			nested: []api.StepID{"outer", "inner"},
			finish: retryLeaf,
		},
		{
			name:   "deeper nesting",
			nested: []api.StepID{"outer", "middle", "inner"},
			finish: failLeaf,
		},
		{
			name:   "restart",
			nested: []api.StepID{"outer", "inner"},
			finish: func(
				env *helpers.TestEngineEnv, work api.WorkStartedEvent, usage api.Usage,
			) error {
				restartEngine(env)
				return failLeaf(env, work, usage)
			},
		},
		{
			name:   "transaction retry",
			nested: []api.StepID{"outer", "inner"},
			finish: func(
				env *helpers.TestEngineEnv, work api.WorkStartedEvent, usage api.Usage,
			) error {
				env.ConflictOnNextAppend(work.FlowID)
				err := failLeaf(env, work, usage)
				testify.True(env.T, env.ConflictFired())
				return err
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
				testify.NoError(t, env.Engine.Start())
				testify.NoError(t, env.Engine.RegisterStep(newAsyncLeafStep("leaf")))
				testify.NoError(t, env.Engine.RegisterStep(newAsyncLeafStep("leaf-slow")))
				registerSpendFlows(env, []api.StepID{"leaf", "leaf-slow"}, tt.nested...)

				works := startLeafWork(t, env, "late", "outer")
				slow := works["leaf-slow"]
				testify.NoError(t, failLeaf(env, works["leaf"], api.Usage{"input_tokens": 3}))
				fl, err := env.Engine.GetFlowState("late")
				testify.NoError(t, err)
				testify.Equal(t, api.FlowFailed, fl.Status)
				testify.False(t, fl.DeactivatedAt.IsZero())
				testify.Equal(t, map[string]any{}, feedTotal(t, env))

				testify.NoError(t, tt.finish(env, slow, api.Usage{"input_tokens": 4}))
				want := map[string]any{}
				for _, sid := range tt.nested {
					want[string(sid)] = map[string]any{
						"count":  1.0,
						"tokens": 7.0,
					}
				}
				testify.EqualValues(t, want, feedTotal(t, env))
				grandchild, err := env.Engine.GetFlowState(slow.FlowID)
				testify.NoError(t, err)
				testify.False(t, grandchild.DeactivatedAt.IsZero())

				restartEngine(env)
				testify.NoError(t, env.Engine.RecoverFlow(slow.FlowID))
				testify.EqualValues(t, want, feedTotal(t, env))
			})
		})
	}
}

func TestSiblingUsageFolds(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		testify.NoError(t, env.Engine.Start())
		testify.NoError(t, env.Engine.RegisterStep(newAsyncLeafStep("leaf")))
		testify.NoError(t, env.Engine.RegisterStep(newAsyncLeafStep("leaf-slow")))
		registerSpendFlows(env, []api.StepID{"leaf", "leaf-slow"}, "outer", "inner")
		slow := failSiblingLeaves(env, "siblings", 1, 2, 3)
		testify.Len(t, slow, 3)
		settleTogether(env, slow, api.Usage{"input_tokens": 4})
		want := map[string]any{
			"outer": map[string]any{
				"count":  1.0,
				"tokens": 21.0,
			},
			"inner": map[string]any{
				"count":  3.0,
				"tokens": 21.0,
			},
		}
		testify.EqualValues(t, want, feedTotal(t, env))
	})
}

func TestSiblingReadConflict(t *testing.T) {
	backend := &barrierBackend{Backend: memory.Open()}
	helpers.WithTestBackend(t, backend, func(env *helpers.TestEngineEnv) {
		testify.NoError(t, env.Engine.Start())
		testify.NoError(t, env.Engine.RegisterStep(newAsyncLeafStep("leaf")))
		testify.NoError(t, env.Engine.RegisterStep(newAsyncLeafStep("leaf-slow")))
		inner := newSubFlowStep("inner", "leaf", "leaf-slow")
		testify.NoError(t, env.Engine.RegisterStep(inner))
		registerSpendFlows(env, []api.StepID{"inner"}, "outer")
		slow := failSiblingLeaves(env, "siblings", 1, 2)
		if !testify.Len(t, slow, 2) {
			return
		}
		first := events.FlowKey(slow[0].FlowID)
		second := events.FlowKey(slow[1].FlowID)
		siblings := map[timebox.AggregateID]timebox.AggregateID{
			first:  second,
			second: first,
		}
		backend.arm(first, second)
		settleTogether(env, slow, nil)

		if !testify.Len(t, backend.commits, 3) {
			return
		}
		var writers []timebox.AggregateID
		var retried timebox.AggregateID
		for _, commit := range backend.commits[:2] {
			if !testify.Len(t, commit.writes, 1) {
				return
			}
			writer := commit.writes[0]
			writers = append(writers, writer)
			testify.Contains(t, commit.reads, siblings[writer])
			if commit.err == nil {
				continue
			}
			retried = writer
			var conflict *timebox.VersionConflictError
			if testify.ErrorAs(t, commit.err, &conflict) {
				testify.Equal(t, siblings[writer], conflict.ID)
			}
		}
		testify.ElementsMatch(t, []timebox.AggregateID{first, second}, writers)
		retry := backend.commits[2]
		testify.NoError(t, retry.err)
		testify.Len(t, retry.writes, 2)
		testify.Contains(t, retry.writes, retried)
		testify.True(t, slices.ContainsFunc(retry.writes, events.IsFeedEventID))

		want := map[string]any{
			"outer": map[string]any{
				"count":  1.0,
				"tokens": 6.0,
			},
		}
		testify.EqualValues(t, want, feedTotal(t, env))
		for _, work := range slow {
			fl, err := env.Engine.GetFlowState(work.FlowID)
			testify.NoError(t, err)
			testify.False(t, fl.DeactivatedAt.IsZero())
			fl, err = env.Engine.GetFlowState(metaFlowID(fl.Metadata))
			testify.NoError(t, err)
			testify.False(t, fl.DeactivatedAt.IsZero())
		}

		restartEngine(env)
		for _, work := range slow {
			testify.NoError(t, env.Engine.RecoverFlow(work.FlowID))
		}
		testify.NoError(t, env.Engine.RecoverFlow("siblings"))
		testify.EqualValues(t, want, feedTotal(t, env))
	})
}

func TestCompletedUsageFolds(t *testing.T) {
	helpers.WithTestEnv(t, func(env *helpers.TestEngineEnv) {
		testify.NoError(t, env.Engine.Start())
		slow := newAsyncLeafStep("leaf-slow")
		slow.WorkConfig = &api.WorkConfig{Parallelism: 2}
		slow.Attributes = api.AttributeSpecs{
			"item":   newForEachSpec(),
			"result": {Role: api.RoleOutput},
		}
		leaf := newAsyncLeafStep("leaf")
		leaf.Attributes = api.AttributeSpecs{
			"result": {
				Role:     api.RoleOptional,
				Optional: &api.OptionalConfig{Deadline: api.Minute},
			},
		}
		itemA := helpers.NewScriptStep("item-a", helpers.Lua("return {item = 1}"), "item")
		itemB := helpers.NewScriptStep("item-b", helpers.Lua("return {item = 2}"), "item")
		testify.NoError(t, env.Engine.RegisterSteps(itemA, itemB, slow, leaf))
		registerSpendFlows(env, []api.StepID{leaf.ID}, "outer", "inner")

		err := env.Engine.StartFlow(api.CreateFlowRequest{
			ID:    "completed",
			Goals: api.Goals{Steps: []api.StepID{"outer"}},
		})
		testify.NoError(t, err)
		parallel := leafWork(env, "completed")
		if !testify.Len(t, parallel, 2) {
			return
		}
		testify.NoError(t, failLeaf(env, parallel[0], api.Usage{"input_tokens": 3}))
		for _, work := range leafWork(env, "completed") {
			if work.StepID == leaf.ID {
				testify.NoError(t, completeLeaf(env, work, nil))
			}
		}
		fl, err := env.Engine.GetFlowState("completed")
		testify.NoError(t, err)
		testify.Equal(t, api.FlowCompleted, fl.Status)
		testify.False(t, fl.DeactivatedAt.IsZero())
		testify.Equal(t, map[string]any{}, feedTotal(t, env))

		testify.NoError(t, completeLeaf(env, parallel[1], api.Usage{"input_tokens": 4}))
		spend := map[string]any{
			"count":  1.0,
			"tokens": 7.0,
		}
		want := map[string]any{
			"outer": spend,
			"inner": spend,
		}
		testify.EqualValues(t, want, feedTotal(t, env))
	})
}

// Append runs the parent write check before committing the batch
func (b *parentWriteBackend) Append(reqs ...timebox.AppendRequest) error {
	for _, req := range reqs {
		if err := b.beforeAppend(req); err != nil {
			return err
		}
	}
	return b.Backend.Append(reqs...)
}

func (b *barrierBackend) Append(reqs ...timebox.AppendRequest) error {
	var res commitAttempt
	for _, req := range reqs {
		if len(req.Events) == 0 {
			res.reads = append(res.reads, req.ID)
			continue
		}
		res.writes = append(res.writes, req.ID)
	}
	if !slices.ContainsFunc(res.writes, b.contends) {
		return b.Backend.Append(reqs...)
	}
	if err := b.await(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	res.err = b.Backend.Append(reqs...)
	b.commits = append(b.commits, res)
	return res.err
}

func (b *barrierBackend) arm(ids ...timebox.AggregateID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.release = make(chan struct{})
	b.writers = ids
	b.pending = len(ids)
}

func (b *barrierBackend) contends(id timebox.AggregateID) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Contains(b.writers, id)
}

func (b *barrierBackend) await() error {
	b.mu.Lock()
	b.pending--
	if b.pending == 0 {
		close(b.release)
	}
	b.mu.Unlock()
	select {
	case <-b.release:
		return nil
	case <-time.After(wait.DefaultTimeout):
		return ErrCommitBarrier
	}
}

func metaFlowID(meta api.Metadata) api.FlowID {
	switch val := meta[api.MetaParentFlowID].(type) {
	case api.FlowID:
		return val
	case string:
		return api.FlowID(val)
	default:
		return ""
	}
}

func metaStepID(meta api.Metadata) api.StepID {
	switch val := meta[api.MetaParentStepID].(type) {
	case api.StepID:
		return val
	case string:
		return api.StepID(val)
	default:
		return ""
	}
}

func metaToken(meta api.Metadata) api.Token {
	switch val := meta[api.MetaParentWorkToken].(type) {
	case api.Token:
		return val
	case string:
		return api.Token(val)
	default:
		return ""
	}
}

// startLeafWork starts a Flow reaching its async leaves through sub-flows and returns each leaf's
// started work by Step, waiting for its settlement
func startLeafWork(
	t *testing.T, env *helpers.TestEngineEnv, fid api.FlowID, goal api.StepID,
) map[api.StepID]api.WorkStartedEvent {
	t.Helper()
	res := map[api.StepID]api.WorkStartedEvent{}
	env.WaitForCount(leafCount(env, goal), wait.And(
		wait.Type(api.EventTypeWorkStarted),
		wait.PredicateFilter(func(data api.WorkStartedEvent) bool {
			if !isLeaf(data.StepID) {
				return false
			}
			res[data.StepID] = data
			return true
		}),
	), func() {
		err := env.Engine.StartFlow(api.CreateFlowRequest{
			ID:    fid,
			Goals: api.Goals{Steps: []api.StepID{goal}},
		})
		testify.NoError(t, err)
	})
	return res
}

func completeLeaf(env *helpers.TestEngineEnv, work api.WorkStartedEvent, usage api.Usage) error {
	attempt := api.Attempt{Token: work.Token}
	return env.Engine.CompleteWork(leafStep(work), attempt, api.Args{}, usage)
}

func failLeaf(env *helpers.TestEngineEnv, work api.WorkStartedEvent, usage api.Usage) error {
	attempt := api.Attempt{Token: work.Token}
	return env.Engine.FailWork(leafStep(work), attempt, errLeafDeclined, usage)
}

func retryLeaf(env *helpers.TestEngineEnv, work api.WorkStartedEvent, usage api.Usage) error {
	attempt := api.Attempt{Token: work.Token}
	return env.Engine.RetryWork(leafStep(work), attempt, errLeafDeclined, usage)
}

func leafWork(env *helpers.TestEngineEnv, fid api.FlowID) []api.WorkStartedEvent {
	env.T.Helper()
	fl, err := env.Engine.GetFlowState(fid)
	testify.NoError(env.T, err)
	var res []api.WorkStartedEvent
	for sid, ex := range fl.Executions {
		for tkn := range ex.WorkItems {
			if isLeaf(sid) {
				res = append(res, api.WorkStartedEvent{
					FlowID: fid,
					StepID: sid,
					Token:  tkn,
				})
				continue
			}
			if fl.Plan.Steps[sid].Type == api.StepTypeFlow {
				child := api.FlowID(fmt.Sprintf("%s:%s:%s", fid, sid, tkn))
				res = append(res, leafWork(env, child)...)
			}
		}
	}
	return res
}

func registerSpendFlows(env *helpers.TestEngineEnv, goals []api.StepID, nested ...api.StepID) {
	env.T.Helper()
	for _, sid := range slices.Backward(nested) {
		st := newSubFlowStep(sid, goals...)
		st.Attributes = api.AttributeSpecs{"spend": metricSpec("work.usage")}
		testify.NoError(env.T, env.Engine.RegisterStep(st))
		goals = []api.StepID{sid}
	}
	fold := helpers.ArgEx(`{
		...feed,
		[spend.step]: {
			count: (feed?.[spend.step]?.count ?? 0) + 1,
			tokens: (feed?.[spend.step]?.tokens ?? 0) + spend.value.input_tokens,
		},
	}`)
	testify.NoError(env.T, env.Engine.RegisterFeed(newMetricFeed("spend", "{}", fold)))
}

func failSiblingLeaves(
	env *helpers.TestEngineEnv, fid api.FlowID, items ...any,
) []api.WorkStartedEvent {
	env.T.Helper()
	outer := newSubFlowStep("outer", "inner")
	outer.WorkConfig = &api.WorkConfig{Parallelism: len(items)}
	outer.Attributes = api.AttributeSpecs{
		"spend": metricSpec("work.usage"),
		"item":  newForEachSpec(),
	}
	testify.NoError(env.T, env.Engine.UpdateStep(outer))
	err := env.Engine.StartFlow(api.CreateFlowRequest{
		ID:    fid,
		Goals: api.Goals{Steps: []api.StepID{outer.ID}},
		Init:  api.InitArgs{"item": items},
	})
	testify.NoError(env.T, err)
	var slow []api.WorkStartedEvent
	for _, work := range leafWork(env, fid) {
		if work.StepID == "leaf-slow" {
			slow = append(slow, work)
			continue
		}
		testify.NoError(env.T, failLeaf(env, work, api.Usage{"input_tokens": 3}))
	}
	fl, err := env.Engine.GetFlowState(fid)
	testify.NoError(env.T, err)
	testify.False(env.T, fl.DeactivatedAt.IsZero())
	testify.Equal(env.T, map[string]any{}, feedTotal(env.T, env))
	return slow
}

func settleTogether(env *helpers.TestEngineEnv, works []api.WorkStartedEvent, usage api.Usage) {
	env.T.Helper()
	var wg sync.WaitGroup
	for _, work := range works {
		wg.Go(func() {
			testify.NoError(env.T, failLeaf(env, work, usage))
		})
	}
	wg.Wait()
}

func restartEngine(env *helpers.TestEngineEnv) {
	env.T.Helper()
	testify.NoError(env.T, env.Engine.Stop())
	eng, err := env.NewEngineInstance()
	testify.NoError(env.T, err)
	env.Engine = eng
	testify.NoError(env.T, eng.Start())
}

func newForEachSpec() *api.AttributeSpec {
	return &api.AttributeSpec{
		Role: api.RoleRequired,
		Required: &api.RequiredConfig{
			Collect: api.InputCollectAll,
			ForEach: true,
		},
	}
}

func leafStep(work api.WorkStartedEvent) api.FlowStep {
	return api.FlowStep{
		FlowID: work.FlowID,
		StepID: work.StepID,
	}
}

// leafCount counts the async leaves a Goal reaches through its sub-flows
func leafCount(env *helpers.TestEngineEnv, sid api.StepID) int {
	cat, err := env.Engine.GetCatalogState()
	testify.NoError(env.T, err)
	st := cat.Steps[sid]
	if st.Flow == nil {
		return 1
	}
	n := 0
	for _, goal := range st.Flow.Goals.Steps {
		n += leafCount(env, goal)
	}
	return n
}

func isLeaf(sid api.StepID) bool {
	return sid == "leaf" || sid == "leaf-slow"
}

func newAsyncLeafStep(id api.StepID) *api.Step {
	return &api.Step{
		ID:   id,
		Name: "Leaf",
		Type: api.StepTypeService,
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{
				Endpoint: "http://test:8080",
				Mode:     api.ActionModeAsync,
			},
		},
	}
}

func newSubFlowStep(id api.StepID, goals ...api.StepID) *api.Step {
	return &api.Step{
		ID:   id,
		Name: "Sub-flow",
		Type: api.StepTypeFlow,
		Flow: &api.FlowConfig{
			Goals: api.Goals{Steps: goals},
		},
	}
}
