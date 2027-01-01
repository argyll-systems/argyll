package engine

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"

	"github.com/argyll-systems/argyll/engine/internal/engine/script"
	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/log"
)

// Mapper evaluates Attribute Mappings through the engine script registry
type Mapper struct {
	engine *Engine
}

var (
	ErrInvalidMapping = errors.New("invalid mapping")
)

// NewMapper creates a Mapping evaluator bound to an engine
func NewMapper(engine *Engine) *Mapper {
	return &Mapper{
		engine: engine,
	}
}

// Compile compiles a Mapping script for the provided Step context
func (m *Mapper) Compile(st *api.Step, cfg *api.ScriptConfig) (script.Compiled, error) {
	if cfg == nil || cfg.Source == "" {
		return nil, nil
	}

	compiled, err := m.engine.scripts.Compile(st, cfg)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrInvalidMapping, cfg.Source)
	}
	return compiled, nil
}

// MapValue applies a Mapping script and normalizes result presence
func (m *Mapper) MapValue(
	st *api.Step, name api.Name, cfg *api.ScriptConfig, value any,
) (any, bool) {
	if cfg == nil || cfg.Source == "" {
		return value, true
	}

	compiled, err := m.Compile(st, cfg)
	if err != nil {
		return nil, false
	}

	env, err := m.engine.scripts.Get(cfg.Language)
	if err != nil {
		return nil, false
	}

	result, err := script.Evaluate(env, compiled, st, api.Args{name: value})
	if err != nil {
		return nil, false
	}
	return result, true
}

// MapInput maps a Step input value and falls back to original value
func (m *Mapper) MapInput(st *api.Step, name api.Name, attr *api.AttributeSpec, value any) any {
	mapping := attr.Mapping()
	if mapping == nil || mapping.Selector == nil {
		return value
	}

	mapped, _ := st.MappedName(name)
	if argName, ok := m.MapValue(st, mapped, mapping.Selector, value); ok {
		return argName
	}

	args := []any{
		slog.String("attribute", string(name)),
		slog.String("language", mapping.Selector.Language),
	}
	args = append(args, log.StepID(st.ID))
	slog.Warn("Input mapping failed; using original value", args...)
	return value
}

// MapOutputs maps raw Step outputs to declared output Attributes
func (m *Mapper) MapOutputs(st *api.Step, outputs api.Args) api.Args {
	res := api.Args{}
	for name, attr := range st.Attributes {
		if !attr.IsOutput() {
			continue
		}

		value, ok := m.mapOutput(st, name, attr, outputs)
		if ok {
			res[name] = value
		}
	}
	return res
}

func (m *Mapper) validateStep(st *api.Step) error {
	for _, name := range slices.Sorted(maps.Keys(st.Attributes)) {
		mapping := st.Attributes[name].Mapping()
		if mapping == nil || mapping.Selector == nil {
			continue
		}

		if _, err := m.Compile(st, mapping.Selector); err != nil {
			return fmt.Errorf("%w for attribute %q: %v", api.ErrInvalidMappingConfig, name, err)
		}
	}
	return nil
}

func (m *Mapper) mapOutput(
	st *api.Step, name api.Name, attr *api.AttributeSpec, outputs api.Args,
) (any, bool) {
	if mapping := attr.Mapping(); mapping != nil && mapping.Selector != nil {
		return m.MapValue(st, name, mapping.Selector, outputs)
	}
	return outputByName(st, name, outputs)
}

func outputByName(st *api.Step, name api.Name, outputs api.Args) (any, bool) {
	mapped, _ := st.MappedName(name)
	value, ok := outputs[mapped]
	return value, ok
}
