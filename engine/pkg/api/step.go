package api

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/argyll-systems/argyll/engine/pkg/util"
	"github.com/argyll-systems/argyll/engine/pkg/util/call"
)

type (
	// Steps contains a map of Steps by their ID
	Steps = Map[StepID, *Step]

	// Step defines a Step with its configuration, Attributes, and execution details
	Step struct {
		StepBehavior
		Tags        Tags   `json:"tags,omitempty"`
		ID          StepID `json:"id"`
		Name        Name   `json:"name"`
		Description string `json:"description,omitempty"`

		hashErr  error
		hashVal  string
		hashOnce sync.Once
	}

	// StepBehavior holds the fields that determine how a Step runs and what it memoizes
	StepBehavior struct {
		Flow       *FlowConfig    `json:"flow,omitempty"`
		HTTP       *HTTPConfig    `json:"http,omitempty"`
		Script     *ScriptConfig  `json:"script,omitempty"`
		Agent      *AgentConfig   `json:"agent,omitempty"`
		Predicate  *ScriptConfig  `json:"predicate,omitempty"`
		WorkConfig *WorkConfig    `json:"work_config,omitempty"`
		Type       StepType       `json:"type"`
		Attributes AttributeSpecs `json:"attributes"`
		Handling   Handling       `json:"handling,omitempty"`
	}

	// HTTPConfig configures HTTP-based Step execution
	HTTPConfig struct {
		Invoke     HTTPAction  `json:"invoke"`
		Compensate *HTTPAction `json:"compensate,omitempty"`
		Health     string      `json:"health,omitempty"`
	}

	// HTTPAction configures a single callable endpoint on a Step's service
	HTTPAction struct {
		Method   string     `json:"method,omitempty"`
		Endpoint string     `json:"endpoint"`
		Timeout  int64      `json:"timeout,omitempty"`
		Mode     ActionMode `json:"mode,omitempty"`
	}

	// Matcher evaluates a Match script against one candidate value
	Matcher func(*ScriptConfig, any) (bool, error)

	// ScriptConfig pairs a Script Step body or expression with its language
	ScriptConfig struct {
		Language string `json:"language"`
		Source   string `json:"source"`
	}

	// FlowConfig configures flow-based Step execution
	FlowConfig struct {
		Goals   Goals   `json:"goals"`
		SpaceID SpaceID `json:"space_id,omitempty"`
	}

	// WorkConfig configures retry and parallelism behavior for Steps with multiple Work Items
	WorkConfig struct {
		BackoffType string `json:"backoff_type,omitempty"`
		MaxRetries  int    `json:"max_retries,omitempty"`
		InitBackoff int64  `json:"init_backoff,omitempty"`
		MaxBackoff  int64  `json:"max_backoff,omitempty"`
		Parallelism int    `json:"parallelism,omitempty"`
		MemoTTL     int64  `json:"memo_ttl,omitempty"`
	}

	// StepType defines the execution mode for a Step (sync, async, or script)
	StepType string

	// Handling defines how a Step's completed work is retained or reversed
	Handling string

	// ActionMode defines how an HTTP action reports its result
	ActionMode string

	// Tags holds optional Step metadata for discovery and grouping as a set of opaque strings
	Tags Slice[string]
)

const (
	// Types a Step can take
	StepTypeService StepType = "service"
	StepTypeScript  StepType = "script"
	StepTypeFlow    StepType = "flow"
	StepTypeAgent   StepType = "agent"

	// Languages a script can use
	ScriptLangArgyll = "argyll"
	ScriptLangLua    = "lua"

	// Growth of the delay between retries
	BackoffTypeFixed       = "fixed"
	BackoffTypeLinear      = "linear"
	BackoffTypeExponential = "exponential"

	// Handling a Step can request
	HandlingStandard    Handling = "standard"
	HandlingMemoized    Handling = "memoized"
	HandlingCompensated Handling = "compensated"

	// ActionModeSync returns the result in the invocation response
	ActionModeSync ActionMode = "sync"

	// ActionModeAsync returns the result through a webhook callback
	ActionModeAsync ActionMode = "async"

	// DefaultActionMode is used when an HTTP action omits its mode
	DefaultActionMode = ActionModeSync

	// DefaultHTTPMethod is used when an HTTP action omits its method
	DefaultHTTPMethod = "POST"

	defaultHTTPSPort = "443"
)

