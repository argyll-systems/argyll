package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"

	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type (
	// AttributeSpecs maps Attribute names to their specifications
	AttributeSpecs Map[Name, *AttributeSpec]

	// AttributeSpec defines the specification for a Step Attribute
	AttributeSpec struct {
		Required    *RequiredConfig `json:"required,omitempty"`
		Optional    *OptionalConfig `json:"optional,omitempty"`
		Const       *ConstConfig    `json:"const,omitempty"`
		Meta        *MetaConfig     `json:"meta,omitempty"`
		Feed        *FeedConfig     `json:"feed,omitempty"`
		Output      *OutputConfig   `json:"output,omitempty"`
		Metric      *MetricConfig   `json:"metric,omitempty"`
		Match       *ScriptConfig   `json:"match,omitempty"`
		Role        AttributeRole   `json:"role"`
		Compensated bool            `json:"compensated,omitempty"`
	}

	// RequiredConfig configures a required input Attribute
	RequiredConfig struct {
		Mapping *MappingConfig `json:"mapping,omitempty"`
		Collect InputCollect   `json:"collect,omitempty"`
		ForEach bool           `json:"for_each,omitempty"`
	}

	// OptionalConfig configures an optional input Attribute
	OptionalConfig struct {
		Mapping  *MappingConfig `json:"mapping,omitempty"`
		Collect  InputCollect   `json:"collect,omitempty"`
		Default  string         `json:"default,omitempty"`
		Deadline int64          `json:"deadline,omitempty"`
		ForEach  bool           `json:"for_each,omitempty"`
	}

	// ConstConfig carries the fixed value for a const Attribute
	ConstConfig struct {
		Value string `json:"value"`
	}

	// MetaConfig carries the metadata key for a meta Attribute
	MetaConfig struct {
		Key string `json:"key"`
	}

	// FeedConfig names the Feed a Feed Attribute reads
	FeedConfig struct {
		ID FeedID `json:"id"`
	}

	// OutputConfig configures an output Attribute
	OutputConfig struct {
		Mapping *MappingConfig `json:"mapping,omitempty"`
	}

	// MetricConfig selects, from the Metrics the engine measures of a Step's finished work, the
	// value a Metric Attribute carries
	MetricConfig struct {
		Selector *ScriptConfig `json:"selector"`
	}

	// MappingConfig defines parameter name mapping and value transformation
	MappingConfig struct {
		Selector *ScriptConfig `json:"selector,omitempty"`
		Name     string        `json:"name,omitempty"`
	}

	// AttributeRole defines how a Step uses an Attribute: as a required, optional, const, meta, or
	// Feed input, or as an output or Metric
	AttributeRole string

	// InputCollect defines how an input collects upstream provider outputs
	InputCollect string
)

// Roles an Attribute can take
const (
	RoleRequired AttributeRole = "required"
	RoleOptional AttributeRole = "optional"
	RoleConst    AttributeRole = "const"
	RoleMeta     AttributeRole = "meta"
	RoleFeed     AttributeRole = "feed"
	RoleOutput   AttributeRole = "output"
	RoleMetric   AttributeRole = "metric"
)

// Top-level Metric names a Metric Selector reads
const (
	MetricSucceeded Name = "succeeded"
	MetricSkipped   Name = "skipped"
	MetricElapsed   Name = "elapsed"
	MetricWork      Name = "work"
)

// Fields of the work Metric and its per Work Item statistics
const (
	MetricItems    = "items"
	MetricFailed   = "failed"
	MetricAttempts = "attempts"
	MetricTotal    = "total"
	MetricAverage  = "average"
	MetricMin      = "min"
	MetricMax      = "max"
	MetricUsage    = "usage"
)

// Policies for how an input collects its providers' values
const (
	InputCollectFirst InputCollect = "first"
	InputCollectLast  InputCollect = "last"
	InputCollectAll   InputCollect = "all"
	InputCollectSome  InputCollect = "some"
	InputCollectAny   InputCollect = "any"
)

