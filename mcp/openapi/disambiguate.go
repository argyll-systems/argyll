package openapi

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type (
	nameResolver struct {
		resources   *resourceIndex
		fields      map[*resource]util.Set[string]
		uses        originIndex
		producers   originIndex
		keys        util.Set[origin]
		bareKeys    util.Set[origin]
		blocked     util.Set[origin]
		established originIndex
		registered  util.Set[api.Name]
		spellings   map[api.Name]util.Set[api.Name]
		steps       []*namedStep
		naming      AttributeNaming
	}

	originIndex map[api.Name]util.Set[origin]

	namedStep struct {
		op       *Operation
		owner    *resource
		key      string
		inputs   []*namedArg
		outputs  []*namedArg
		previous []*namedStep
		servers  []string
		bases    []serviceBase
		route    route
		replaced bool
	}

	namedArg struct {
		*Arg
		origin     origin
		extracted  api.Name
		qualified  api.Name
		output     bool
		identified bool
		unresolved bool
		linked     bool
		settled    bool
	}

	origin struct {
		resource *resource
		step     string
		field    string
	}
)

const (
	idField  = "id"
	idSuffix = "_" + idField
	allItems = "[]"
)

func (n *nameResolver) addRegistered(existing []Step) {
	r := findReplacements(n.steps, existing)
	var foreign []*namedStep
	for i := range existing {
		st := &existing[i]
		named := &namedStep{key: "registered " + string(st.ID)}
		if match := r.find(st); match != nil {
			named.route = match.route
			named.replaced = true
			match.op.Replaces = append(match.op.Replaces, st.ID)
			match.previous = append(match.previous, named)
		} else if sibling, ok := r.siblingRoute(st); ok {
			named.route = sibling
		} else {
			host, path := splitEndpoint(st.Path)
			named.route = route{
				service:  "registered " + host,
				segments: pathSegments(path),
			}
			foreign = append(foreign, named)
		}
		for _, name := range slices.Concat(st.Required, st.Optional, st.Other) {
			n.registered.Add(name)
			named.inputs = append(named.inputs, &namedArg{Arg: &Arg{
				Name:    name,
				Service: st.ServiceNames[name],
			}})
		}
		for _, name := range st.Outputs {
			n.registered.Add(name)
			named.outputs = append(named.outputs, &namedArg{
				Arg: &Arg{
					Name:    name,
					Service: st.ServiceNames[name],
				},
				output: true,
			})
		}
		n.steps = append(n.steps, named)
	}
	separateServices(foreign)
}

func (n *nameResolver) identify() {
	routes := make([]route, len(n.steps))
	for i, st := range n.steps {
		routes[i] = st.route
	}
	n.resources = indexResources(routes)
	for _, st := range n.steps {
		st.owner = n.resources.owner(st.route.service, st.route.segments)
		if st.owner == nil {
			continue
		}
		if n.fields[st.owner] == nil {
			n.fields[st.owner] = util.Set[string]{}
		}
		for _, arg := range slices.Concat(st.inputs, st.outputs) {
			name := canonicalName(string(arg.Name), "")
			n.fields[st.owner].Add(st.owner.fieldName(string(name)))
		}
	}
	for _, st := range n.steps {
		for _, arg := range slices.Concat(st.inputs, st.outputs) {
			n.identifyArg(st, arg)
		}
		for _, out := range st.outputs {
			for _, in := range st.inputs {
				if out.echoes(st, in) {
					out.Echo = true
					break
				}
				if out.origin.field != idField && in.extracted == out.qualified {
					n.blocked.Add(out.origin)
				}
			}
		}
		for _, arg := range slices.Concat(st.inputs, st.outputs) {
			name := arg.normalize(arg.Name)
			if st.op == nil || arg.origin.resource != st.owner || arg.origin.field == idField {
				n.established.add(name, arg.origin)
			}
			if st.op == nil && arg.output && arg.Name == idField {
				n.bareKeys.Add(arg.origin)
			}
			if st.replaced {
				continue
			}
			n.uses.add(name, arg.origin)
			if !arg.output || arg.Echo {
				continue
			}
			n.producers.add(name, arg.origin)
			if arg.Name == idField || st.owner != nil && arg.origin.resource == st.owner &&
				arg.origin.field == idField {
				n.keys.Add(arg.origin)
			}
		}
	}
}