// Durations in milliseconds
const (
	Second int64 = 1000
	Minute       = Second * 60
	Hour         = Minute * 60
	Day          = Hour * 24
	Year         = Day * 365

	// MaxDuration keeps a configured duration, and the time it leads to, within nanosecond range
	MaxDuration = Year * 100
)

var (
	ErrStepIDEmpty           = errors.New("step ID empty")
	ErrStepIDInvalid         = errors.New("step ID contains invalid characters")
	ErrStepNameEmpty         = errors.New("step name empty")
	ErrTagEmpty              = errors.New("tag empty")
	ErrStepEndpointEmpty     = errors.New("step endpoint empty")
	ErrServiceEndpoint       = errors.New("endpoint not allowed for service credentials")
	ErrInvalidHTTPMethod     = errors.New("invalid HTTP method")
	ErrInvalidActionMode     = errors.New("invalid action mode")
	ErrUnknownURLParam       = errors.New("URL contains unknown parameter")
	ErrArgNameEmpty          = errors.New("argument name empty")
	ErrInvalidStepType       = errors.New("invalid step type")
	ErrHTTPRequired          = errors.New("http required")
	ErrScriptRequired        = errors.New("script required")
	ErrFlowRequired          = errors.New("flow required")
	ErrFlowGoalsRequired     = errors.New("flow goals required")
	ErrHTTPNotAllowed        = errors.New("http not allowed for step type")
	ErrScriptNotAllowed      = errors.New("script not allowed for step type")
	ErrFlowNotAllowed        = errors.New("flow not allowed for step type")
	ErrScriptLanguageEmpty   = errors.New("script language empty")
	ErrInvalidScriptLanguage = errors.New("invalid script language")
	ErrExpressionLanguage    = errors.New("expression language must be argyll")
	ErrScriptEmpty           = errors.New("script empty")
	ErrInvalidBackoffType    = errors.New("invalid backoff type")
	ErrInvalidParallelism    = errors.New("parallelism cannot be negative")
	ErrAttributeNil          = errors.New("attribute has nil definition")
	ErrNegativeBackoff       = errors.New("backoff cannot be negative")
	ErrMaxBackoffTooSmall    = errors.New("max_backoff must be >= backoff")
	ErrNegativeMemoTTL       = errors.New("memo_ttl cannot be negative")
	ErrDurationTooLong       = errors.New("duration cannot exceed 100 years in milliseconds")
	ErrWorkNotCompleted      = errors.New("work not completed")
	ErrMarshalStep           = errors.New("failed to marshal step definition")
	ErrInvalidHandling       = errors.New("invalid step handling")
	ErrCompensateRequired    = errors.New("compensated handling requires a compensation endpoint")
	ErrCompensateHandling    = errors.New("compensation endpoint requires compensated handling")
	ErrAttributeCompensated  = errors.New("compensated attribute requires compensated handling")
	ErrCompensateArgConflict = errors.New("conflicting compensation argument")
)

var (
	validBackoffTypes = util.SetOf(BackoffTypeFixed, BackoffTypeLinear, BackoffTypeExponential)

	validScriptLanguages = util.SetOf(ScriptLangArgyll, ScriptLangLua)

	validHTTPMethods = util.SetOf("GET", "POST", "PUT", "DELETE")

	validHandling = util.SetOf(HandlingStandard, HandlingMemoized, HandlingCompensated)

	validActionModes = util.SetOf(ActionModeSync, ActionModeAsync)

	endpointParamPattern = regexp.MustCompile(`\{([^{}]+)\}`)
)

// ParseServiceURL returns the HTTPS URL that selects an endpoint's service credentials, with its
// host in lowercase, its path decoded and cleaned, and the default port omitted
func ParseServiceURL(endpoint string) (*url.URL, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return nil, ErrServiceEndpoint
	}
	port, err := strconv.ParseUint(cmp.Or(u.Port(), defaultHTTPSPort), 10, 16)
	if err != nil || port == 0 {
		return nil, ErrServiceEndpoint
	}
	host := strings.Map(lowerASCII, strings.TrimSuffix(u.Host, ":"+u.Port()))
	if p := strconv.FormatUint(port, 10); p != defaultHTTPSPort {
		host += ":" + p
	}
	return &url.URL{
		Scheme: u.Scheme,
		Host:   host,
		Path:   strings.TrimSuffix(path.Clean("/"+u.Path), "/"),
	}, nil
}

