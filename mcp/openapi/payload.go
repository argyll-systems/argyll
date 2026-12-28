package openapi

import (
	"fmt"
	"slices"
	"strings"

	openapi "github.com/getkin/kin-openapi/openapi3"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

type argKey struct {
	Name     api.Name
	Location string
}

func (a *argSpec) preferredOver(prev *argSpec) bool {
	if !prev.Required && a.Required {
		return true
	}
	return !schemaHasEnum(prev.Schema) && schemaHasEnum(a.Schema)
}

func payloadArgs(args []argSpec, components openapi.Schemas) []Arg {
	res := make([]Arg, 0, len(args))
	for _, arg := range args {
		item := arg.Arg
		item.Type = coalesceType(arg.Type)
		item.JSONSchema = jsonSchema(arg.Source, components)
		res = append(res, item)
	}
	return res
}

func opRationale(op *Operation) []string {
	var res []string
	if op.Entity != "" {
		res = append(res, "canonicalized operation around entity "+op.Entity)
	}
	if len(op.Inputs) != 0 {
		res = append(res, fmt.Sprintf("declares %d extracted inputs", len(op.Inputs)))
	}
	if len(op.Outputs) != 0 {
		res = append(res, fmt.Sprintf("exposes %d extracted outputs for planning", len(op.Outputs)))
	}
	return res
}

func opAmbiguities(op *Operation) []string {
	var res []string
	if op.Entity == "" {
		res = append(res, "could not confidently identify a canonical entity from path "+op.Path)
	}
	for _, in := range op.Inputs {
		if in.Confidence == "low" {
			res = append(res, "low-confidence canonical input name for service field "+in.Service)
		}
	}
	return uniqueStrings(res)
}

func existingStepsPayload(steps []Step) []RegisteredStep {
	res := make([]RegisteredStep, 0, len(steps))
	for _, st := range steps {
		res = append(res, st.RegisteredStep)
	}
	return res
}

func resolveBaseURL(doc *openapi.T) string {
	if len(doc.Servers) == 0 || doc.Servers[0] == nil {
		return ""
	}
	url := doc.Servers[0].URL
	for name, variable := range doc.Servers[0].Variables {
		if variable == nil {
			continue
		}
		url = strings.ReplaceAll(url, "{"+name+"}", variable.Default)
	}
	return strings.TrimRight(url, "/")
}

func infoPayload(doc *openapi.T) Info {
	if doc.Info == nil {
		return Info{}
	}
	return Info{
		Title:       doc.Info.Title,
		Version:     doc.Info.Version,
		Description: doc.Info.Description,
	}
}

func dedupeArgs(args []argSpec) []argSpec {
	seen := map[argKey]argSpec{}
	for _, arg := range args {
		key := argKey{
			Name:     arg.Name,
			Location: arg.Location,
		}
		prev, ok := seen[key]
		if !ok || arg.preferredOver(&prev) {
			seen[key] = arg
		}
	}
	res := make([]argSpec, 0, len(seen))
	for _, arg := range seen {
		res = append(res, arg)
	}
	slices.SortFunc(res, func(a, b argSpec) int {
		if cmp := strings.Compare(string(a.Name), string(b.Name)); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Location, b.Location)
	})
	return res
}

func humanizeID(id api.StepID) string {
	parts := strings.Split(string(id), "-")
	for i, part := range parts {
		if part == "" {
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, " ")
}
