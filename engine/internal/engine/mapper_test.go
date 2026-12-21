package engine_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/internal/assert/helpers"
	"github.com/argyll-systems/argyll/engine/internal/engine"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

func TestMapperCompile(t *testing.T) {
	t.Run("compiles ArgEx mapping", func(t *testing.T) {
		withMapper(t, func(m *engine.Mapper) {
			compiled, err := m.Compile(nil, helpers.ArgEx("input.foo"))
			assert.NoError(t, err)
			assert.NotNil(t, compiled)
		})
	})

	t.Run("returns error for invalid mapping", func(t *testing.T) {
		withMapper(t, func(m *engine.Mapper) {
			_, err := m.Compile(nil, helpers.ArgEx("input["))
			assert.Error(t, err)
			assert.ErrorIs(t, err, engine.ErrInvalidMapping)
		})
	})
}

func TestMapperMappingValue(t *testing.T) {
	t.Run("returns value as-is for nil mapping config", func(t *testing.T) {
		withMapper(t, func(m *engine.Mapper) {
			input := api.Args{"foo": "bar"}
			value, ok := m.MapValue(nil, "input", nil, input)
			assert.True(t, ok)
			assert.Equal(t, input, value)
		})
	})

	t.Run("returns no value for a missing result", func(t *testing.T) {
		withMapper(t, func(m *engine.Mapper) {
			value, ok := m.MapValue(
				nil, "input", helpers.ArgEx("input?.missing"), api.Args{"foo": "bar"},
			)
			assert.False(t, ok)
			assert.Nil(t, value)
		})
	})

	t.Run("returns scalar expression result", func(t *testing.T) {
		withMapper(t, func(m *engine.Mapper) {
			value, ok := m.MapValue(
				nil, "input", helpers.ArgEx("input.foo"), api.Args{"foo": "bar"},
			)
			assert.True(t, ok)
			assert.Equal(t, "bar", value)
		})
	})

	t.Run("returns mapped array", func(t *testing.T) {
		withMapper(t, func(m *engine.Mapper) {
			input := api.Args{
				"payload": map[string]any{
					"sections": []any{map[string]any{"book": "A"}, map[string]any{"book": "B"}},
				},
			}
			value, ok := m.MapValue(
				nil, "output", helpers.ArgEx("output.payload.sections | map item: item.book"),
				input,
			)
			assert.True(t, ok)
			assert.Equal(t, []any{"A", "B"}, value)
		})
	})

	t.Run("returns single-key object as-is", func(t *testing.T) {
		withMapper(t, func(m *engine.Mapper) {
			value, ok := m.MapValue(
				nil, "input", helpers.ArgEx("{value: input.foo}"), api.Args{"foo": "bar"},
			)
			assert.True(t, ok)
			assert.Equal(t, map[string]any{"value": "bar"}, value)
		})
	})

	t.Run("returns no value for invalid mapping script", func(t *testing.T) {
		withMapper(t, func(m *engine.Mapper) {
			value, ok := m.MapValue(
				nil, "input", helpers.ArgEx("input["), api.Args{"foo": "bar"},
			)
			assert.False(t, ok)
			assert.Nil(t, value)
		})
	})
}

func TestScriptUsesMappedName(t *testing.T) {
	withMapper(t, func(m *engine.Mapper) {
		st := &api.Step{
			ID:   "mapped-input-script",
			Name: "Mapped Input Script",
			Type: api.StepTypeService,
			HTTP: &api.HTTPConfig{
				Invoke: api.HTTPAction{Endpoint: "http://example.com"},
			},
			Attributes: api.AttributeSpecs{
				"amount": {
					Role: api.RoleRequired,
					Required: &api.RequiredConfig{
						Mapping: &api.MappingConfig{
							Name:     "value",
							Selector: helpers.ArgEx("value * 2"),
						},
					},
				},
			},
		}

		attr := st.Attributes["amount"]
		mapped := m.MapInput(st, "amount", attr, float64(5))
		assert.EqualValues(t, 10, mapped)
	})
}

