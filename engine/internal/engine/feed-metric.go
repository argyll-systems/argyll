package engine

import (
	"log/slog"

	"github.com/argyll-systems/argyll/engine/internal/engine/script"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/log"
)

type stepOutcome int

const (
	metricStep  = "step"
	metricValue = "value"
)

const (
	outcomeSucceeded stepOutcome = iota
	outcomeFailed
	outcomeSkipped
)

// stepMetrics selects each Metric Attribute's value from a completed, failed, or skipped Step's
// measured work, tagged with the Step that produced it. A failed Selector omits its Metric
func (tx *flowTx) stepMetrics(st *api.Step, outcome stepOutcome) api.Args {
	var metrics api.Args
	res := api.Args{}
	for name, attr := range st.Attributes {
		if !attr.IsMetric() {
			continue
		}
		if metrics == nil {
			ex := tx.Value().Executions[st.ID]
			metrics = tx.measureMetrics(&ex, outcome)
		}
		value, err := tx.scripts.Evaluate(script.MetricStep, attr.MetricSelector(), metrics)
		if err != nil {
			slog.Warn("Metric selector failed, omitting metric",
				slog.String("attribute", string(name)),
				log.StepID(st.ID),
				log.Error(err))
			continue
		}
		res[name] = map[string]any{
			metricStep:  string(st.ID),
			metricValue: value,
		}
	}
	return res
}

// measureMetrics builds every Metric of a finished Step. A skipped Step never started, so it
// measures no elapsed time. A Step measured after it settled ends at its completion
func (tx *flowTx) measureMetrics(ex *api.ExecutionState, outcome stepOutcome) api.Args {
	end := tx.Now()
	if !ex.Completion.At.IsZero() {
		end = ex.Completion.At
	}
	elapsed := 0.0
	if outcome != outcomeSkipped {
		elapsed = float64(max(end.Sub(ex.Start.At).Milliseconds(), 0))
	}
	return api.Args{
		api.MetricSucceeded: outcome == outcomeSucceeded,
		api.MetricSkipped:   outcome == outcomeSkipped,
		api.MetricElapsed:   elapsed,
		api.MetricWork:      workMetric(ex.WorkItems),
	}
}

func workMetric(items api.WorkItems) map[string]any {
	failed := 0
	for _, work := range items {
		if work.Status == api.WorkFailed {
			failed++
		}
	}
	res := map[string]any{
		api.MetricItems:    float64(len(items)),
		api.MetricFailed:   float64(failed),
		api.MetricAttempts: attemptsMetric(items),
	}
	if usage := workUsage(items); usage != nil {
		res[api.MetricUsage] = usage
	}
	return res
}

func workUsage(items api.WorkItems) map[string]any {
	sum := sumUsage(items)
	if len(sum) == 0 {
		return nil
	}
	res := make(map[string]any, len(sum))
	for k, v := range sum {
		res[k] = v
	}
	return res
}

func sumUsage(groups ...api.WorkItems) api.Usage {
	var all []api.Usage
	for _, items := range groups {
		for _, work := range items {
			all = append(all, work.Usage)
		}
	}
	return api.Usage{}.Add(all...)
}

func attemptsMetric(items api.WorkItems) map[string]any {
	started := 0
	total := 0
	lo := 0
	hi := 0
	for _, work := range items {
		n := workAttempts(&work)
		if n == 0 {
			continue
		}
		started++
		total += n
		if lo == 0 || n < lo {
			lo = n
		}
		hi = max(hi, n)
	}
	avg := 0.0
	if started > 0 {
		avg = float64(total) / float64(started)
	}
	return map[string]any{
		api.MetricTotal:   float64(total),
		api.MetricAverage: avg,
		api.MetricMin:     float64(lo),
		api.MetricMax:     float64(hi),
	}
}

func workAttempts(work *api.WorkState) int {
	if work.StartedAt.IsZero() {
		return 0
	}
	if !work.NextRetryAt.IsZero() {
		return work.RetryCount
	}
	return work.RetryCount + 1
}