// Bounds of an optional Attribute's deadline in milliseconds
const (
	MinAttributeDeadline = 0
	MaxAttributeDeadline = Year
)

var (
	ErrInvalidAttributeRole     = errors.New("invalid attribute role")
	ErrWrongRoleConfig          = errors.New("config type does not match attribute role")
	ErrMatchNotAllowed          = errors.New("match not allowed for attribute role")
	ErrConstValueRequired       = errors.New("const value required for const attribute")
	ErrMetaKeyRequired          = errors.New("meta key required for meta attribute")
	ErrFeedIDRequired           = errors.New("feed ID required for feed attribute")
	ErrMetricSelectorRequired   = errors.New("selector required for metric attribute")
	ErrMetricCompensated        = errors.New("metric attribute cannot be compensated")
	ErrForEachRequiresCollect   = errors.New("for_each requires collect all, some, or any")
	ErrInvalidDefaultValue      = errors.New("invalid default value")
	ErrInvalidMappingConfig     = errors.New("invalid attribute mapping")
	ErrDuplicateInnerName       = errors.New("duplicate mapped parameter name")
	ErrInvalidAttributeDeadline = errors.New(
		"deadline must be between 0 and 1 year in milliseconds",
	)
	ErrInvalidInputCollect = errors.New("invalid input collect")

	ErrDefaultJSON = errors.New("must be valid JSON")
)

var (
	validAttributeRoles = util.SetOf(
		RoleRequired, RoleOptional, RoleConst, RoleMeta, RoleFeed, RoleOutput, RoleMetric,
	)

	validInputCollect = util.SetOf(
		InputCollectFirst, InputCollectLast, InputCollectAll, InputCollectSome, InputCollectAny,
	)
)

// Validate checks if the Attribute specification is valid
func (s *AttributeSpec) Validate(name Name) error {
	if err := s.validateStructure(name); err != nil {
		return err
	}
	return s.validateExpressions(name)
}

// IsConsumer returns true if the Attribute consumes a value from the Flow (required or optional)
func (s *AttributeSpec) IsConsumer() bool {
	return s.Role == RoleRequired || s.Role == RoleOptional
}

// IsMatchable returns true if the Attribute's values can be tested by a Match Predicate
func (s *AttributeSpec) IsMatchable() bool {
	return s.IsConsumer() || s.IsFeed()
}

// IsRuntimeInput returns true if the Attribute is passed into a Step
func (s *AttributeSpec) IsRuntimeInput() bool {
	return s.IsConsumer() || s.IsConst() || s.IsMeta() || s.IsFeed()
}

// IsOutput returns true if the Attribute is an output
func (s *AttributeSpec) IsOutput() bool {
	return s.Role == RoleOutput
}

// IsMetric returns true if the engine measures the Attribute when the Step completes or fails
func (s *AttributeSpec) IsMetric() bool {
	return s.Role == RoleMetric
}

// IsProducer returns true if the Step produces the Attribute's value for the Flow, as an output or
// a Metric
func (s *AttributeSpec) IsProducer() bool {
	return s.IsOutput() || s.IsMetric()
}

// IsRequired returns true if the Attribute is required
func (s *AttributeSpec) IsRequired() bool {
	return s.Role == RoleRequired
}

// IsOptional returns true if the Attribute is optional
func (s *AttributeSpec) IsOptional() bool {
	return s.Role == RoleOptional
}

// IsConst returns true if the Attribute is a constant input
func (s *AttributeSpec) IsConst() bool {
	return s.Role == RoleConst
}

// IsMeta returns true if the Attribute is a metadata input
func (s *AttributeSpec) IsMeta() bool {
	return s.Role == RoleMeta
}

// IsFeed returns true if the Attribute reads a Feed
func (s *AttributeSpec) IsFeed() bool {
	return s.Role == RoleFeed
}

