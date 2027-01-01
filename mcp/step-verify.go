package mcp

import (
	"maps"
	"slices"
	"strings"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

type (
	semanticVerification struct {
		Status string          `json:"status"`
		Issues []semanticIssue `json:"issues,omitempty"`
	}

	semanticIssue struct {
		Expected any        `json:"expected,omitempty"`
		Actual   any        `json:"actual,omitempty"`
		StepID   api.StepID `json:"step_id"`
		Path     string     `json:"path"`
		Kind     string     `json:"kind"`
	}

	// semanticConfig is one script setting to read back. Path holds literal keys, since an
	// Attribute name may itself contain dots
	semanticConfig struct {
		Value any
		Kind  string
		Path  []string
	}
)

func checkMatchPlacement(st map[string]any) error {
	if _, ok := st["match"]; ok {
		return errInvalidParams("put match beside role on a required or Feed Attribute")
	}
	attrs, _ := asMap(st["attributes"])
	for _, name := range slices.Sorted(maps.Keys(attrs)) {
		attr, _ := asMap(attrs[name])
		for _, key := range slices.Sorted(maps.Keys(attr)) {
			if containsMatch(attr[key]) {
				return errInvalidParams(
					"move match from inside attributes." + name + "." + key + " to attributes." +
						name + ".match beside role",
				)
			}
		}
	}
	return nil
}

func containsMatch(v any) bool {
	obj, _ := asMap(v)
	for key, value := range obj {
		if key == "match" || containsMatch(value) {
			return true
		}
	}
	return false
}

func verifyAppliedSemantics(
	proposed []map[string]any, actual map[api.StepID]map[string]any,
) semanticVerification {
	var issues []semanticIssue
	for _, st := range proposed {
		id := api.StepID(stringValue(st["id"]))
		if id == "" {
			continue
		}
		configs := semanticConfigs(st)
		if len(configs) == 0 {
			continue
		}
		readback, ok := actual[id]
		if !ok {
			issues = append(issues, semanticIssue{
				StepID: id,
				Path:   "$",
				Kind:   "missing_step",
			})
			continue
		}
		for _, cfg := range configs {
			got, ok := valueAtPath(readback, cfg.Path)
			if ok && sameJSON(jsonValues{
				current:  got,
				proposed: cfg.Value,
			}) {
				continue
			}
			issues = append(issues, semanticIssue{
				StepID:   id,
				Path:     strings.Join(cfg.Path, "."),
				Kind:     cfg.Kind,
				Expected: cfg.Value,
				Actual:   got,
			})
		}
	}
	if len(issues) != 0 {
		return semanticVerification{
			Status: "failed",
			Issues: issues,
		}
	}
	return semanticVerification{Status: "passed"}
}

func semanticConfigs(st map[string]any) []semanticConfig {
	attrs, ok := asMap(st["attributes"])
	if !ok {
		return nil
	}
	var res []semanticConfig
	for name, raw := range attrs {
		attr, ok := asMap(raw)
		if !ok {
			continue
		}
		base := []string{"attributes", name}
		role := api.AttributeRole(stringValue(attr["role"]))
		switch role {
		case api.RoleRequired, api.RoleOptional:
			res = appendRoleConfigs(res, withKey(base, string(role)), attr[string(role)], "mapping")
			res = appendRoleConfigs(res, base, attr, "match")
		case api.RoleFeed:
			res = appendRoleConfigs(res, base, attr, "match")
		case api.RoleOutput:
			res = appendRoleConfigs(res, withKey(base, "output"), attr["output"], "mapping")
		case api.RoleMetric:
			res = appendRoleConfigs(res, withKey(base, "metric"), attr["metric"], "selector")
		}
	}
	return res
}

func appendRoleConfigs(
	res []semanticConfig, base []string, raw any, keys ...string,
) []semanticConfig {
	cfg, ok := asMap(raw)
	if !ok {
		return res
	}
	for _, key := range keys {
		value, ok := cfg[key]
		if !ok {
			continue
		}
		res = append(res, semanticConfig{
			Path:  withKey(base, key),
			Kind:  key,
			Value: value,
		})
	}
	return res
}

func valueAtPath(root map[string]any, path []string) (any, bool) {
	var curr any = root
	for _, key := range path {
		m, ok := asMap(curr)
		if !ok {
			return nil, false
		}
		curr, ok = m[key]
		if !ok {
			return nil, false
		}
	}
	return curr, true
}

func withKey(path []string, key string) []string {
	return append(path[:len(path):len(path)], key)
}
