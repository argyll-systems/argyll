package mcp

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type (
	findAttributeInput struct {
		Query   string      `json:"query" jsonschema:"Attribute name, field path or keyword"`
		SpaceID api.SpaceID `json:"space_id,omitempty"`
	}

	impactInput struct {
		ID      api.StepID  `json:"id" jsonschema:"Step to consider removing"`
		SpaceID api.SpaceID `json:"space_id,omitempty" jsonschema:"Limit analysis to a Space"`
	}

	attributeHit struct {
		Name      api.Name     `json:"name"`
		Paths     []string     `json:"paths,omitempty"`
		Providers []api.StepID `json:"providers"`
		Consumers []api.StepID `json:"consumers"`
		Typed     bool         `json:"typed"`
	}

	impactEdge struct {
		Provider     api.StepID        `json:"provider"`
		Consumer     api.StepID        `json:"consumer"`
		Attribute    api.Name          `json:"attribute,omitempty"`
		Role         api.AttributeRole `json:"role,omitempty"`
		Alternatives []api.StepID      `json:"other_providers,omitempty"`
		Feed         api.FeedID        `json:"feed,omitempty"`
		Goal         bool              `json:"goal,omitempty"`
	}
)

func (s *Server) catalog(ctx context.Context, space api.SpaceID) (*api.CatalogState, error) {
	cat, err := readEngine[api.CatalogState](ctx, s, "/engine/catalog")
	if err != nil {
		return nil, err
	}
	if _, ok := cat.Spaces.Defined[space]; !ok && space != api.NoSpace {
		return nil, fmt.Errorf("%w: %s", api.ErrSpaceNotFound, space)
	}
	return cat, nil
}

func (s *Server) findAttribute(ctx context.Context, args findAttributeInput) (any, error) {
	words := searchWords(args.Query)
	if len(words) == 0 {
		return nil, errInvalidParams("provide a search term")
	}
	cat, err := s.catalog(ctx, args.SpaceID)
	if err != nil {
		return nil, err
	}
	steps := scopedSteps(cat, args.SpaceID)
	all := indexAttributes(steps)
	if args.SpaceID == api.NoSpace {
		for name := range cat.Schemas {
			if all[name] == nil {
				all[name] = &attributeHit{Name: name}
			}
		}
	}
	hits := []*attributeHit{}
	for _, name := range slices.Sorted(maps.Keys(all)) {
		h := all[name]
		if sch := cat.Schemas[name]; sch != nil {
			compiled, err := compileSchema(sch)
			if err != nil {
				return nil, err
			}
			h.Typed = true
			h.Paths = matchingFields(compiled, name, words)
		}
		if len(h.Paths) > 0 || containsWords(string(name), words) {
			hits = append(hits, h)
		}
	}
	return map[string]any{"attributes": hits}, nil
}

func (s *Server) assessImpact(ctx context.Context, args impactInput) (any, error) {
	cat, err := s.catalog(ctx, args.SpaceID)
	if err != nil {
		return nil, err
	}
	steps := scopedSteps(cat, args.SpaceID)
	if steps[args.ID] == nil {
		return nil, fmt.Errorf("%w: %s in selected scope", api.ErrStepNotFound, args.ID)
	}
	attrs := indexAttributes(steps)
	parents := map[api.StepID][]api.StepID{}
	readers := map[api.FeedID][]api.StepID{}
	for _, id := range slices.Sorted(maps.Keys(steps)) {
		st := steps[id]
		for _, attr := range st.Attributes {
			if attr.IsFeed() {
				fid := attr.FeedID()
				readers[fid] = append(readers[fid], id)
			}
		}
		if st.Flow == nil {
			continue
		}
		for _, sid := range st.Flow.Goals.AllSteps() {
			parents[sid] = append(parents[sid], id)
		}
	}
	for fid, ids := range readers {
		readers[fid] = slices.Compact(ids)
	}
	ids := slices.Sorted(maps.Keys(cat.Feeds))
	feeds := map[api.FeedID]bool{}
	seen := map[api.StepID]bool{args.ID: true}
	queue := []api.StepID{args.ID}
	var edges []impactEdge
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		start := len(edges)
		edges = append(edges, dependentSteps(steps, attrs, id)...)
		for _, sid := range parents[id] {
			edges = append(edges, impactEdge{
				Provider: id,
				Consumer: sid,
				Goal:     true,
			})
		}
		for _, fid := range ids {
			f := cat.Feeds[fid]
			if !f.Folds(steps[id], cat.Spaces.Selected[f.SpaceID]) {
				continue
			}
			feeds[fid] = true
			for _, sid := range readers[fid] {
				edges = append(edges, impactEdge{
					Provider: id,
					Consumer: sid,
					Feed:     fid,
				})
			}
		}
		for _, edge := range edges[start:] {
			if !seen[edge.Consumer] {
				seen[edge.Consumer] = true
				queue = append(queue, edge.Consumer)
			}
		}
	}
	delete(seen, args.ID)
	return map[string]any{
		"step_id":              args.ID,
		"potentially_affected": slices.Sorted(maps.Keys(seen)),
		"feeds":                slices.Sorted(maps.Keys(feeds)),
		"dependencies":         edges,
	}, nil
}

