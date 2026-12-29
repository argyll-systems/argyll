package handoff

import (
	"encoding/json"
	"strings"

	"github.com/argyll-systems/argyll/mcp/internal/guidance"
)

// Guidance returns the OpenAPI ingestion prompt template
func Guidance() string {
	text, err := guidance.Read("openapi-ingestion.md")
	if err != nil {
		return ""
	}
	return text
}

// Prompt fills the ingestion prompt with a JSON payload
func Prompt(payload any) string {
	data, _ := json.Marshal(payload)
	g := Guidance()
	if g == "" {
		return string(data)
	}
	return strings.NewReplacer(
		"{{attribute_names}}", "the attribute_names value in the payload below",
		"{{payload}}", string(data),
	).Replace(g)
}
