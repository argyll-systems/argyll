package argyll

import (
	"context"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/flow"
)

type (
	// Engine runs Flows inside an embedding application. New opens the stores it runs on and Stop
	// closes them
	Engine interface {
		Steps
		Spaces
		Feeds
		Flows
		Work

		// Start begins scheduling work and recovers interrupted Flows
		Start() error

		// Stop shuts the engine down and closes the stores New opened
		Stop() error

		// GetCatalogState returns the registered Steps, Spaces, and Attributes
		GetCatalogState() (api.CatalogState, error)
	}

	// Steps registers what the engine can run and reports how it is faring
	Steps interface {
		// ListSteps returns every registered Step
		ListSteps() ([]*api.Step, error)

		// RegisterStep adds a Step to the catalog
		RegisterStep(*api.Step) error

		// RegisterSteps adds several Steps in one transaction, so a conflict among them leaves the
		// catalog as it was
		RegisterSteps(...*api.Step) error

		// UpdateStep replaces an existing Step's registration
		UpdateStep(*api.Step) error

		// UnregisterStep removes a Step from the catalog
		UnregisterStep(api.StepID) error

		// GetStepHealth resolves cluster-wide health for a single Step
		GetStepHealth(api.StepID) (api.HealthState, error)

		// UpdateStepHealth records a Step's health. Flow Steps reject direct reports
		UpdateStepHealth(sid api.StepID, health api.HealthStatus, errMsg string) error

		// CheckStepHealth checks the Resources registered Steps depend on, once each, and records
		// the results. Call it periodically to keep them current
		CheckStepHealth(context.Context) error
	}

	// Spaces scopes the catalog to the Steps a Flow may plan over
	Spaces interface {
		// ListSpaces returns every planning Space
		ListSpaces() ([]api.Space, error)

		// RegisterSpace adds a planning Space to the catalog
		RegisterSpace(api.Space) error

		// UpdateSpace replaces an existing Space's definition
		UpdateSpace(api.Space) error

		// UnregisterSpace removes a planning Space
		UnregisterSpace(api.SpaceID) error

		// PreviewSpace normalizes an unsaved Space and reports what it selects
		PreviewSpace(api.Space) (api.SpacePreviewResponse, error)
	}

	// Feeds folds settled Step outputs into Catalog-wide values
	Feeds interface {
		// ListFeeds returns every registered Feed
		ListFeeds() ([]*api.Feed, error)

		// RegisterFeed adds a Feed to the catalog
		RegisterFeed(*api.Feed) error

		// UpdateFeed replaces an existing Feed's definition
		UpdateFeed(*api.Feed) error

		// UnregisterFeed removes a Feed
		UnregisterFeed(api.FeedID) error

		// GetFeed returns a Feed definition and its current value
		GetFeed(api.FeedID) (api.FeedResponse, error)
	}

	// Flows plans work and starts and reports on the Flows that run it
	Flows interface {
		// StartFlow validates a request, plans it, and starts the Flow. If the Flow already exists,
		// it succeeds when the Goals and init match, and returns ErrFlowExists when they don't
		StartFlow(api.CreateFlowRequest) error

		// CreatePlan builds the Execution Plan StartPlan runs, init included, over the current
		// catalog, narrowed to a Space when one is named
		CreatePlan(api.ExecutionPlanRequest) (*api.ExecutionPlan, error)

		// ValidatePlan checks a supplied plan tree, including its Steps, Schemas, and Feed Folds,
		// before runtime inputs are bound
		ValidatePlan(*api.ExecutionPlan) error

		// StartPlan runs a trusted plan and checks required inputs at startup. Call ValidatePlan
		// first for plans supplied by other callers
		StartPlan(api.FlowID, *api.ExecutionPlan, ...flow.Applier) error

		// ListFlows returns one page of all root Flow summaries, resuming at a cursor from a prior
		// page
		ListFlows(cursor string, limit int) (*api.QueryFlowsResponse, error)

		// QueryFlows returns Flow summaries matching the request's filters
		QueryFlows(*api.QueryFlowsRequest) (*api.QueryFlowsResponse, error)

		// GetFlowState returns a Flow's complete execution state
		GetFlowState(api.FlowID) (api.FlowState, error)

		// GetFlowStatus returns only a Flow's status
		GetFlowStatus(api.FlowID) (api.FlowStatus, error)
	}

	// Work is how a Step reports the outcome of what it was asked to do
	Work interface {
		// CompleteWork records a Work Item's successful outputs and the usage its attempt reported
		CompleteWork(api.FlowStep, api.Attempt, api.Args, api.Usage) error

		// RetryWork records the current attempt's failure for its retry settings to try again
		RetryWork(api.FlowStep, api.Attempt, error, api.Usage) error

		// FailWork records a Work Item's permanent failure
		FailWork(api.FlowStep, api.Attempt, error, api.Usage) error

		// CompleteCompensation records a compensation as completed
		CompleteCompensation(api.FlowStep, api.Token) error

		// FailCompensation records a compensation as permanently failed
		FailCompensation(fs api.FlowStep, tkn api.Token, errMsg string) error
	}
)