func (n *nameResolver) identifyArg(st *namedStep, arg *namedArg) {
	name := string(canonicalName(string(arg.Name), ""))
	arg.extracted = arg.Name
	arg.origin = origin{
		step:  st.key,
		field: name,
	}
	if st.owner != nil {
		field := st.owner.fieldName(name)
		arg.origin = origin{
			resource: st.owner,
			field:    field,
		}
		arg.qualified = st.owner.qualify(field)
		if field != name {
			arg.identified = true
			return
		}
	}
	res, field := n.findReference(st.route.service, name, arg.output)
	switch len(res) {
	case 0:
	case 1:
		arg.origin = origin{
			resource: res[0],
			field:    field,
		}
		arg.qualified = res[0].qualify(field)
		arg.identified = true
	default:
		// The field is known even when several resources could own it.
		arg.origin = origin{
			step:  st.key,
			field: field,
		}
		arg.unresolved = true
	}
}

func (n *nameResolver) findReference(
	service serviceID, name string, output bool,
) ([]*resource, string) {
	if entity, ok := strings.CutSuffix(name, idSuffix); ok {
		return n.resources.find(service, entity), idField
	}
	if res := n.resources.find(service, name); len(res) != 0 {
		return res, ""
	}
	if output {
		return nil, ""
	}
	if res := n.collections(service, name); len(res) != 0 {
		return res, allItems
	}
	for i, c := range name {
		if c != '_' {
			continue
		}
		field := name[i+1:]
		res := slices.DeleteFunc(
			n.resources.find(service, name[:i]), func(r *resource) bool {
				return !n.fields[r].Contains(field)
			},
		)
		if len(res) != 0 {
			return res, field
		}
	}
	return nil, ""
}

func (n *nameResolver) collections(service serviceID, name string) []*resource {
	var local, all []*resource
	for _, r := range n.resources.distinct {
		if !n.fields[r].Contains(allItems) ||
			name != pluralName(r.label) && name != pluralName(r.entity()) {
			continue
		}
		if r.service == service {
			local = append(local, r)
		}
		all = append(all, r)
	}
	if len(local) != 0 {
		return local
	}
	return all
}

// When an established name draws a single producer to it, its bare consumers follow
func (n *nameResolver) linkConsumers() {
	incoming := map[api.Name][]*namedArg{}
	catalog := map[api.Name][]*namedArg{}
	for _, st := range n.steps {
		if st.replaced {
			continue
		}
		for _, out := range st.outputs {
			if out.Echo || out.unresolved || n.producers[out.Name].Len() != 1 {
				continue
			}
			if st.op == nil {
				if field := catalogField(st, out); field != "" {
					catalog[field] = append(catalog[field], out)
				}
			} else if n.naming == NamingAuto && n.needsQualifier(out) && out.available(st.outputs) {
				incoming[out.Name] = append(incoming[out.Name], out)
			}
		}
	}
	for _, st := range n.steps {
		if st.op == nil {
			continue
		}
		for _, arg := range slices.Concat(st.inputs, st.outputs) {
			ownKey := arg.origin.field == idField && arg.origin.resource == st.owner
			if !arg.identified && !arg.unresolved && !arg.settled && !ownKey &&
				(!arg.output || arg.Echo) {
				n.linkConsumer(linkConsumerArgs{
					step:     st,
					arg:      arg,
					incoming: incoming[arg.Name],
					catalog:  catalog[arg.Name],
				})
			}
		}
	}
}

type linkConsumerArgs struct {
	step     *namedStep
	arg      *namedArg
	incoming []*namedArg
	catalog  []*namedArg
}

func (n *nameResolver) linkConsumer(args linkConsumerArgs) {
	arg := args.arg
	outs := args.incoming
	if len(outs) == 0 {
		if n.naming == NamingAuto {
			args.step.suggest(arg, args.catalog)
			return
		}
		if n.producers[arg.Name].Len() != 0 {
			return
		}
		outs = args.catalog
	}
	if len(outs) == 0 {
		return
	}
	out := singleOrigin(outs)
	if out == nil {
		arg.unresolved = true
		return
	}
	arg.linked = n.isShared(arg) || arg.origin != out.origin
	arg.identified = true
	arg.qualified = out.qualified
	arg.origin = out.origin
}