// Validate checks if the Step configuration is valid
func (s *Step) Validate() error {
	if err := s.ValidateStructure(); err != nil {
		return err
	}
	if s.Type == StepTypeScript && !validScriptLanguages.Contains(s.Script.Language) {
		return fmt.Errorf("%w: %s", ErrInvalidScriptLanguage, s.Script.Language)
	}
	if err := validateExpression(s.Predicate); err != nil {
		return fmt.Errorf("%w: predicate", err)
	}
	for _, name := range slices.Sorted(maps.Keys(s.Attributes)) {
		if err := s.Attributes[name].validateExpressions(name); err != nil {
			return err
		}
	}
	return nil
}

// ValidateStructure checks a Step before submission, leaving language support to the server
func (s *Step) ValidateStructure() error {
	return call.Perform(
		s.validateIdentity, s.validateHandling, s.validateTypeConfig, s.validateAttributes,
		s.validateMappingNames, s.validateWorkConfig,
	)
}

// Copy returns a shallow copy of the Step without copying internal cache state
func (s *Step) Copy() *Step {
	return &Step{
		StepBehavior: s.StepBehavior,
		Tags:         s.Tags,
		ID:           s.ID,
		Name:         s.Name,
		Description:  s.Description,
	}
}

// Sanitized returns the Step, or a copy with its ID and every ID it references sanitized
func (s *Step) Sanitized() *Step {
	if s == nil {
		return &Step{}
	}
	sid := SanitizeID(s.ID)
	flow := s.Flow.Sanitized()
	attrs, changed := s.Attributes.sanitized()
	if sid == s.ID && flow == s.Flow && !changed {
		return s
	}
	res := s.Copy()
	res.ID = sid
	res.Flow = flow
	res.Attributes = attrs
	return res
}

// WithWorkDefaults returns a copy of the Step with zero-valued work fields filled in from defaults
func (s *Step) WithWorkDefaults(defaults *WorkConfig) *Step {
	res := s.Copy()
	res.WorkConfig = s.WorkConfig.WithDefaults(defaults)
	return res
}

// WithDefaults fills unset work fields without changing the Step or its defaults
func (c *WorkConfig) WithDefaults(defaults *WorkConfig) *WorkConfig {
	work := util.MutableCopy(c)
	if work.MaxRetries == 0 {
		work.MaxRetries = defaults.MaxRetries
	}
	if work.InitBackoff == 0 {
		work.InitBackoff = defaults.InitBackoff
	}
	if work.MaxBackoff == 0 {
		work.MaxBackoff = defaults.MaxBackoff
	}
	if work.BackoffType == "" {
		work.BackoffType = defaults.BackoffType
	}
	if work.MemoTTL == 0 {
		work.MemoTTL = defaults.MemoTTL
	}
	return work
}

// CanCompensate returns true if the Step has compensation configured
func (s *Step) CanCompensate() bool {
	return s.DefaultedHandling() == HandlingCompensated
}

// DefaultedHandling returns the configured handling or standard when unset
func (s *Step) DefaultedHandling() Handling {
	if s.Handling == "" {
		return HandlingStandard
	}
	return s.Handling
}

// IsOptionalArg returns true if the argument is optional
func (s *Step) IsOptionalArg(argName Name) bool {
	if attr, ok := s.Attributes[argName]; ok {
		return attr.IsOptional()
	}
	return false
}

// SortedArgNames returns sorted runtime input argument names
func (s *Step) SortedArgNames() []string {
	var all []string
	for name, attr := range s.Attributes {
		if attr.IsRuntimeInput() {
			mapped, _ := s.MappedName(name)
			all = append(all, string(mapped))
		}
	}
	slices.Sort(all)
	return all
}

