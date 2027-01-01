package engine

import (
	"fmt"
	"maps"
	"slices"
	"sort"

	"github.com/argyll-systems/timebox"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/events"
	"github.com/argyll-systems/argyll/engine/pkg/plan"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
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

// MergeNodeHealth reduces per-node Step health into a cluster-wide worst-case view while preserving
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

// RefreshStepHealth records the health of Steps probed from the given catalog, derives script and
// Flow Step health from it, and persists whatever the engine can determine
func (e *Engine) RefreshStepHealth(
	from *api.CatalogState, probed map[api.StepID]api.HealthState,
) error {
	return e.settleHealth(func(tx *catalogTx) (bool, error) {
		cat := tx.ag.Value()
		health := make(map[api.StepID]api.HealthState, len(cat.Steps))
		for sid, h := range probed {
			if from.Revisions[sid] == cat.Revisions[sid] {
				health[sid] = h
			}
		}
		for sid, st := range cat.Steps {
			if st.Type == api.StepTypeScript {
				health[sid] = tx.scriptHealth(sid, cat.Revisions[sid])
			}
		}

		changed := false
		resolved := tx.ResolveHealth(tx.Matcher, &cat, health)
		for sid, st := range cat.Steps {
			h, ok := health[sid]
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

// UpdateStepHealth updates the health status of a registered Step, used primarily for tracking HTTP
// service availability and script errors
func (e *Engine) UpdateStepHealth(sid api.StepID, health api.HealthStatus, errMsg string) error {
	return e.engStore.Transact(func(t *timebox.Transaction) error {
		tx := storeTx{
			Engine:      e,
			Transaction: t,
		}
		_, err := tx.setStepHealth(e.LocalNodeID(), sid, api.HealthState{
			Status: health,
			Error:  errMsg,
		})
		return err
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

// canDispatchLocally applies this node's health to the registered definition alone, since an older
// Flow may run another
func (e *Engine) canDispatchLocally(st *api.Step) (bool, error) {
	if policy.CanDispatchLocally(st.Type, api.HealthUnhealthy) {
		return true, nil
	}
	cluster, err := e.GetClusterState()
	if err != nil {
		return false, err
	}
	h := cluster.Nodes[e.LocalNodeID()].Health[st.ID]
	if policy.CanDispatchLocally(st.Type, h.Status) {
		return true, nil
	}
	cat, err := e.GetCatalogState()
	return err == nil && !cat.Steps[st.ID].Equal(st), err
}

// reportStepHealth records health observed while running a definition, if it is still registered
func (e *Engine) reportStepHealth(st *api.Step, h api.HealthState) error {
	return e.catalogTx(func(tx *catalogTx) error {
		if !tx.ag.Value().Steps[st.ID].Equal(st) {
			return nil
		}
		_, err := tx.setStepHealth(tx.LocalNodeID(), st.ID, h)
		return err
	})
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

// resetStepHealth gives a new definition its initial health on this node and on every node that
// recorded an earlier one's
func (tx storeTx) resetStepHealth(st *api.Step) error {
	h, err := tx.steps.Health(st)
	if err != nil {
		return err
	}
	cluster, err := tx.Exec(tx.clusterExec, events.ClusterKey,
		func(api.ClusterState, *ClusterAggregator) error { return nil },
	)
	if err != nil {
		return err
	}
	nodes := util.SetOf(tx.LocalNodeID())
	for nid, node := range cluster.Nodes {
		if _, ok := node.Health[st.ID]; ok {
			nodes.Add(nid)
		}
	}
	for nid := range nodes {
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