// One concept keeps one spelling, so a normalized name gives way to its registered form
func (n *nameResolver) findSpellings() {
	for _, st := range n.steps {
		if st.replaced {
			continue
		}
		for _, arg := range slices.Concat(st.inputs, st.outputs) {
			spelled := arg.Name
			if arg.settled {
				spelled = arg.qualified
			}
			name := arg.normalize(spelled)
			if name == spelled || n.registered.Contains(name) {
				continue
			}
			if n.spellings[name] == nil {
				n.spellings[name] = util.Set[api.Name]{}
			}
			n.spellings[name].Add(spelled)
		}
	}
}

func (n *nameResolver) rename(st *namedStep, args []*namedArg) {
	for _, arg := range args {
		if !arg.unresolved && n.keepKey(st, arg) {
			continue
		}
		if !arg.unresolved && !n.needsQualifier(arg) {
			n.noteShared(st, arg)
			arg.Name = n.spelling(arg.Name)
			continue
		}
		available := !arg.unresolved && arg.available(args)
		if available && n.naming != NamingAsk {
			name := n.spelling(arg.qualified)
			field := "service field " + arg.Service
			if arg.Service == "" {
				field = "the response body"
			}
			st.op.Rationale = append(
				st.op.Rationale, fmt.Sprintf("named %s as attribute %s", field, name),
			)
			if arg.linked {
				st.op.Ambiguities = append(st.op.Ambiguities, fmt.Sprintf(
					"attribute %s takes %s, which different resources share, "+
						"so confirm it means the same value",
					name, field,
				))
			}
			arg.Name = name
			continue
		}
		if arg.Echo {
			continue
		}
		if available {
			arg.SuggestedName = arg.qualified
		}
		st.markAmbiguous(arg)
	}
}

// Keep one registered bare key consistent across all operations for its resource
func (n *nameResolver) keepKey(st *namedStep, arg *namedArg) bool {
	if n.naming == NamingQualified || !n.bareKeys.Contains(arg.origin) ||
		arg.settled && arg.Name != arg.qualified {
		return false
	}
	if n.bareKeys.Len() > 1 {
		st.op.Ambiguities = append(
			st.op.Ambiguities,
			"multiple registered resources produce id; review every consumer before applying",
		)
		return false
	}
	if n.naming == NamingAsk && n.uses[idField].Len() > 1 {
		return false
	}
	if n.naming == NamingAsk && arg.Name != idField {
		if !arg.Echo {
			arg.SuggestedName = idField
			st.markAmbiguous(arg)
		}
		return true
	}
	if arg.Name != idField {
		if n.registered.Contains(arg.Name) {
			st.markAmbiguous(arg)
			return true
		}
		st.op.Rationale = append(st.op.Rationale, fmt.Sprintf(
			"kept registered attribute id for service field %s", arg.Service,
		))
		arg.Name = idField
	}
	n.noteShared(st, arg)
	return true
}

func (n *nameResolver) needsQualifier(arg *namedArg) bool {
	if arg.settled || arg.identified {
		return arg.Name != arg.qualified
	}
	if n.naming == NamingQualified {
		key := strings.HasSuffix(string(arg.Name), idSuffix) && n.registered.Contains(arg.Name)
		return !key || arg.output && !arg.Echo
	}
	producers := n.producers[arg.Name]
	if arg.Name == idField {
		producers = n.keys
	}
	if producers.Len() > 1 || n.naming == NamingAsk && n.uses[arg.Name].Len() > 1 {
		return true
	}
	// A consumer follows its producer's rename in linkConsumers. Another input
	// cannot independently draw it away from the sole producer.
	if n.naming == NamingAuto && (!arg.output || arg.Echo) &&
		producers.Len() == 1 && arg.origin.field != idField {
		return false
	}
	if arg.origin.field != idField && n.producers[arg.qualified].Contains(arg.origin) {
		return false
	}
	return !n.blocked.Contains(arg.origin) && !n.registered.Contains(arg.Name) &&
		n.established[arg.qualified].Contains(arg.origin)
}

func (n *nameResolver) isShared(arg *namedArg) bool {
	return !arg.identified && !arg.Echo && n.uses[arg.Name].Len() > 1
}

func (n *nameResolver) noteShared(st *namedStep, arg *namedArg) {
	if n.isShared(arg) {
		st.confirmShared(n.spelling(arg.Name))
	}
}