func TestMapperArgExMarshaling(t *testing.T) {
	withMapper(t, func(m *engine.Mapper) {
		input := api.Args{
			"args": api.Args{
				"inner": "value",
			},
			"named": map[api.Name]any{
				"namedKey": "namedValue",
			},
			"plain": map[string]any{
				"plainKey": "plainValue",
			},
			"list": []any{
				map[api.Name]any{"listNamed": "x"},
				api.Args{"listArgs": "y"},
				123,
			},
			"scalar": 42,
		}

		v, ok := m.MapValue(nil, "input", helpers.ArgEx("input.args.inner"), input)
		assert.True(t, ok)
		assert.Equal(t, "value", v)

		v, ok = m.MapValue(nil, "input", helpers.ArgEx("input.named.namedKey"), input)
		assert.True(t, ok)
		assert.Equal(t, "namedValue", v)

		v, ok = m.MapValue(nil, "input", helpers.ArgEx("input.plain.plainKey"), input)
		assert.True(t, ok)
		assert.Equal(t, "plainValue", v)

		v, ok = m.MapValue(nil, "input", helpers.ArgEx("input.list[0].listNamed"), input)
		assert.True(t, ok)
		assert.Equal(t, "x", v)

		v, ok = m.MapValue(nil, "input", helpers.ArgEx("input.list[1].listArgs"), input)
		assert.True(t, ok)
		assert.Equal(t, "y", v)

		v, ok = m.MapValue(nil, "input", helpers.ArgEx("input.list[2]"), input)
		assert.True(t, ok)
		assert.Equal(t, 123, v)

		v, ok = m.MapValue(nil, "input", helpers.ArgEx("input.scalar"), input)
		assert.True(t, ok)
		assert.Equal(t, 42, v)
	})
}

func TestMapInput(t *testing.T) {
	t.Run("returns value for nil mapping", func(t *testing.T) {
		withMapper(t, func(m *engine.Mapper) {
			st := mappingStep("input")
			attr := &api.AttributeSpec{
				Role: api.RoleRequired,
			}
			result := m.MapInput(st, "input", attr, "hello")
			assert.Equal(t, "hello", result)
		})
	})

	t.Run("returns value for nil script", func(t *testing.T) {
		withMapper(t, func(m *engine.Mapper) {
			st := mappingStep("input")
			attr := &api.AttributeSpec{
				Role: api.RoleRequired,
				Required: &api.RequiredConfig{
					Mapping: &api.MappingConfig{Name: "renamed"},
				},
			}
			result := m.MapInput(st, "input", attr, "hello")
			assert.Equal(t, "hello", result)
		})
	})

	t.Run("maps value with ArgEx", func(t *testing.T) {
		withMapper(t, func(m *engine.Mapper) {
			st := mappingStep("input")
			attr := &api.AttributeSpec{
				Role: api.RoleRequired,
				Required: &api.RequiredConfig{
					Mapping: &api.MappingConfig{
						Selector: helpers.ArgEx("input.key"),
					},
				},
			}
			input := api.Args{"key": "mapped"}
			result := m.MapInput(st, "input", attr, input)
			assert.Equal(t, "mapped", result)
		})
	})

	t.Run("returns original on failed mapping", func(t *testing.T) {
		withMapper(t, func(m *engine.Mapper) {
			st := mappingStep("input")
			attr := &api.AttributeSpec{
				Role: api.RoleRequired,
				Required: &api.RequiredConfig{
					Mapping: &api.MappingConfig{
						Selector: helpers.ArgEx("input?.missing"),
					},
				},
			}
			input := api.Args{"key": "value"}
			result := m.MapInput(st, "input", attr, input)
			assert.Equal(t, input, result)
		})
	})
}

func mappingStep(name api.Name) *api.Step {
	return &api.Step{
		ID:   "mapping-step",
		Name: "Mapping Step",
		Type: api.StepTypeService,
		HTTP: &api.HTTPConfig{
			Invoke: api.HTTPAction{
				Endpoint: "http://example.com",
				Timeout:  30 * api.Second,
			},
		},
		Attributes: api.AttributeSpecs{
			name: {
				Role: api.RoleRequired,
			},
		},
	}
}

func withMapper(t *testing.T, fn func(*engine.Mapper)) {
	t.Helper()
	helpers.WithEngine(t, func(eng *engine.Engine) {
		fn(engine.NewMapper(eng))
	})
}
