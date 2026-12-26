package flow

import (
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/util/call"
)

type (
	// Options contains optional parameters for starting a Flow
	Options struct {
		Metadata api.Metadata
		Tags     api.Tags
	}

	// Applier mutates the Options a Flow starts with
	Applier = call.Applier[*Options]
)

// Defaults returns an Options instance with defaults applied
var Defaults = call.Defaults(func() *Options {
	return &Options{
		Metadata: api.Metadata{},
		Tags:     api.Tags{},
	}
})

// WithMetadata sets the Flow metadata
func WithMetadata(meta api.Metadata) Applier {
	return func(opt *Options) {
		opt.Metadata = meta
	}
}

// WithParent annotates Flow metadata with the parent Work Item context
func WithParent(parent api.FlowStep, tkn api.Token) Applier {
	return func(opt *Options) {
		opt.Metadata = opt.Metadata.Apply(api.Metadata{
			api.MetaParentFlowID:    parent.FlowID,
			api.MetaParentStepID:    parent.StepID,
			api.MetaParentWorkToken: tkn,
		})
	}
}

// WithTags sets the Flow tags
func WithTags(tags api.Tags) Applier {
	return func(opt *Options) {
		opt.Tags = tags
	}
}