func (n *nameResolver) spelling(name api.Name) api.Name {
	if n.spellings[name].Len() == 1 {
		for registered := range n.spellings[name] {
			return registered
		}
	}
	return name
}

func (n *nameResolver) checkOrigins() {
	origins := originIndex{}
	producers := originIndex{}
	qualified := util.Set[api.Name]{}
	fields := map[api.Name]string{}
	conflicts := util.Set[api.Name]{}
	for _, st := range n.steps {
		if st.replaced {
			continue
		}
		for _, arg := range slices.Concat(st.inputs, st.outputs) {
			if arg.Echo || arg.unresolved {
				continue
			}
			if !arg.settled || arg.output {
				origins.add(arg.Name, arg.origin)
			}
			if arg.Name == arg.qualified && !arg.settled {
				qualified.Add(arg.Name)
			}
			if !arg.output {
				continue
			}
			producers.add(arg.Name, arg.origin)
			if st.op == nil || arg.origin.resource != st.owner || arg.origin.field == idField {
				continue
			}
			if prev, ok := fields[arg.Name]; ok && prev != arg.Service {
				conflicts.Add(arg.Name)
			}
			fields[arg.Name] = arg.Service
		}
	}
	for _, st := range n.steps {
		if st.op == nil {
			continue
		}
		for _, arg := range slices.Concat(st.inputs, st.outputs) {
			if arg.Echo || arg.Ambiguous {
				continue
			}
			if producers[arg.Name].Len() > 1 || conflicts.Contains(arg.Name) ||
				qualified.Contains(arg.Name) && origins[arg.Name].Len() > 1 {
				st.markAmbiguous(arg)
			} else if !arg.output && !arg.identified && !arg.settled &&
				producers[arg.Name].Len() == 1 && !producers[arg.Name].Contains(arg.origin) {
				st.confirmShared(arg.Name)
			}
		}
	}
}

func (o originIndex) add(name api.Name, src origin) {
	if o[name] == nil {
		o[name] = util.Set[origin]{}
	}
	o[name].Add(src)
}

// Use the replaced Step's declarations before considering other producers. A
// removed output leaves its consumer unsatisfied even if another Step has a bare match
func (s *namedStep) restoreNames(naming AttributeNaming) {
	args := slices.Concat(s.inputs, s.outputs)
	for _, arg := range args {
		if arg.Echo && s.declaresOutput(arg) {
			arg.Echo = false
		}
		names := s.declaredNames(arg, args)
		if len(names) == 0 {
			continue
		}
		prev := names[0]
		if slices.ContainsFunc(names, func(other *namedArg) bool {
			return other.Name != prev.Name
		}) {
			arg.unresolved = true
			continue
		}
		if prev.Name == idField || naming == NamingQualified && string(prev.Name) == arg.Service {
			continue
		}
		if prev.Name != arg.extracted {
			arg.identified = true
			if prev.identified && !prev.unresolved {
				arg.origin = prev.origin
			}
		} else if naming == NamingAsk || naming == NamingQualified && !arg.unresolved {
			continue
		}
		arg.settled = true
		arg.unresolved = false
		arg.qualified = prev.Name
	}
}

func (s *namedStep) declaresOutput(arg *namedArg) bool {
	return slices.ContainsFunc(s.previous, func(prev *namedStep) bool {
		return slices.ContainsFunc(prev.outputs, func(out *namedArg) bool {
			return out.Name != idField && out.carries(arg) &&
				!slices.ContainsFunc(prev.inputs, func(in *namedArg) bool {
					return in.Name == out.Name
				})
		})
	})
}

func (s *namedStep) declaredNames(arg *namedArg, args []*namedArg) []*namedArg {
	output := arg.output && !arg.Echo
	var exact, inferred []*namedArg
	for _, step := range s.previous {
		declared := step.inputs
		if output {
			declared = step.outputs
		}
		for _, prev := range declared {
			if prev.carries(arg) {
				exact = append(exact, prev)
			} else if prev.implies(arg) && !slices.ContainsFunc(args, func(other *namedArg) bool {
				return other.output == output && !other.Echo && other.extracted == prev.Name
			}) {
				inferred = append(inferred, prev)
			}
		}
	}
	if len(exact) != 0 {
		return exact
	}
	return inferred
}

