package openapi

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	openapi "github.com/getkin/kin-openapi/openapi3"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

type argKey struct {
	Service  string
	Location string
	Schema   string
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
	return resolveServers(doc)[0]
}

func resolveServers(doc *openapi.T) []string {
	var res []string
	for _, server := range doc.Servers {
		if server == nil {
			continue
		}
		url := server.URL
		for name, variable := range server.Variables {
			if variable == nil {
				continue
			}
			url = strings.ReplaceAll(url, "{"+name+"}", variable.Default)
		}
		res = append(res, strings.TrimRight(url, "/"))
	}
	if len(res) == 0 {
		return []string{""}
	}
	return res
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
			Service:  arg.Service,
			Location: arg.Location,
		}
		if arg.Location == "callback" && arg.Source != nil {
			shape, _ := json.Marshal(schemaShape(arg.Source.Value))
			key.Schema = string(shape)
		}
		// Operation parameters follow path parameters and override them by name and location.
		seen[key] = arg
	}
	keys := slices.SortedFunc(maps.Keys(seen), func(a, b argKey) int {
		return cmp.Or(compareArgs(seen[a].Arg, seen[b].Arg), strings.Compare(a.Schema, b.Schema))
	})
	res := make([]argSpec, len(keys))
	for i, key := range keys {
		res[i] = seen[key]
	}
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
