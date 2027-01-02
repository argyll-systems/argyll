package step

import (
	"context"
	"fmt"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

type (
	// Resource is what a Step's health belongs to, shared by every Step naming the same ID
	Resource struct {
		Check CheckFunc
		ID    ResourceID
	}

	// CheckFunc performs the I/O that finds out whether a Resource is healthy
	CheckFunc func(context.Context) api.HealthState

	// ResourceID names a Resource as a URL or a URN
	ResourceID string

	// Runs counts the recent runs of a Resource on one node
	Runs struct {
		Failed float64
		Total  int
	}
)

const (
	resTemplate = "urn:argyll:%s:%s"
	maxRuns     = 20
)

// HashResource names a Resource by the hash of a Step's behavior
func HashResource(st *api.Step) (Resource, error) {
	key, err := st.HashKey()
	if err != nil {
		return Resource{}, err
	}
	return Resource{ID: ResourceID(fmt.Sprintf(resTemplate, st.Type, key))}, nil
}

// Add counts another run. It halves both counts at the limit, keeping fractions, so recent runs
// outweigh older ones without changing the failure rate
func (r Runs) Add(failed bool) Runs {
	r.Total++
	if failed {
		r.Failed++
	}
	if r.Total == maxRuns {
		r.Total /= 2
		r.Failed /= 2
	}
	return r
}
