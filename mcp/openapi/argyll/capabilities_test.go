package argyll_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/mcp/openapi/argyll"
)

func TestDefaultsDescribePlannerCapabilities(t *testing.T) {
	got := argyll.Defaults()
	raw, err := json.Marshal(api.MappingConfig{
		Selector: &api.ScriptConfig{
			Language: api.ScriptLangLua,
			Source:   "return value",
		},
	})
	assert.NoError(t, err)
	var fields map[string]any
	assert.NoError(t, json.Unmarshal(raw, &fields))
	assert.Contains(t, fields, got.AttributeMapping.TransformField)
	assert.True(t, got.AttributeMapping.Supported)
	assert.Equal(t, "match", got.Match.Location)
	assert.Equal(t, []string{"required", "optional", "feed"}, got.Match.Roles)
	assert.Equal(t, "{attribute_name}", got.EndpointArgs.PlaceholderSyntax)
}
