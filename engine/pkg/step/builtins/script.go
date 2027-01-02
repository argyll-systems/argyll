package builtins

import (
	"errors"
	"fmt"

	"github.com/argyll-systems/argyll/engine/internal/engine/script"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/step"
)

const (
	minScriptRuns     = 10
	scriptFailureRate = 0.2
)

var (
	ErrScriptCompileFailed = errors.New("script compile failed")
	ErrScriptFailing       = errors.New("script failing")
)

// Script returns the standard script handler
func Script() *step.Handler {
	scripts := script.NewRegistry()
	return &step.Handler{
		Inline: true,
		Validate: func(st *api.Step) error {
			if st.Script == nil {
				return api.ErrScriptRequired
			}
			_, err := scripts.Compile(st, st.Script)
			return err
		},
		Resource: step.HashResource,
		Health: func(_ *api.Step, runs step.Runs) api.HealthState {
			if runs.Total < minScriptRuns || runs.Failed <= scriptFailureRate*float64(runs.Total) {
				return api.HealthState{Status: api.HealthHealthy}
			}
			return api.HealthState{
				Status: api.HealthUnhealthy,
				Error: fmt.Sprintf(
					"%s: over %.0f%% of recent runs", ErrScriptFailing, 100*scriptFailureRate,
				),
			}
		},
		Invoke: func(
			rt step.Runtime, st *api.Step, inputs api.Args, token api.Token,
		) error {
			compiled, err := scripts.Compile(st, st.Script)
			if err != nil {
				return errors.Join(ErrScriptCompileFailed, err)
			}
			inputs = inputs.Apply(st.MetaInputs(metadata(rt, token)))
			env, err := scripts.Get(st.Script.Language)
			if err != nil {
				return err
			}
			res, err := script.Evaluate(env, compiled, st, inputs)
			if err != nil {
				return err
			}
			return rt.CompleteWork(token, script.Outputs(res))
		},
	}
}