// MultiArgNames returns names of Attributes that support multiple Work Items (for_each)
func (s *Step) MultiArgNames() []Name {
	var names []Name
	for name, attr := range s.Attributes {
		if attr.ForEach() {
			mapped, _ := s.MappedName(name)
			names = append(names, mapped)
		}
	}
	slices.Sort(names)
	return names
}

// MetaInputs returns the declared metadata inputs found in meta under their mapped names
func (s *Step) MetaInputs(meta Metadata) Args {
	res := Args{}
	for name, attr := range s.Attributes {
		if !attr.IsMeta() {
			continue
		}
		if value, ok := meta[attr.MetaKey()]; ok {
			mapped, _ := s.MappedName(name)
			res[mapped] = value
		}
	}
	return res
}

// GetAllInputArgs returns all input argument names (required and optional)
func (s *Step) GetAllInputArgs() []Name {
	return s.filterAttributes((*AttributeSpec).IsConsumer)
}

// GetRequiredArgs returns all required argument names
func (s *Step) GetRequiredArgs() []Name {
	return s.filterAttributes((*AttributeSpec).IsRequired)
}

// GetOptionalArgs returns all optional argument names
func (s *Step) GetOptionalArgs() []Name {
	return s.filterAttributes((*AttributeSpec).IsOptional)
}

// GetOutputArgs returns all output argument names
func (s *Step) GetOutputArgs() []Name {
	return s.filterAttributes((*AttributeSpec).IsOutput)
}

// MappedName returns the mapped name when present, else the declared name
func (s *Step) MappedName(name Name) (Name, bool) {
	attr := s.Attributes[name]
	if m := attr.Mapping(); m != nil && m.Name != "" {
		return Name(m.Name), true
	}
	return name, false
}

// Equal returns true if two Steps are equal
func (s *Step) Equal(other *Step) bool {
	if s == other {
		return true
	}
	if s == nil || other == nil {
		return false
	}
	sameIdentity := s.ID == other.ID && s.Name == other.Name &&
		s.Type == other.Type && s.Description == other.Description
	sameAction := s.HTTP.Equal(other.HTTP) && s.Flow.Equal(other.Flow) &&
		s.Script.Equal(other.Script) && s.Agent.Equal(other.Agent)
	sameWork := s.DefaultedHandling() == other.DefaultedHandling() &&
		s.WorkConfig.Equal(other.WorkConfig) &&
		s.Predicate.Equal(other.Predicate)
	sameContent := s.Attributes.Equal(other.Attributes) &&
		s.Tags.Equal(other.Tags)
	return sameIdentity && sameAction && sameWork && sameContent
}

// HashKey returns the SHA-256 digest of the Step's behavior with defaults applied
func (s *Step) HashKey() (string, error) {
	s.hashOnce.Do(func() {
		s.hashVal, s.hashErr = s.computeHashKey()
	})
	return s.hashVal, s.hashErr
}

// Equal returns true if two HTTP configs are equal
func (h *HTTPConfig) Equal(other *HTTPConfig) bool {
	if h == other {
		return true
	}
	if h == nil || other == nil {
		return false
	}
	return h.Invoke.Equal(&other.Invoke) &&
		h.Compensate.Equal(other.Compensate) &&
		h.Health == other.Health
}

// CompensateTimeout returns the compensate timeout, falling back to the invoke timeout when the
// action does not set its own
func (h *HTTPConfig) CompensateTimeout() int64 {
	if h.Compensate != nil && h.Compensate.Timeout > 0 {
		return h.Compensate.Timeout
	}
	return h.Invoke.Timeout
}

// Equal returns true if two HTTP actions are equal
func (a *HTTPAction) Equal(other *HTTPAction) bool {
	if a == other {
		return true
	}
	if a == nil || other == nil {
		return false
	}
	return a.Endpoint == other.Endpoint &&
		a.DefaultedMethod() == other.DefaultedMethod() &&
		a.DefaultedMode() == other.DefaultedMode() &&
		a.Timeout == other.Timeout
}

// DefaultedMethod returns the configured HTTP method or the default if unset
func (a *HTTPAction) DefaultedMethod() string {
	if a == nil || a.Method == "" {
		return DefaultHTTPMethod
	}
	return a.Method
}

