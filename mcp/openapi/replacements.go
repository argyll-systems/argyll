package openapi

import (
	"cmp"
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type (
	replacements struct {
		operations []*namedStep
		bases      util.Set[serviceBase]
		servers    util.Set[serviceBase]
	}

	serviceBase struct {
		service serviceID
		url     string
	}
)

const (
	noMatch = iota
	inferredRoute
	inferredID
	declaredRoute
	declaredID
)

// Registered Steps at a declared server show where the service lives. Only another version of
// that base also applies
func (r *replacements) settledServices(existing []Step) util.Set[serviceID] {
	res := util.Set[serviceID]{}
	for i := range existing {
		st := &existing[i]
		if sibling, ok := r.siblingRoute(st); ok && r.atDeclaredBase(sibling.service, st.Path) {
			res.Add(sibling.service)
		}
		for _, op := range r.operations {
			base, ok := op.baseIn(st.Path)
			if ok && base.hosted() && slices.Contains(op.bases, base) {
				res.Add(op.route.service)
			}
		}
	}
	return res
}

// A sibling at another API version is evidence for a move, not the current deployment
func (r *replacements) atDeclaredBase(service serviceID, endpoint string) bool {
	url := routeTemplate(endpoint)
	for base := range r.bases {
		if base.service != service || !base.hosted() {
			continue
		}
		if path, ok := strings.CutPrefix(url, base.url+"/"); ok &&
			unversionedPath("/"+path) == "/"+path {
			return true
		}
	}
	return false
}

func (r *replacements) find(st *Step) *namedStep {
	var matches []*namedStep
	var best int
	for _, op := range r.operations {
		score := r.match(op, st)
		if score == noMatch || score < best {
			continue
		}
		if score > best {
			best = score
			matches = nil
		}
		matches = append(matches, op)
	}
	for _, op := range r.operations {
		if op.op.ID != st.ID || slices.Contains(matches, op) {
			continue
		}
		note := fmt.Sprintf("step ID %s belongs to another endpoint; choose a distinct ID", st.ID)
		if len(matches) == 0 && op.isGuess(st) {
			note = fmt.Sprintf("step ID %s is registered at %s; confirm that it is the same "+
				"service before reusing the ID, or choose a distinct ID", st.ID, st.Path)
		}
		op.op.Ambiguities = append(op.op.Ambiguities, note)
	}
	if len(matches) == 1 {
		match := matches[0]
		if match.isGuess(st) {
			match.op.Ambiguities = append(match.op.Ambiguities, fmt.Sprintf(
				"registered step %s is at %s; confirm that it is the same service "+
					"before replacing it", st.ID, st.Path,
			))
		}
		return match
	}
	for _, op := range matches {
		op.op.Ambiguities = append(op.op.Ambiguities, fmt.Sprintf(
			"multiple operations match registered step %s", st.ID,
		))
	}
	return nil
}

func (r *replacements) match(op *namedStep, st *Step) int {
	sameID := st.ID == op.op.ID
	if sameID && st.Path == "" {
		return inferredID
	}
	base, ok := op.baseIn(st.Path)
	if !ok || !r.bases.Contains(base) {
		return noMatch
	}
	declared := slices.Contains(op.bases, base)
	method := cmp.Or(st.Method, api.DefaultHTTPMethod)
	switch {
	case sameID && declared:
		return declaredID
	case method == op.op.Method && declared:
		return declaredRoute
	case sameID:
		return inferredID
	case method == op.op.Method:
		return inferredRoute
	default:
		return noMatch
	}
}

func (r *replacements) siblingRoute(st *Step) (route, bool) {
	endpoint := routeTemplate(st.Path)
	bases := maps.Clone(r.servers)
	maps.Copy(bases, r.bases)
	var url string
	var matches []route
	for base := range bases {
		path, ok := strings.CutPrefix(endpoint, base.url+"/")
		if !ok || len(base.url) < len(url) {
			continue
		}
		segments := pathSegments(path)
		if !r.covers(base, segments) {
			continue
		}
		if len(base.url) > len(url) {
			url = base.url
			matches = nil
		}
		matches = append(matches, route{
			service:  base.service,
			segments: segments,
		})
	}
	if len(matches) != 1 {
		return route{}, false
	}
	return matches[0], true
}

// A declared server covers its whole path, except a namespace new to the spec, which may be
// another service on the gateway. An inferred base needs a resource in the spec
func (r *replacements) covers(base serviceBase, segments []pathSegment) bool {
	names := segmentNames(segments)
	return len(names) != 0 && slices.ContainsFunc(r.operations, func(op *namedStep) bool {
		own := segmentNames(op.route.segments)
		return op.route.service == base.service && (slices.Equal(own, names) ||
			r.servers.Contains(base) && own.startsWith(namespace(segments)))
	})
}

func (s *namedStep) acceptsBase(base serviceBase) bool {
	if !slices.ContainsFunc(s.bases, serviceBase.hosted) {
		return true
	}
	return slices.ContainsFunc(s.bases, func(own serviceBase) bool {
		// Allow version changes and added deployment prefixes, but not a sibling on the gateway.
		from := own.path()
		to := base.path()
		return own.hosted() && base.hosted() && from[0] == to[0] &&
			(from[1:].endsWith(to[1:]) || to[1:].endsWith(from[1:]))
	})
}

// A registered Step beyond the declared servers, other than at another version, is a guess
func (s *namedStep) isGuess(st *Step) bool {
	base, ok := s.baseIn(st.Path)
	return ok && slices.ContainsFunc(s.bases, serviceBase.hosted) &&
		!slices.ContainsFunc(s.bases, func(own serviceBase) bool {
			return slices.Equal(own.path(), base.path())
		})
}

func (s *namedStep) baseIn(endpoint string) (serviceBase, bool) {
	url, ok := strings.CutSuffix(routeTemplate(endpoint), unversionedPath(s.op.Path))
	return serviceBase{
		service: s.route.service,
		url:     url,
	}, ok && endpoint != ""
}

func (b serviceBase) hosted() bool {
	return b.url != "" && !strings.HasPrefix(b.url, "/")
}

func (b serviceBase) path() resourcePath {
	parts := strings.Split(b.url, "/")
	return append(parts[:1], slices.DeleteFunc(parts[1:], versionSegment.MatchString)...)
}

func (s serviceID) loopback() bool {
	host := string(s)
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	host = strings.Trim(host, "[]")
	return host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		net.ParseIP(host).IsLoopback()
}

func findReplacements(operations []*namedStep, existing []Step) *replacements {
	r := &replacements{
		operations: operations,
		bases:      util.Set[serviceBase]{},
		servers:    util.Set[serviceBase]{},
	}
	declared := util.Set[string]{}
	for _, op := range operations {
		for _, server := range op.servers {
			base, _ := op.baseIn(server + op.op.Path)
			op.bases = append(op.bases, base)
			declared.Add(base.url)
			r.bases.Add(base)
			root := serviceBase{
				service: op.route.service,
				url:     routeTemplate(server),
			}
			if root.hosted() {
				r.servers.Add(root)
			}
		}
	}
	settled := r.settledServices(existing)
	for i := range existing {
		st := &existing[i]
		var candidates []serviceBase
		for _, op := range operations {
			if st.ID != op.op.ID || settled.Contains(op.route.service) && op.isGuess(st) {
				continue
			}
			base, ok := op.baseIn(st.Path)
			if ok && !declared.Contains(base.url) && op.acceptsBase(base) &&
				!slices.Contains(candidates, base) {
				candidates = append(candidates, base)
			}
		}
		if len(candidates) == 1 {
			r.bases.Add(candidates[0])
		}
	}
	return r
}

func namespace(segments []pathSegment) resourcePath {
	end := slices.IndexFunc(segments, func(s pathSegment) bool { return s.keyed })
	if end < 0 {
		end = len(segments) - 1
	}
	return segmentNames(segments[:end])
}

// Leave a version inside the path to the base, so that a version change moves the base
func unversionedPath(path string) string {
	res := routeTemplate(path)
	parts := strings.Split(res, "/")
	for i, part := range parts[:len(parts)-1] {
		if versionSegment.MatchString(part) && parts[i+1] != "{}" {
			res = "/" + strings.Join(parts[i+1:], "/")
		}
	}
	return res
}

func routeTemplate(endpoint string) string {
	host, path := splitEndpoint(endpoint)
	if host != "" {
		path = string(host) + "/" + path
	}
	parts := strings.Split(strings.TrimRight(path, "/"), "/")
	for i, part := range parts {
		if isParamSegment(part) {
			parts[i] = "{}"
		}
	}
	return strings.Join(parts, "/")
}

func splitEndpoint(endpoint string) (serviceID, string) {
	endpoint, _, _ = strings.Cut(endpoint, "?")
	_, rest, ok := strings.Cut(endpoint, "://")
	if !ok {
		return "", endpoint
	}
	host, path, _ := strings.Cut(rest, "/")
	return serviceID(host), path
}
