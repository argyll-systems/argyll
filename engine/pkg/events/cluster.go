package events

import (
	"github.com/argyll-systems/timebox"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

// ClusterPrefix is the aggregate type of the cluster
const ClusterPrefix = "cluster"

var (
	// ClusterKey is the aggregate ID of the cluster
	ClusterKey = timebox.NewAggregateType(ClusterPrefix)

	// ClusterAppliers contains the event applier functions for cluster events
	ClusterAppliers = makeClusterAppliers()
)

// NewClusterState creates an empty cluster state with initialized maps
func NewClusterState() api.ClusterState {
	return api.ClusterState{
		Nodes: map[api.NodeID]api.NodeState{},
	}
}

// IsClusterEvent returns true if the event is for the cluster aggregate
func IsClusterEvent(ev *timebox.Event) bool {
	return IsClusterEventID(ev.AggregateID)
}

// IsClusterEventID returns true if the ID is for the cluster aggregate
func IsClusterEventID(id timebox.AggregateID) bool {
	return id == ClusterKey
}

func makeClusterAppliers() timebox.Appliers[api.ClusterState] {
	return MakeAppliers(map[api.EventType]timebox.Applier[api.ClusterState]{
		api.EventTypeStepHealthChanged: timebox.MakeApplier(stepHealthChanged),
	})
}

func stepHealthChanged(
	st api.ClusterState, ev *timebox.Event, data api.StepHealthChangedEvent,
) api.ClusterState {
	node := st.Nodes[data.NodeID]
	node = node.
		SetLastSeen(ev.Timestamp).
		SetHealth(data.StepID, api.HealthState{
			Status: data.Status,
			Error:  data.Error,
		})

	return st.SetNode(data.NodeID, node).SetLastUpdated(ev.Timestamp)
}