// DefaultedMode returns the configured action mode or the default if unset
func (a *HTTPAction) DefaultedMode() ActionMode {
	if a == nil || a.Mode == "" {
		return DefaultActionMode
	}
	return a.Mode
}

// Async returns true if the action reports its result through a callback
func (a *HTTPAction) Async() bool {
	return a.DefaultedMode() == ActionModeAsync
}

// Equal returns true if two script configs are equal
func (c *ScriptConfig) Equal(other *ScriptConfig) bool {
	if c == other {
		return true
	}
	if c == nil || other == nil {
		return false
	}
	return c.Language == other.Language && c.Source == other.Source
}

// WithGoals returns a copy of the Flow config with the provided Goals
func (c *FlowConfig) WithGoals(goals Goals) *FlowConfig {
	res := util.MutableCopy(c)
	res.Goals = goals
	return res
}

// Sanitized returns the Flow config, or a copy with its Goal and Space IDs sanitized
func (c *FlowConfig) Sanitized() *FlowConfig {
	if c == nil {
		return nil
	}
	goals := c.Goals.Sanitized()
	spaceID := SanitizeID(c.SpaceID)
	if goals == &c.Goals && spaceID == c.SpaceID {
		return c
	}
	return &FlowConfig{
		Goals:   *goals,
		SpaceID: spaceID,
	}
}

// Equal returns true if two Flow configs are equal
func (c *FlowConfig) Equal(other *FlowConfig) bool {
	if c == other {
		return true
	}
	if c == nil || other == nil {
		return false
	}
	return c.SpaceID == other.SpaceID &&
		c.Goals.Equal(&other.Goals)
}

// Equal returns true if two work configs are equal
func (c *WorkConfig) Equal(other *WorkConfig) bool {
	if c == other {
		return true
	}
	if c == nil || other == nil {
		return false
	}
	sameLimits := c.Parallelism == other.Parallelism &&
		c.MaxRetries == other.MaxRetries
	sameBackoff := c.InitBackoff == other.InitBackoff &&
		c.MaxBackoff == other.MaxBackoff &&
		c.BackoffType == other.BackoffType
	return sameLimits && sameBackoff && c.MemoTTL == other.MemoTTL
}

// Equal returns true if two normalized tag sets are equal
func (t Tags) Equal(other Tags) bool {
	return slices.Equal(t, other)
}

// Normalize returns the tags sorted and deduped, so that equality and digests do not depend on
// declaration order
func (t Tags) Normalize() Tags {
	if len(t) == 0 {
		return t
	}
	return slices.Compact(slices.Sorted(slices.Values(t)))
}

func (s *Step) validateIdentity() error {
	if s.ID == "" {
		return ErrStepIDEmpty
	}
	if unsanitized(s.ID) {
		return ErrStepIDInvalid
	}
	if s.Name == "" {
		return ErrStepNameEmpty
	}
	if len(s.Tags) > MaxTagCount {
		return fmt.Errorf("%w: maximum is %d", ErrTooManyTags, MaxTagCount)
	}
	if slices.Contains(s.Tags, "") {
		return ErrTagEmpty
	}
	return nil
}

func (s *Step) validateHandling() error {
	handling := s.DefaultedHandling()
	if !validHandling.Contains(handling) {
		return fmt.Errorf("%w: %s", ErrInvalidHandling, handling)
	}

	for _, name := range slices.Sorted(maps.Keys(s.Attributes)) {
		attr := s.Attributes[name]
		if attr != nil && attr.Compensated && handling != HandlingCompensated {
			return fmt.Errorf("%w: %s", ErrAttributeCompensated, name)
		}
	}
	return nil
}

func (s *Step) validateTypeConfig() error {
	switch s.Type {
	case StepTypeService:
		return s.validateHTTPConfig()
	case StepTypeFlow:
		return s.validateFlowConfig()
	case StepTypeScript:
		return s.validateScriptConfig()
	case StepTypeAgent:
		return s.validateAgentConfig()
	}
	return nil
}