// Mapping returns the Mapping for the Attribute, if any
func (s *AttributeSpec) Mapping() *MappingConfig {
	switch {
	case s.Role == RoleRequired && s.Required != nil:
		return s.Required.Mapping
	case s.Role == RoleOptional && s.Optional != nil:
		return s.Optional.Mapping
	case s.Role == RoleOutput && s.Output != nil:
		return s.Output.Mapping
	}
	return nil
}

// ForEach returns true if the input expands into one Work Item per collected value
func (s *AttributeSpec) ForEach() bool {
	switch s.Role {
	case RoleRequired:
		return s.Required != nil && s.Required.ForEach
	case RoleOptional:
		return s.Optional != nil && s.Optional.ForEach
	}
	return false
}

// ConstValue returns the JSON value of a const Attribute
func (s *AttributeSpec) ConstValue() string {
	if s.Const == nil {
		return ""
	}
	return s.Const.Value
}

// MetaKey returns the metadata key a meta Attribute reads
func (s *AttributeSpec) MetaKey() string {
	if s.Meta == nil {
		return ""
	}
	return s.Meta.Key
}

// MetricSelector returns the script a Metric Attribute selects its value with
func (s *AttributeSpec) MetricSelector() *ScriptConfig {
	if s.Metric == nil {
		return nil
	}
	return s.Metric.Selector
}

// FeedID returns the ID of the Feed a Feed Attribute reads
func (s *AttributeSpec) FeedID() FeedID {
	if s.Feed == nil {
		return ""
	}
	return s.Feed.ID
}

// OptionalDefault returns the JSON default of an optional Attribute
func (s *AttributeSpec) OptionalDefault() string {
	if s.Optional == nil {
		return ""
	}
	return s.Optional.Default
}

// OptionalDeadline returns the inactivity window of an optional Attribute in milliseconds
func (s *AttributeSpec) OptionalDeadline() int64 {
	if s.Optional == nil {
		return 0
	}
	return s.Optional.Deadline
}

// Collect returns the input's Collection Policy, defaulting to first
func (s *AttributeSpec) Collect() InputCollect {
	switch {
	case s.Role == RoleRequired && s.Required != nil && s.Required.Collect != "":
		return s.Required.Collect
	case s.Role == RoleOptional && s.Optional != nil && s.Optional.Collect != "":
		return s.Optional.Collect
	}
	return InputCollectFirst
}

// Equal returns true if two Attribute specs are equal
func (s *AttributeSpec) Equal(other *AttributeSpec) bool {
	if s == other {
		return true
	}
	if s == nil || other == nil {
		return false
	}
	return s.Role == other.Role &&
		s.Compensated == other.Compensated &&
		s.Required.equal(other.Required) &&
		s.Optional.equal(other.Optional) &&
		s.Const.equal(other.Const) &&
		s.Meta.equal(other.Meta) &&
		s.Feed.equal(other.Feed) &&
		s.Output.equal(other.Output) &&
		s.Metric.equal(other.Metric) &&
		s.Match.Equal(other.Match)
}

// Sanitized returns the spec, or a copy with its Feed ID sanitized when it reads a Feed
func (s *AttributeSpec) Sanitized() *AttributeSpec {
	if s == nil || s.Feed == nil {
		return s
	}
	id := SanitizeID(s.Feed.ID)
	if id == s.Feed.ID {
		return s
	}
	res := util.MutableCopy(s)
	res.Feed = &FeedConfig{ID: id}
	return res
}

// Equal returns true if two Attribute spec maps are equal
func (a AttributeSpecs) Equal(other AttributeSpecs) bool {
	if len(a) != len(other) {
		return false
	}
	for name, spec := range a {
		otherSpec, ok := other[name]
		if !ok || !spec.Equal(otherSpec) {
			return false
		}
	}
	return true
}

