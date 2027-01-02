package engine

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/argyll-systems/timebox"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
	"github.com/argyll-systems/argyll/engine/pkg/plan"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
	"github.com/argyll-systems/argyll/engine/pkg/step"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type (
	healthResolver struct {
		engine       *Engine
		base         map[api.StepID]api.HealthState
		cache        map[healthKey]api.HealthState
		visiting     util.Set[api.StepID]
		planChildren func(*api.Step, *api.Goals, api.SpaceID) (api.Steps, error)
	}

	healthKey struct {
		step  api.StepID
		space api.SpaceID
	}
)

const (
	healthyRank = iota
	unknownRank
	unhealthyRank
)

// MergeNodeHealth takes the worst health per Step, breaking ties by node ID
func MergeNodeHealth(cluster *api.ClusterState) map[api.StepID]api.HealthState {
	res := map[api.StepID]api.HealthState{}
	for _, nid := range slices.Sorted(maps.Keys(cluster.Nodes)) {
		for sid, next := range cluster.Nodes[nid].Health {
			curr, ok := res[sid]
			res[sid] = mergeHealthState(nid, curr, ok, next)
		}
	}

	return res
}

// CheckStepHealth checks each registered Step's Resource once, then publishes the Step health that
// changed on this node
func (e *Engine) CheckStepHealth(ctx context.Context) error {
	cat, err := e.GetCatalogState()
	if err != nil {
		return err
	}
	checks := map[step.ResourceID]step.CheckFunc{}
	for _, st := range cat.Steps {
		res, err := e.steps.Resource(st)
		if err != nil {
			return err
		}
		if res.Check != nil {
			checks[res.ID] = res.Check
		}
	}

	checked := make(map[step.ResourceID]api.HealthState, len(checks))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for id, check := range checks {
		wg.Go(func() {
			h := check(ctx)
			mu.Lock()
			defer mu.Unlock()
			checked[id] = h
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	return e.RefreshStepHealth(checked)
}

// RefreshStepHealth records this node's Resource checks and publishes the Step health that changed
func (e *Engine) RefreshStepHealth(checked map[step.ResourceID]api.HealthState) error {
	if err := e.refreshResources(checked); err != nil {
		return err
	}
	return e.settleHealth(func(tx *catalogTx) (bool, error) {
		cat := tx.ag.Value()
		cluster, err := tx.clusterState()
		if err != nil {
			return false, err
		}
		base := make(map[api.StepID]api.HealthState, len(cat.Steps))
		maps.Copy(base, cluster.Nodes[tx.LocalNodeID()].Health)
		for sid, st := range cat.Steps {
			h, err := tx.localHealth(st)
			if err != nil {
				return false, err
			}
			if h.Status != api.HealthUnknown {
				base[sid] = h
			}
		}
		resolved := tx.ResolveHealth(tx.Matcher, &cat, base)
		changed := false
		for sid, st := range cat.Steps {
			h, ok := base[sid]
			if st.Type == api.StepTypeFlow {
				h, ok = resolved[sid]
			}
			if !ok {
				continue
			}
			set, err := tx.setStepHealth(tx.LocalNodeID(), sid, h)
			if err != nil {
				return false, err
			}
			changed = changed || set
		}
		return changed, nil
	})
}

// GetStepHealth resolves cluster-wide health for a single registered Step
func (e *Engine) GetStepHealth(sid api.StepID) (api.HealthState, error) {
	cat, err := e.GetCatalogState()
	if err != nil {
		return api.HealthState{}, err
	}
	cluster, err := e.GetClusterState()
	if err != nil {
		return api.HealthState{}, err
	}

	merged := e.ResolveHealth(e.Matcher, &cat, MergeNodeHealth(&cluster))
	h, ok := merged[sid]
	if !ok {
		return api.HealthState{}, fmt.Errorf("%w: %s", api.ErrStepNotFound, sid)
	}
	return h, nil
}

// UpdateStepHealth records a direct report on a Step's Resource. A Flow Step gets its health from
// its children
func (e *Engine) UpdateStepHealth(sid api.StepID, health api.HealthStatus, errMsg string) error {
	h := api.HealthState{
		Status: health,
		Error:  errMsg,
	}
	return e.catalogTx(func(tx *catalogTx) error {
		st, ok := tx.ag.Value().Steps[sid]
		if !ok {
			_, err := tx.setStepHealth(tx.LocalNodeID(), sid, h)
			return err
		}
		if st.Type == api.StepTypeFlow {
			return fmt.Errorf("%w: flow step %s gets its health from its children",
				api.ErrInvalidStepType, sid)
		}
		return tx.reportHealth(st, h)
	})
}

// ResolveHealth derives Flow health from the Steps whose gates allow them to run
func (e *Engine) ResolveHealth(
	match api.Matcher, cat *api.CatalogState, base map[api.StepID]api.HealthState,
) map[api.StepID]api.HealthState {
	resolver := &healthResolver{
		engine:   e,
		base:     base,
		cache:    map[healthKey]api.HealthState{},
		visiting: util.Set[api.StepID]{},
		planChildren: plan.NewHealthPlanner(&plan.Request{
			Catalog:   *cat,
			Steps:     cat.Steps,
			Match:     match,
			FeedValue: e.feedValue,
		}),
	}

	resolved := make(map[api.StepID]api.HealthState, len(cat.Steps))
	for sid, st := range cat.Steps {
		resolved[sid] = resolver.resolve(st, api.NoSpace)
	}
	return resolved
}

func (e *Engine) refreshResources(checked map[step.ResourceID]api.HealthState) error {
	for {
		cat, seq, err := e.GetCatalogStateSeq()
		if err != nil {
			return err
		}
		used := util.Set[step.ResourceID]{}
		for _, st := range cat.Steps {
			res, err := e.steps.Resource(st)
			if err != nil {
				return err
			}
			used.Add(res.ID)
		}
		refreshed, err := e.health.refresh(checked, used, func() (bool, error) {
			_, next, err := e.GetCatalogStateSeq()
			return next == seq, err
		})
		if err != nil || refreshed {
			return err
		}
	}
}

func (e *Engine) canDispatchLocally(st *api.Step) (bool, error) {
	h, err := e.localHealth(st)
	if err != nil {
		return false, err
	}
	return policy.CanDispatchLocally(st.Type, h.Status), nil
}

// localHealth returns the handler's own judgment of a Step, or else the last check or direct report
// of its Resource on this node
func (e *Engine) localHealth(st *api.Step) (api.HealthState, error) {
	res, err := e.steps.Resource(st)
	if err != nil {
		return api.HealthState{}, err
	}
	h, err := e.steps.Health(st, e.health.recentRuns(res.ID))
	if err == nil && h.Status != api.HealthUnknown {
		return h, nil
	}
	if h, ok := e.health.state(res.ID); ok {
		return h, nil
	}
	return api.HealthState{Status: api.HealthUnknown}, nil
}

// restoreStepHealth resumes from the health this node last published
func (e *Engine) restoreStepHealth() error {
	cat, err := e.GetCatalogState()
	if err != nil {
		return err
	}
	cluster, err := e.GetClusterState()
	if err != nil {
		return err
	}
	published := cluster.Nodes[e.LocalNodeID()].Health
	for sid, st := range cat.Steps {
		h, ok := published[sid]
		if !ok || h.Status == api.HealthUnknown {
			continue
		}
		res, err := e.steps.Resource(st)
		if err != nil {
			return err
		}
		e.health.report(res.ID, h)
	}
	return e.RefreshStepHealth(nil)
}

// reportStepHealth records health observed while running a Step, if its Resource is still in use
func (e *Engine) reportStepHealth(st *api.Step, h api.HealthState) error {
	return e.catalogTx(func(tx *catalogTx) error {
		return tx.reportHealth(st, h)
	})
}

// recordRun counts a run of a Resource in use, then publishes any health it changes
func (e *Engine) recordRun(st *api.Step, failed bool) error {
	res, err := e.steps.Resource(st)
	if err != nil {
		return err
	}
	cat, err := e.GetCatalogState()
	if err != nil {
		return err
	}
	current, err := e.resourceUser(cat.Steps, st.ID, res.ID)
	if err != nil || current == nil {
		return err
	}
	e.health.countRun(res.ID, failed)
	return e.settleHealth(func(tx *catalogTx) (bool, error) {
		h, err := tx.localHealth(current)
		if err != nil || h.Status == api.HealthUnknown {
			return false, err
		}
		cluster, err := tx.clusterState()
		if err != nil {
			return false, err
		}
		last, ok := tx.health.state(res.ID)
		agreed := !ok || last == h
		if agreed && cluster.Nodes[tx.LocalNodeID()].Health[current.ID] == h {
			return false, nil
		}
		return tx.publishResourceHealth(res.ID, h)
	})
}

// resourceUser finds a registered Step that still uses the planned Step's Resource
func (e *Engine) resourceUser(
	steps api.Steps, sid api.StepID, id step.ResourceID,
) (*api.Step, error) {
	if st, ok := steps[sid]; ok {
		res, err := e.steps.Resource(st)
		if err != nil {
			return nil, err
		}
		if res.ID == id {
			return st, nil
		}
	}
	for _, st := range steps {
		res, err := e.steps.Resource(st)
		if err != nil {
			return nil, err
		}
		if res.ID == id {
			return st, nil
		}
	}
	return nil, nil
}

// settleHealth repeats fn until it changes nothing, since scripts can run while a change commits
func (e *Engine) settleHealth(fn func(*catalogTx) (bool, error)) error {
	for {
		changed := false
		err := e.catalogTx(func(tx *catalogTx) error {
			var err error
			changed, err = fn(tx)
			return err
		})
		if err != nil || !changed {
			return err
		}
	}
}

func (r *healthResolver) resolve(st *api.Step, space api.SpaceID) api.HealthState {
	if st.Flow != nil && st.Flow.SpaceID != api.NoSpace {
		space = st.Flow.SpaceID
	}
	key := healthKey{
		step:  st.ID,
		space: space,
	}
	if h, ok := r.cache[key]; ok {
		return h
	}
	h := r.computeHealth(st, space)
	r.cache[key] = h
	return h
}

func (r *healthResolver) computeHealth(st *api.Step, space api.SpaceID) api.HealthState {
	sid := st.ID
	h, ok := r.base[sid]
	if ok && st.Type != api.StepTypeFlow && h.Status != api.HealthUnknown {
		return h
	}

	if r.visiting.Contains(sid) {
		return api.HealthState{
			Status: api.HealthUnknown,
			Error:  fmt.Sprintf("flow health cycle at step %s", sid),
		}
	}

	children, err := r.engine.steps.Children(st)
	if err != nil {
		return api.HealthState{
			Status: api.HealthUnknown,
			Error:  err.Error(),
		}
	}
	if children == nil {
		return r.resolveStepHealth(st, sid)
	}

	r.visiting.Add(sid)
	defer r.visiting.Remove(sid)

	steps, err := r.planChildren(st, children, space)
	if err != nil {
		return api.HealthState{
			Status: api.HealthUnknown,
			Error:  fmt.Sprintf("flow preview failed for %s: %v", sid, err),
		}
	}

	// keep scanning after an unknown: a later unhealthy child outranks it
	var unknown *api.HealthState
	for _, id := range slices.Sorted(maps.Keys(steps)) {
		h := r.resolve(steps[id], space)
		if h.Status == api.HealthUnhealthy {
			return flowStepHealth(id, h)
		}
		if h.Status == api.HealthUnknown && h.Error != "" && unknown == nil {
			u := flowStepHealth(id, h)
			unknown = &u
		}
	}

	if unknown != nil {
		return *unknown
	}

	return api.HealthState{Status: api.HealthHealthy}
}

func (r *healthResolver) resolveStepHealth(st *api.Step, sid api.StepID) api.HealthState {
	unknown := api.HealthState{Status: api.HealthUnknown}
	if h, ok := r.base[sid]; ok && h != unknown {
		return h
	}
	h, err := r.engine.steps.Health(st, step.Runs{})
	if err != nil {
		return api.HealthState{
			Status: api.HealthUnknown,
			Error:  err.Error(),
		}
	}
	return h
}

func (tx *catalogTx) reportHealth(st *api.Step, h api.HealthState) error {
	res, err := tx.steps.Resource(st)
	if err != nil {
		return err
	}
	_, err = tx.publishResourceHealth(res.ID, h)
	return err
}

func (tx *catalogTx) publishResourceHealth(id step.ResourceID, h api.HealthState) (bool, error) {
	used := false
	changed := false
	for sid, st := range tx.ag.Value().Steps {
		res, err := tx.steps.Resource(st)
		if err != nil {
			return false, err
		}
		if res.ID != id {
			continue
		}
		used = true
		set, err := tx.setStepHealth(tx.LocalNodeID(), sid, h)
		if err != nil {
			return false, err
		}
		changed = changed || set
	}
	if used {
		tx.ag.OnSuccess(func(api.CatalogState, []*timebox.Event) {
			tx.health.report(id, h)
		})
	}
	return changed, nil
}

func (tx storeTx) clusterState() (api.ClusterState, error) {
	return tx.Exec(
		tx.clusterExec, events.ClusterKey, func(api.ClusterState, *ClusterAggregator) error {
			return nil
		},
	)
}

// resetStepHealth publishes what this node knows of a Step's new Resource, and its initial health
// on every other node that recorded the earlier one's
func (tx storeTx) resetStepHealth(st *api.Step) error {
	local, err := tx.localHealth(st)
	if err != nil {
		return err
	}
	if _, err := tx.setStepHealth(tx.LocalNodeID(), st.ID, local); err != nil {
		return err
	}
	h, err := tx.steps.Health(st, step.Runs{})
	if err != nil {
		return err
	}
	cluster, err := tx.clusterState()
	if err != nil {
		return err
	}
	for nid, node := range cluster.Nodes {
		if _, ok := node.Health[st.ID]; !ok || nid == tx.LocalNodeID() {
			continue
		}
		if _, err := tx.setStepHealth(nid, st.ID, h); err != nil {
			return err
		}
	}
	return nil
}

// setStepHealth records a Step's health on a node within tx, reporting whether it changed
func (tx storeTx) setStepHealth(nid api.NodeID, sid api.StepID, h api.HealthState) (bool, error) {
	changed := false
	_, err := tx.Exec(tx.clusterExec, events.ClusterKey,
		func(st api.ClusterState, ag *ClusterAggregator) error {
			if old, ok := st.Nodes[nid].Health[sid]; ok && old == h {
				return nil
			}
			changed = true
			return events.Raise(ag, api.EventTypeStepHealthChanged,
				api.StepHealthChangedEvent{
					NodeID: nid,
					StepID: sid,
					Status: h.Status,
					Error:  h.Error,
				},
			)
		},
	)
	return changed, err
}

func flowStepHealth(sid api.StepID, h api.HealthState) api.HealthState {
	switch h.Status {
	case api.HealthUnhealthy:
		if h.Error == "" {
			return api.HealthState{
				Status: api.HealthUnhealthy,
				Error:  fmt.Sprintf("step %s unhealthy", sid),
			}
		}
		return api.HealthState{
			Status: api.HealthUnhealthy,
			Error:  fmt.Sprintf("step %s: %s", sid, h.Error),
		}
	case api.HealthUnknown:
		if h.Error == "" {
			return api.HealthState{
				Status: api.HealthUnknown,
				Error:  fmt.Sprintf("step %s health unknown", sid),
			}
		}
		return api.HealthState{
			Status: api.HealthUnknown,
			Error:  fmt.Sprintf("step %s: %s", sid, h.Error),
		}
	default:
		return api.HealthState{Status: api.HealthHealthy}
	}
}

func mergeHealthState(
	nid api.NodeID, curr api.HealthState, seen bool, next api.HealthState,
) api.HealthState {
	norm := api.HealthState{
		Status: next.Status,
		Error:  annotateHealthError(nid, next.Error),
	}
	if !seen {
		return norm
	}

	if healthRank(norm.Status) > healthRank(curr.Status) {
		return norm
	}
	if healthRank(norm.Status) < healthRank(curr.Status) {
		return curr
	}
	if curr.Error == "" && norm.Error != "" {
		return norm
	}
	return curr
}

func annotateHealthError(nid api.NodeID, errMsg string) string {
	if errMsg == "" {
		return ""
	}
	return fmt.Sprintf("node %s: %s", nid, errMsg)
}

func healthRank(st api.HealthStatus) int {
	switch st {
	case api.HealthUnhealthy:
		return unhealthyRank
	case api.HealthUnknown:
		return unknownRank
	default:
		return healthyRank
	}
}