func (s *Step) validateHTTPConfig() error {
	if s.HTTP == nil {
		return ErrHTTPRequired
	}
	if s.DefaultedHandling() == HandlingCompensated &&
		(s.HTTP.Compensate == nil || s.HTTP.Compensate.Endpoint == "") {
		return ErrCompensateRequired
	}
	if s.DefaultedHandling() != HandlingCompensated &&
		s.HTTP.Compensate != nil {
		return ErrCompensateHandling
	}
	if s.Flow != nil {
		return ErrFlowNotAllowed
	}
	if s.Script != nil {
		return ErrScriptNotAllowed
	}
	if s.Agent != nil {
		return ErrAgentNotAllowed
	}
	if err := validateAction(&s.HTTP.Invoke); err != nil {
		return err
	}
	if s.HTTP.Compensate == nil {
		return s.validateEndpointParams()
	}
	return call.Perform(
		call.WithArg(validateAction, s.HTTP.Compensate), s.validateEndpointParams,
		s.validateCompensateParams,
	)
}

func (s *Step) validateEndpointParams() error {
	params := endpointParams(s.HTTP.Invoke.Endpoint)
	if params.IsEmpty() {
		return nil
	}

	required := util.Set[string]{}
	for name, attr := range s.Attributes {
		if !attr.IsRequired() {
			continue
		}
		mapped, _ := s.MappedName(name)
		required.Add(string(mapped))
	}

	for _, param := range slices.Sorted(maps.Keys(params)) {
		if required.Contains(param) {
			continue
		}
		return fmt.Errorf("%w: %q", ErrUnknownURLParam, param)
	}
	return nil
}

func (s *Step) validateCompensateParams() error {
	known, err := s.resolveCompensationNames()
	if err != nil {
		return err
	}

	params := endpointParams(s.HTTP.Compensate.Endpoint)
	for _, param := range slices.Sorted(maps.Keys(params)) {
		if known.Contains(param) {
			continue
		}
		return fmt.Errorf("%w: %q", ErrUnknownURLParam, param)
	}
	return nil
}

func (s *Step) resolveCompensationNames() (util.Set[string], error) {
	known := util.Set[string]{}
	for _, name := range slices.Sorted(maps.Keys(s.Attributes)) {
		attr := s.Attributes[name]
		if attr == nil || !attr.Compensated {
			continue
		}
		mapped, _ := s.MappedName(name)
		inner := string(mapped)
		if known.Contains(inner) {
			return nil, fmt.Errorf("%w: %s", ErrCompensateArgConflict, inner)
		}
		known.Add(inner)
	}
	return known, nil
}

func (s *Step) validateFlowConfig() error {
	if s.Flow == nil {
		return ErrFlowRequired
	}
	if s.HTTP != nil {
		return ErrHTTPNotAllowed
	}
	if s.Script != nil {
		return ErrScriptNotAllowed
	}
	if s.Agent != nil {
		return ErrAgentNotAllowed
	}
	if !s.Flow.Goals.Valid() {
		return ErrFlowGoalsRequired
	}
	if s.Flow.SpaceID != NoSpace && unsanitized(s.Flow.SpaceID) {
		return ErrSpaceIDInvalid
	}
	return nil
}

func (s *Step) validateScriptConfig() error {
	if s.Script == nil {
		return ErrScriptRequired
	}
	if s.HTTP != nil {
		return ErrHTTPNotAllowed
	}
	if s.Flow != nil {
		return ErrFlowNotAllowed
	}
	if s.Agent != nil {
		return ErrAgentNotAllowed
	}
	if s.Script.Language == "" {
		return ErrScriptLanguageEmpty
	}
	if s.Script.Source == "" {
		return ErrScriptEmpty
	}
	return nil
}

func (s *Step) validateAttributes() error {
	for _, name := range slices.Sorted(maps.Keys(s.Attributes)) {
		attr := s.Attributes[name]
		if name == "" {
			return ErrArgNameEmpty
		}
		if attr == nil {
			return ErrAttributeNil
		}
		if err := attr.validateStructure(name); err != nil {
			return err
		}
	}
	return nil
}