// sanitized returns the spec map, or a copy with every Feed ID sanitized, and whether it changed
func (a AttributeSpecs) sanitized() (AttributeSpecs, bool) {
	var res AttributeSpecs
	for name, spec := range a {
		san := spec.Sanitized()
		if san == spec {
			continue
		}
		if res == nil {
			res = maps.Clone(a)
		}
		res[name] = san
	}
	if res == nil {
		return a, false
	}
	return res, true
}

func (s *AttributeSpec) validateStructure(name Name) error {
	if !validAttributeRoles.Contains(s.Role) {
		return fmt.Errorf("%w: %s for attribute %q", ErrInvalidAttributeRole, s.Role, name)
	}

	if err := s.validateRoleConfig(name); err != nil {
		return err
	}

	switch s.Role {
	case RoleRequired:
		return s.validateRequired(name)
	case RoleOptional:
		return s.validateOptional(name)
	case RoleConst:
		return s.validateConst(name)
	case RoleMeta:
		return s.validateMeta(name)
	case RoleFeed:
		return s.validateFeed(name)
	case RoleOutput:
		return s.validateOutput(name)
	case RoleMetric:
		return s.validateMetric(name)
	}
	return nil
}

func (s *AttributeSpec) validateRoleConfig(name Name) error {
	hasConfig := map[AttributeRole]bool{
		RoleRequired: s.Required != nil,
		RoleOptional: s.Optional != nil,
		RoleConst:    s.Const != nil,
		RoleMeta:     s.Meta != nil,
		RoleFeed:     s.Feed != nil,
		RoleOutput:   s.Output != nil,
		RoleMetric:   s.Metric != nil,
	}
	for role, set := range hasConfig {
		if role != s.Role && set {
			return fmt.Errorf("%w: %q", ErrWrongRoleConfig, name)
		}
	}
	if s.Match != nil && !s.IsMatchable() {
		return fmt.Errorf("%w: %s for attribute %q", ErrMatchNotAllowed, s.Role, name)
	}
	return nil
}

func (s *AttributeSpec) validateExpressions(name Name) error {
	if err := validateExpression(s.Match); err != nil {
		return fmt.Errorf("%w: match for attribute %q", err, name)
	}
	if m := s.Mapping(); m != nil {
		if err := validateExpression(m.Selector); err != nil {
			return fmt.Errorf("%w: mapping for attribute %q", err, name)
		}
	}
	if err := validateExpression(s.MetricSelector()); err != nil {
		return fmt.Errorf("%w: %q", err, name)
	}
	return nil
}

func (s *AttributeSpec) validateRequired(name Name) error {
	cfg := s.Required
	if cfg == nil {
		return nil
	}
	if cfg.Collect != "" && !validInputCollect.Contains(cfg.Collect) {
		return fmt.Errorf("%w: %s for attribute %q", ErrInvalidInputCollect, cfg.Collect, name)
	}
	if err := validateForEachCollect(cfg.ForEach, cfg.Collect, name); err != nil {
		return err
	}
	return validateMapping(cfg.Mapping, name)
}

func (s *AttributeSpec) validateOptional(name Name) error {
	cfg := s.Optional
	if cfg == nil {
		return nil
	}
	if cfg.Default != "" && !json.Valid([]byte(cfg.Default)) {
		return fmt.Errorf("%w: %w for attribute %q", ErrInvalidDefaultValue, ErrDefaultJSON, name)
	}
	if cfg.Deadline < MinAttributeDeadline ||
		cfg.Deadline > MaxAttributeDeadline {
		return fmt.Errorf("%w: deadline %d for attribute %q",
			ErrInvalidAttributeDeadline, cfg.Deadline, name)
	}
	if cfg.Collect != "" && !validInputCollect.Contains(cfg.Collect) {
		return fmt.Errorf("%w: %s for attribute %q", ErrInvalidInputCollect, cfg.Collect, name)
	}
	if err := validateForEachCollect(cfg.ForEach, cfg.Collect, name); err != nil {
		return err
	}
	return validateMapping(cfg.Mapping, name)
}