// A shared field name alone does not identify a value, so a new consumer keeps its own name
func (s *namedStep) suggest(arg *namedArg, outs []*namedArg) {
	if arg.output {
		return
	}
	for _, out := range outs {
		s.op.Ambiguities = append(s.op.Ambiguities, fmt.Sprintf(
			"registered attribute %s may supply service field %s, so use that name only if "+
				"it means the same value", out.qualified, arg.Service,
		))
	}
}

func (s *namedStep) confirmShared(name api.Name) {
	s.op.Ambiguities = append(s.op.Ambiguities, fmt.Sprintf(
		"attribute %s is shared by different resources, so confirm it means the same value", name,
	))
}

func (s *namedStep) markAmbiguous(arg *namedArg) {
	arg.Ambiguous = true
	s.op.Ambiguities = append(s.op.Ambiguities, fmt.Sprintf(
		"attribute %s may name different values across operations", arg.Name,
	))
}

func (s *namedStep) finish() {
	args := slices.Concat(s.inputs, s.outputs)
	for i, arg := range args {
		for _, prev := range args[:i] {
			if !arg.collides(prev) {
				continue
			}
			prev.Ambiguous = true
			arg.Ambiguous = true
			s.op.Ambiguities = append(s.op.Ambiguities, fmt.Sprintf(
				"multiple fields map to attribute %s in %s", arg.Name, s.op.ID,
			))
		}
	}
	for _, out := range s.outputs {
		if out.Echo {
			s.op.Ambiguities = append(s.op.Ambiguities, fmt.Sprintf(
				"attribute %s is both an input and an output of %s", out.Name, s.op.ID,
			))
		}
	}
	s.op.Ambiguities = uniqueStrings(s.op.Ambiguities)
	slices.SortFunc(s.op.Inputs, compareArgs)
	slices.SortFunc(s.op.Outputs, compareArgs)
}

func (a *namedArg) echoes(st *namedStep, in *namedArg) bool {
	if st.op == nil || a.Service == "" || a.unresolved || in.unresolved ||
		a.origin != in.origin || !a.sameType(in) {
		return false
	}
	if a.origin.field == idField && a.origin.resource == st.owner {
		// A creation operation may allocate a new key for a copy of the input resource.
		return st.op.Method != http.MethodPost
	}
	return a.Service == in.Service
}

func (a *namedArg) sameType(other *namedArg) bool {
	return a.Type == other.Type || a.Type == "any" || other.Type == "any"
}

func (a *namedArg) collides(other *namedArg) bool {
	if a.Name != other.Name || a.Echo || other.Echo {
		return false
	}
	if a.output || other.output {
		return a.output != other.output || a.Location == other.Location
	}
	return a.Location == other.Location || a.Service != other.Service ||
		a.origin != other.origin || !a.sameType(other)
}

func (a *namedArg) carries(arg *namedArg) bool {
	if a.Service != "" {
		return a.Service == arg.Service
	}
	return a.Name == arg.extracted || string(a.Name) == arg.Service
}

func (a *namedArg) implies(arg *namedArg) bool {
	return a.Service == "" && !arg.identified && a.origin.field != idField &&
		(a.Name == a.qualified || a.unresolved) && api.Name(a.origin.field) == arg.extracted
}

// A Mapping makes the Attribute name independent of the service field, unless the name only adds
// the resource to that field
func (a *namedArg) normalize(name api.Name) api.Name {
	res := canonicalName(string(name), "")
	field := canonicalName(a.Service, "")
	if field != "" && field != idField && field != res &&
		(a.origin.resource == nil || a.origin.resource.fieldName(string(res)) != string(field)) {
		return name
	}
	return res
}

func (a *namedArg) available(args []*namedArg) bool {
	return a.settled || a.qualified != "" && !slices.ContainsFunc(args, func(other *namedArg) bool {
		return other.extracted != a.extracted &&
			(other.extracted == a.qualified || other.qualified == a.qualified)
	})
}

func (r *resource) fieldName(name string) string {
	for _, own := range []string{r.label, r.entity()} {
		if name == own {
			return ""
		}
		if name == pluralName(own) {
			return allItems
		}
		if field, ok := strings.CutPrefix(name, own+"_"); ok {
			return field
		}
	}
	return name
}

func (r *resource) qualify(field string) api.Name {
	switch field {
	case "":
		return api.Name(r.label)
	case allItems:
		return api.Name(pluralName(r.label))
	default:
		return api.Name(r.label + "_" + field)
	}
}

