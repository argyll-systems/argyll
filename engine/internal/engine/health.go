package engine

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"

	"github.com/argyll-systems/timebox"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
	"github.com/argyll-systems/argyll/engine/pkg/plan"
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

// RefreshStepHealth records externally probed step health, derives script and flow step health from
// it, and persists whatever the engine can determine
func (e *Engine) RefreshStepHealth(probed map[api.StepID]api.HealthState) error {
	cat, err := e.GetCatalogState()
	if err != nil {
		return err
	}

	health := make(map[api.StepID]api.HealthState, len(cat.Steps))
	maps.Copy(health, probed)

	var errs []error
	for sid, st := range cat.Steps {
		if st.Type != api.StepTypeScript {
			continue
		}
		h, err := e.StepHealth(st)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		health[sid] = h
	}

	resolved := e.ResolveHealth(e.Matcher, &cat, health)
	for sid, st := range cat.Steps {
		h, ok := health[sid]
		if st.Type == api.StepTypeFlow {
			h, ok = resolved[sid]
		}
		if !ok {
			continue
		}
		if err := e.UpdateStepHealth(sid, h.Status, h.Error); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// GetStepHealth resolves cluster-wide health for a single registered step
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

// UpdateStepHealth updates the health status of a registered step, used primarily for tracking HTTP
// service availability and script errors
func (e *Engine) UpdateStepHealth(sid api.StepID, health api.HealthStatus, errMsg string) error {
	return e.engStore.Transact(func(t *timebox.Transaction) error {
		return updateStepHealth(
			storeTx{
				Engine:      e,
				Transaction: t,
			}, sid, health, errMsg,
		)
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
	for sid, step := range cat.Steps {
		resolved[sid] = resolver.resolve(step, api.NoSpace)
	}
	return resolved
}

// MergeNodeHealth reduces per-node step health into a cluster-wide worst-case view while preserving
// stable results
func MergeNodeHealth(cluster *api.ClusterState) map[api.StepID]api.HealthState {
	res := map[api.StepID]api.HealthState{}
	nodes := make([]string, 0, len(cluster.Nodes))
	for id := range cluster.Nodes {
		nodes = append(nodes, string(id))
	}
	sort.Strings(nodes)

	for _, rawNodeID := range nodes {
		nid := api.NodeID(rawNodeID)
		node := cluster.Nodes[nid]
		steps := make([]string, 0, len(node.Health))
		for sid := range node.Health {
			steps = append(steps, string(sid))
		}
		sort.Strings(steps)

		for _, rawStepID := range steps {
			sid := api.StepID(rawStepID)
			curr, seen := res[sid]
			res[sid] = mergeHealthState(mergeHealthStateArgs{
				nodeID: nid,
				curr:   curr,
				seen:   seen,
				next:   node.Health[sid],
			})
		}
	}

	return res
}

func (e *Engine) canDispatchLocally(st *api.Step) bool {
	if st.Type == api.StepTypeFlow {
		return true
	}
	if h, ok := e.getLocalHealth(st.ID); ok {
		return h.Status != api.HealthUnhealthy
	}
	return true
}

func (e *Engine) loadLocalHealth() error {
	st, err := e.clusterExec.Get(events.ClusterKey)
	if err != nil {
		return err
	}
	st = e.withConfiguredNodes(st)

	node := st.Nodes[e.LocalNodeID()]
	h := map[api.StepID]api.HealthState{}
	maps.Copy(h, node.Health)

	e.healthMu.Lock()
	e.health = h
	e.healthMu.Unlock()
	return nil
}

func (e *Engine) getLocalHealth(sid api.StepID) (api.HealthState, bool) {
	e.healthMu.RLock()
	defer e.healthMu.RUnlock()

	h, ok := e.health[sid]
	return h, ok
}

func (e *Engine) setLocalHealth(sid api.StepID, h api.HealthState) {
	e.healthMu.Lock()
	defer e.healthMu.Unlock()

	e.health[sid] = h
}

func (r *healthResolver) resolve(step *api.Step, space api.SpaceID) api.HealthState {
	if step.Flow != nil && step.Flow.SpaceID != api.NoSpace {
		space = step.Flow.SpaceID
	}
	key := healthKey{
		step:  step.ID,
		space: space,
	}
	if h, ok := r.cache[key]; ok {
		return h
	}
	h := r.computeHealth(step, space)
	r.cache[key] = h
	return h
}

func (r *healthResolver) computeHealth(step *api.Step, space api.SpaceID) api.HealthState {
	sid := step.ID
	inherited := step.Flow != nil && step.Flow.SpaceID == api.NoSpace && space != api.NoSpace
	if base, ok := r.base[sid]; ok && !inherited && base.Status != api.HealthUnknown {
		return base
	}

	if r.visiting.Contains(sid) {
		return api.HealthState{
			Status: api.HealthUnknown,
			Error:  fmt.Sprintf("flow health cycle at step %s", sid),
		}
	}

	children, err := r.engine.steps.Children(step)
	if err != nil {
		return api.HealthState{
			Status: api.HealthUnknown,
			Error:  err.Error(),
		}
	}
	if children == nil {
		return r.resolveStepHealth(step, sid)
	}

	r.visiting.Add(sid)
	defer r.visiting.Remove(sid)

	steps, err := r.planChildren(step, children, space)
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
			return flowStepHealth(id, &h)
		}
		if h.Status == api.HealthUnknown && h.Error != "" && unknown == nil {
			u := flowStepHealth(id, &h)
			unknown = &u
		}
	}

	if unknown != nil {
		return *unknown
	}

	return api.HealthState{Status: api.HealthHealthy}
}

func (r *healthResolver) resolveStepHealth(st *api.Step, sid api.StepID) api.HealthState {
	if h, ok := r.base[sid]; ok {
		if h.Status != api.HealthUnknown || h.Error != "" {
			return h
		}
	}
	h, err := r.engine.steps.Health(st)
	if err != nil {
		return api.HealthState{
			Status: api.HealthUnknown,
			Error:  err.Error(),
		}
	}
	return h
}

// updateStepHealth records the step's health on the cluster aggregate in tx, so a catalog change
// and the health it implies commit together
func updateStepHealth(tx storeTx, sid api.StepID, health api.HealthStatus, errMsg string) error {
	nid := tx.LocalNodeID()

	_, err := tx.Exec(tx.clusterExec, events.ClusterKey,
		func(st api.ClusterState, ag *ClusterAggregator) error {
			node := st.Nodes[nid]
			if h, ok := node.Health[sid]; ok {
				if h.Status == health && h.Error == errMsg {
					return nil
				}
			}

			ag.OnSuccess(func(api.ClusterState, []*timebox.Event) {
				tx.setLocalHealth(sid, api.HealthState{
					Status: health,
					Error:  errMsg,
				})
			})

			return events.Raise(ag, api.EventTypeStepHealthChanged,
				api.StepHealthChangedEvent{
					NodeID: nid,
					StepID: sid,
					Status: health,
					Error:  errMsg,
				},
			)
		},
	)
	return err
}

func flowStepHealth(sid api.StepID, h *api.HealthState) api.HealthState {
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

type mergeHealthStateArgs struct {
	nodeID api.NodeID
	curr   api.HealthState
	seen   bool
	next   api.HealthState
}

func mergeHealthState(args mergeHealthStateArgs) api.HealthState {
	curr := args.curr
	norm := api.HealthState{
		Status: args.next.Status,
		Error: annotateHealthError(healthErrorArgs{
			nodeID: string(args.nodeID),
			errMsg: args.next.Error,
		}),
	}
	if !args.seen {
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

type healthErrorArgs struct {
	nodeID string
	errMsg string
}

func annotateHealthError(args healthErrorArgs) string {
	if args.errMsg == "" {
		return ""
	}
	return fmt.Sprintf("node %s: %s", args.nodeID, args.errMsg)
}

func healthRank(st api.HealthStatus) int {
	switch st {
	case api.HealthUnhealthy:
		return 2
	case api.HealthUnknown:
		return 1
	default:
		return 0
	}
}