func (s *AttributeSpec) validateConst(name Name) error {
	if s.Const == nil || s.Const.Value == "" {
		return fmt.Errorf("%w: %s for attribute %q", ErrConstValueRequired, s.Role, name)
	}
	return nil
}

func (s *AttributeSpec) validateMeta(name Name) error {
	if s.Meta == nil || s.Meta.Key == "" {
		return fmt.Errorf("%w: %s for attribute %q", ErrMetaKeyRequired, s.Role, name)
	}
	return nil
}

func (s *AttributeSpec) validateFeed(name Name) error {
	if s.Feed == nil || s.Feed.ID == "" {
		return fmt.Errorf("%w: %s for attribute %q", ErrFeedIDRequired, s.Role, name)
	}
	return nil
}

func (s *AttributeSpec) validateOutput(name Name) error {
	if s.Output == nil {
		return nil
	}
	return validateMapping(s.Output.Mapping, name)
}

func (s *AttributeSpec) validateMetric(name Name) error {
	sel := s.MetricSelector()
	if sel == nil || sel.Source == "" {
		return fmt.Errorf("%w: %q", ErrMetricSelectorRequired, name)
	}
	if s.Compensated {
		return fmt.Errorf("%w: %q", ErrMetricCompensated, name)
	}
	return nil
}

func (c *RequiredConfig) equal(other *RequiredConfig) bool {
	if c == other {
		return true
	}
	if c == nil || other == nil {
		return false
	}
	return c.Collect == other.Collect &&
		c.ForEach == other.ForEach &&
		c.Mapping.equal(other.Mapping)
}

func (c *OptionalConfig) equal(other *OptionalConfig) bool {
	if c == other {
		return true
	}
	if c == nil || other == nil {
		return false
	}
	return c.Collect == other.Collect &&
		c.ForEach == other.ForEach &&
		c.Default == other.Default &&
		c.Deadline == other.Deadline &&
		c.Mapping.equal(other.Mapping)
}

func (c *ConstConfig) equal(other *ConstConfig) bool {
	if c == other {
		return true
	}
	if c == nil || other == nil {
		return false
	}
	return c.Value == other.Value
}

func (c *MetaConfig) equal(other *MetaConfig) bool {
	if c == other {
		return true
	}
	if c == nil || other == nil {
		return false
	}
	return c.Key == other.Key
}

func (c *FeedConfig) equal(other *FeedConfig) bool {
	if c == other {
		return true
	}
	if c == nil || other == nil {
		return false
	}
	return c.ID == other.ID
}

func (c *OutputConfig) equal(other *OutputConfig) bool {
	if c == other {
		return true
	}
	if c == nil || other == nil {
		return false
	}
	return c.Mapping.equal(other.Mapping)
}

func (c *MetricConfig) equal(other *MetricConfig) bool {
	if c == other {
		return true
	}
	if c == nil || other == nil {
		return false
	}
	return c.Selector.Equal(other.Selector)
}

func (c *MappingConfig) equal(other *MappingConfig) bool {
	if c == other {
		return true
	}
	if c == nil || other == nil {
		return false
	}
	return c.Name == other.Name && c.Selector.Equal(other.Selector)
}

func validateForEachCollect(forEach bool, collect InputCollect, name Name) error {
	if !forEach {
		return nil
	}
	switch collect {
	case InputCollectAll, InputCollectSome, InputCollectAny:
		return nil
	default:
		return fmt.Errorf("%w: %s for attribute %q", ErrForEachRequiresCollect, collect, name)
	}
}

func validateMapping(m *MappingConfig, name Name) error {
	if m == nil {
		return nil
	}
	if m.Name == "" && m.Selector == nil {
		return fmt.Errorf("%w: %q", ErrInvalidMappingConfig, name)
	}
	return nil
}

func validateJSON(data string) error {
	if !json.Valid([]byte(data)) {
		return ErrDefaultJSON
	}
	return nil
}