func disambiguate(results []Result, existing []Step, naming AttributeNaming) {
	n := &nameResolver{
		fields:      map[*resource]util.Set[string]{},
		uses:        originIndex{},
		producers:   originIndex{},
		keys:        util.Set[origin]{},
		bareKeys:    util.Set[origin]{},
		blocked:     util.Set[origin]{},
		established: originIndex{},
		registered:  util.Set[api.Name]{},
		spellings:   map[api.Name]util.Set[api.Name]{},
		steps:       operationSteps(results),
		naming:      naming,
	}
	n.addRegistered(existing)
	n.identify()
	for _, st := range n.steps {
		if len(st.previous) != 0 {
			st.restoreNames(naming)
		}
	}
	if naming != NamingQualified {
		n.linkConsumers()
	}
	if naming != NamingAsk {
		n.findSpellings()
	}
	for _, st := range n.steps {
		if st.op != nil {
			n.rename(st, st.inputs)
			n.rename(st, st.outputs)
		}
	}
	n.checkOrigins()
	for _, st := range n.steps {
		if st.op != nil {
			st.finish()
		}
	}
}

func operationSteps(results []Result) []*namedStep {
	var res []*namedStep
	services := documentServices(results)
	for i := range results {
		document := "document " + strconv.Itoa(i)
		for j := range results[i].Operations {
			op := &results[i].Operations[j]
			st := &namedStep{
				op:      op,
				servers: results[i].servers,
				key:     document + " " + string(op.ID),
				route: route{
					service:  services[i],
					segments: pathSegments(op.Path),
				},
			}
			for k := range op.Inputs {
				st.inputs = append(st.inputs, &namedArg{Arg: &op.Inputs[k]})
			}
			for k := range op.Outputs {
				st.outputs = append(st.outputs, &namedArg{
					Arg:    &op.Outputs[k],
					output: true,
				})
			}
			res = append(res, st)
		}
	}
	return res
}

// Documents that declare the same server describe one service. A loopback address differs for
// each reader, so it counts only when listed first
func documentServices(results []Result) []serviceID {
	res := make([]serviceID, len(results))
	shared := map[string]serviceID{}
	for i := range results {
		service := serviceID("document " + strconv.Itoa(i))
		res[i] = service
		for j, server := range results[i].servers {
			host, _ := splitEndpoint(server)
			if host == "" || j != 0 && host.loopback() {
				continue
			}
			url := routeTemplate(server)
			if prev, ok := shared[url]; ok && prev != service {
				for k := range res {
					if res[k] == prev {
						res[k] = service
					}
				}
				for k := range shared {
					if shared[k] == prev {
						shared[k] = service
					}
				}
			}
			shared[url] = service
		}
	}
	return res
}

// Services that share a gateway differ in the path ahead of their first key
func separateServices(steps []*namedStep) {
	bases := map[serviceID][]resourcePath{}
	for _, st := range steps {
		if slices.ContainsFunc(st.route.segments, func(s pathSegment) bool { return s.keyed }) {
			bases[st.route.service] = append(bases[st.route.service], namespace(st.route.segments))
		}
	}
	for _, paths := range bases {
		slices.SortFunc(paths, func(a, b resourcePath) int { return len(a) - len(b) })
	}
	for _, st := range steps {
		paths := bases[st.route.service]
		if i := slices.IndexFunc(paths, segmentNames(st.route.segments).startsWith); i >= 0 {
			st.route.service += serviceID("/" + strings.Join(paths[i], "/"))
		}
	}
}

func singleOrigin(args []*namedArg) *namedArg {
	if len(args) == 0 || slices.ContainsFunc(args, func(arg *namedArg) bool {
		return arg.origin != args[0].origin
	}) {
		return nil
	}
	return args[0]
}

func catalogField(st *namedStep, out *namedArg) api.Name {
	field := api.Name(out.origin.field)
	if st.owner == nil || out.origin.resource != st.owner || out.qualified != out.Name ||
		field == idField || field == allItems {
		return ""
	}
	return field
}

func compareArgs(a, b Arg) int {
	if cmp := strings.Compare(string(a.Name), string(b.Name)); cmp != 0 {
		return cmp
	}
	if cmp := strings.Compare(a.Location, b.Location); cmp != 0 {
		return cmp
	}
	return strings.Compare(a.Service, b.Service)
}