func (s *Step) validateMappingNames() error {
	inputInnerNames := util.Set[Name]{}
	outputInnerNames := util.Set[Name]{}

	for _, name := range slices.Sorted(maps.Keys(s.Attributes)) {
		attr := s.Attributes[name]
		mapped, _ := s.MappedName(name)

		if attr.IsRuntimeInput() {
			if inputInnerNames.Contains(mapped) {
				return fmt.Errorf("%w: %q", ErrDuplicateInnerName, mapped)
			}
			inputInnerNames.Add(mapped)
		}

		if attr.IsOutput() {
			if outputInnerNames.Contains(mapped) {
				return fmt.Errorf("%w: %q", ErrDuplicateInnerName, mapped)
			}
			outputInnerNames.Add(mapped)
		}
	}

	return nil
}

func (s *Step) validateWorkConfig() error {
	if s.WorkConfig == nil {
		return nil
	}

	if s.WorkConfig.Parallelism < 0 {
		return ErrInvalidParallelism
	}

	if s.WorkConfig.InitBackoff < 0 {
		return ErrNegativeBackoff
	}

	if s.WorkConfig.MaxBackoff != 0 &&
		s.WorkConfig.MaxBackoff < s.WorkConfig.InitBackoff {
		return ErrMaxBackoffTooSmall
	}

	if s.WorkConfig.BackoffType != "" &&
		!validBackoffTypes.Contains(s.WorkConfig.BackoffType) {
		return ErrInvalidBackoffType
	}

	if s.WorkConfig.MemoTTL < 0 {
		return ErrNegativeMemoTTL
	}

	if max(s.WorkConfig.InitBackoff, s.WorkConfig.MaxBackoff, s.WorkConfig.MemoTTL) > MaxDuration {
		return ErrDurationTooLong
	}

	return nil
}

func (s *Step) filterAttributes(predicate func(*AttributeSpec) bool) []Name {
	var args []Name
	for name, attr := range s.Attributes {
		if predicate(attr) {
			args = append(args, name)
		}
	}
	return args
}

func (s *Step) computeHashKey() (string, error) {
	h := s.StepBehavior
	h.Handling = s.DefaultedHandling()
	if len(h.Attributes) == 0 {
		h.Attributes = nil
	}
	h.HTTP = s.HTTP.normalizeMethods()

	data, err := json.Marshal(&h)
	if err != nil {
		return "", errors.Join(ErrMarshalStep, err)
	}

	return sha256Hex(data), nil
}

func (h *HTTPConfig) normalizeMethods() *HTTPConfig {
	if h == nil {
		return nil
	}
	needsCompMethod := h.Compensate != nil && h.Compensate.Method == ""
	if h.Invoke.Method != "" && !needsCompMethod {
		return h
	}

	cfg := util.MutableCopy(h)
	cfg.Invoke.Method = h.Invoke.DefaultedMethod()
	if needsCompMethod {
		cfg.Compensate = util.MutableCopy(h.Compensate)
		cfg.Compensate.Method = DefaultHTTPMethod
	}
	return cfg
}

func validateAction(act *HTTPAction) error {
	if act.Endpoint == "" {
		return ErrStepEndpointEmpty
	}
	method := act.DefaultedMethod()
	if !validHTTPMethods.Contains(method) {
		return fmt.Errorf("%w: %s", ErrInvalidHTTPMethod, method)
	}
	mode := act.DefaultedMode()
	if !validActionModes.Contains(mode) {
		return fmt.Errorf("%w: %s", ErrInvalidActionMode, mode)
	}
	if act.Timeout > MaxDuration {
		return ErrDurationTooLong
	}
	return nil
}

func validateExpression(cfg *ScriptConfig) error {
	if cfg == nil {
		return nil
	}
	if cfg.Language == "" {
		return ErrScriptLanguageEmpty
	}
	if cfg.Language != ScriptLangArgyll {
		return fmt.Errorf("%w: %s", ErrExpressionLanguage, cfg.Language)
	}
	return nil
}

func lowerASCII(r rune) rune {
	if 'A' <= r && r <= 'Z' {
		return r - 'A' + 'a'
	}
	return r
}

func endpointParams(endpoint string) util.Set[string] {
	matches := endpointParamPattern.FindAllStringSubmatch(endpoint, -1)
	res := make(util.Set[string], len(matches))
	for _, m := range matches {
		if len(m) < 2 || m[1] == "" {
			continue
		}
		res.Add(m[1])
	}
	return res
}