func searchWords(text string) []string {
	text = strings.NewReplacer("'s", "", "’s", "").Replace(strings.ToLower(text))
	return strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func containsWords(text string, words []string) bool {
	text = strings.ToLower(text)
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) })
}

func countWords(used util.Set[string], words []string) int {
	n := 0
	for _, w := range words {
		if used.Contains(w) {
			n++
		}
	}
	return n
}

func outputPaths(sch *api.Schema, name api.Name, words []string) ([]string, error) {
	if sch == nil {
		return []string{string(name)}, nil
	}
	compiled, err := compileSchema(sch)
	if err != nil {
		return nil, err
	}
	return matchingFields(compiled, name, words), nil
}

func namedFields(sch *api.Schema, name api.Name, words []string) ([]string, error) {
	paths, err := outputPaths(sch, name, words)
	if err != nil {
		return nil, err
	}
	var res []string
	for _, path := range paths {
		if n := len(res); n > 0 && strings.HasPrefix(path, res[n-1]) {
			continue
		}
		if countWords(util.SetOf(searchWords(path)...), words) == len(words) {
			res = append(res, path)
		}
	}
	return res, nil
}

func mentionedFields(cat *api.CatalogState, space api.SpaceID, text string) ([]string, error) {
	var res []string
	used := util.SetOf(searchWords(text)...)
	attrs := indexAttributes(scopedSteps(cat, space))
	best := 1
	for _, out := range slices.Sorted(maps.Keys(attrs)) {
		if len(attrs[out].Providers) == 0 {
			continue
		}
		paths, err := outputPaths(cat.Schemas[out], out, nil)
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			field := searchWords(path[strings.LastIndex(path, ".")+1:])
			n := countWords(used, searchWords(path))
			if countWords(used, field) < len(field) || n < best {
				continue
			}
			if n > best {
				res = nil
			}
			best = n
			res = append(res, path)
		}
	}
	return res, nil
}

func matchingFields(root *jsonschema.Schema, name api.Name, words []string) []string {
	paths := map[string]bool{}
	stack := map[*jsonschema.Schema]bool{}
	var visit func(*jsonschema.Schema, string)
	visit = func(sch *jsonschema.Schema, path string) {
		if sch == nil || stack[sch] {
			return
		}
		stack[sch] = true
		defer delete(stack, sch)
		if containsWords(path+" "+sch.Title+" "+sch.Description, words) {
			paths[path] = true
		}
		for key, field := range sch.Properties {
			visit(field, path+"."+key)
		}
		visit(sch.Items2020, path+"[]")
		visit(sch.Ref, path)
		for _, sub := range slices.Concat(sch.OneOf, sch.AnyOf, sch.AllOf) {
			visit(sub, path)
		}
	}
	visit(root, string(name))
	return slices.Sorted(maps.Keys(paths))
}

func indexAttributes(steps api.Steps) map[api.Name]*attributeHit {
	all := map[api.Name]*attributeHit{}
	for _, id := range slices.Sorted(maps.Keys(steps)) {
		for name, attr := range steps[id].Attributes {
			if !attr.IsConsumer() && !attr.IsProducer() {
				continue
			}
			if all[name] == nil {
				all[name] = &attributeHit{Name: name}
			}
			h := all[name]
			if attr.IsProducer() {
				h.Providers = append(h.Providers, id)
				continue
			}
			h.Consumers = append(h.Consumers, id)
		}
	}
	return all
}

func dependentSteps(
	steps api.Steps, attrs map[api.Name]*attributeHit, id api.StepID,
) []impactEdge {
	var deps []impactEdge
	st := steps[id]
	for _, name := range slices.Sorted(maps.Keys(st.Attributes)) {
		if !st.Attributes[name].IsProducer() || len(attrs[name].Consumers) == 0 {
			continue
		}
		h := attrs[name]
		others := api.Remove(h.Providers, func(sid api.StepID) bool { return sid == id })
		for _, sid := range h.Consumers {
			deps = append(deps, impactEdge{
				Provider:     id,
				Consumer:     sid,
				Attribute:    name,
				Role:         steps[sid].Attributes[name].Role,
				Alternatives: others,
			})
		}
	}
	return deps
}
