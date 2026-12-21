package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type (
	// PlanFeeds contains the Feeds of a plan by their ID
	PlanFeeds = Map[FeedID, PlanFeed]

	// PlanFeed is a Feed a plan folds into, with the planned Steps whose outputs it folds
	PlanFeed struct {
		Feed    *Feed         `json:"feed"`
		Sources Slice[StepID] `json:"sources,omitempty"`
	}

	// Feeds contains a map of Feeds by their ID
	Feeds = Map[FeedID, *Feed]

	// Feed folds settled values of its output Attributes from every Flow into one Catalog-wide
	// value that Steps read as an input
	Feed struct {
		Fold        *ScriptConfig `json:"fold"`
		ID          FeedID        `json:"id"`
		Name        Name          `json:"name"`
		Description string        `json:"description,omitempty"`
		Seed        string        `json:"seed"`
		Attributes  Slice[Name]   `json:"attributes"`
		SpaceID     SpaceID       `json:"space_id,omitempty"`
	}

	// FeedValues holds Feed values captured when a plan is created
	FeedValues = Map[FeedID, any]

	// FeedID uniquely identifies a Feed
	FeedID string

	feedHash struct {
		Fold       *ScriptConfig `json:"fold"`
		Seed       string        `json:"seed"`
		Attributes []Name        `json:"attributes"`
		SpaceID    SpaceID       `json:"space_id"`
	}
)

// FeedCurrent names the current value inside a fold script
const FeedCurrent = Name("feed")

var (
	ErrFeedIDEmpty           = errors.New("feed ID empty")
	ErrFeedIDInvalid         = errors.New("feed ID contains invalid characters")
	ErrFeedNameEmpty         = errors.New("feed name empty")
	ErrFeedSeedRequired      = errors.New("feed seed required")
	ErrFeedFoldEmpty         = errors.New("feed fold empty")
	ErrFeedAttributesEmpty   = errors.New("feed attributes empty")
	ErrFeedAttributeEmpty    = errors.New("feed attribute empty")
	ErrFeedAttributeReserved = errors.New("feed attribute uses reserved name")
	ErrFeedAttributeRepeated = errors.New("feed attribute repeated")
	ErrFeedAttributeUnknown  = errors.New("feed attribute is no Step output or metric")
	ErrFeedNotFound          = NewProblemError(ProblemNotFound, "feed not found")
	ErrFeedExists            = NewProblemError(ProblemExists, "feed exists")
	ErrInvalidFeed           = NewProblemError(ProblemInvalid, "invalid feed")
)

// Validate checks the definition's shape. The fold's syntax is left to the script registry, and
// the Space to the Catalog
func (f *Feed) Validate() error {
	if err := f.validateShape(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidFeed, err)
	}
	return nil
}

// Equal returns true if two definitions are equal
func (f *Feed) Equal(other *Feed) bool {
	if f == other {
		return true
	}
	if f == nil || other == nil {
		return false
	}
	return f.ID == other.ID && f.Name == other.Name &&
		f.Description == other.Description && f.Seed == other.Seed &&
		slices.Equal(f.Attributes, other.Attributes) &&
		f.SpaceID == other.SpaceID &&
		f.Fold.Equal(other.Fold)
}

// Version hashes the seed, fold, Attributes, and Space of a definition. The Attributes are sorted,
// so their order never starts a new value
func (f *Feed) Version() string {
	// The hash holds only strings, which always marshal
	data, _ := json.Marshal(feedHash{
		Seed:       f.Seed,
		Fold:       f.Fold,
		Attributes: slices.Sorted(slices.Values(f.Attributes)),
		SpaceID:    f.SpaceID,
	})
	return sha256Hex(string(data))
}

// SeedValue returns the parsed seed
func (f *Feed) SeedValue() (any, error) {
	var res any
	if err := json.Unmarshal([]byte(f.Seed), &res); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFeedSeedRequired, err)
	}
	return res, nil
}

// Folds reports whether a Step's outputs or metrics feed this Feed, given the Steps its Space
// selects
func (f *Feed) Folds(st *Step, selected []StepID) bool {
	if f.SpaceID != NoSpace && !slices.Contains(selected, st.ID) {
		return false
	}
	return f.acceptsOutput(st)
}

// Sanitized returns the definition, or a copy with its ID and Space ID sanitized
func (f *Feed) Sanitized() *Feed {
	if f == nil {
		return &Feed{}
	}
	id := SanitizeID(f.ID)
	spaceID := SanitizeID(f.SpaceID)
	if id == f.ID && spaceID == f.SpaceID {
		return f
	}
	res := util.MutableCopy(f)
	res.ID = id
	res.SpaceID = spaceID
	return res
}

func (f *Feed) acceptsOutput(st *Step) bool {
	return slices.ContainsFunc(f.Attributes, func(name Name) bool {
		attr, ok := st.Attributes[name]
		return ok && attr.IsProducer()
	})
}

func (f *Feed) validateShape() error {
	if f.ID == "" {
		return ErrFeedIDEmpty
	}
	if unsanitized(f.ID) {
		return ErrFeedIDInvalid
	}
	if f.Name == "" {
		return ErrFeedNameEmpty
	}
	if f.Seed == "" {
		return ErrFeedSeedRequired
	}
	if err := validateJSON(f.Seed); err != nil {
		return fmt.Errorf("%w: %w", ErrFeedSeedRequired, err)
	}
	if f.Fold == nil || f.Fold.Source == "" {
		return ErrFeedFoldEmpty
	}
	if err := validateExpression(f.Fold); err != nil {
		return fmt.Errorf("%w: fold", err)
	}
	return f.validateAttributes()
}

func (f *Feed) validateAttributes() error {
	if len(f.Attributes) == 0 {
		return ErrFeedAttributesEmpty
	}
	for i, name := range f.Attributes {
		if name == "" {
			return ErrFeedAttributeEmpty
		}
		if name == FeedCurrent {
			return fmt.Errorf("%w: %s", ErrFeedAttributeReserved, name)
		}
		if slices.Contains(f.Attributes[:i], name) {
			return fmt.Errorf("%w: %s", ErrFeedAttributeRepeated, name)
		}
	}
	return nil
}
