package openapi

import (
	"cmp"
	"slices"
	"strings"
)

type (
	resourceIndex struct {
		owners   map[resourceKey]*resource
		distinct []*resource
	}

	resource struct {
		service serviceID
		label   string
		path    resourcePath
		prefix  int
		defined bool
	}

	resourceKey struct {
		service serviceID
		path    string
	}

	route struct {
		service  serviceID
		segments []pathSegment
	}

	pathSegment struct {
		name  string
		keyed bool
	}

	resourcePath []string

	serviceID string
)

func (r *resourceIndex) addService(service serviceID, paths [][]pathSegment) {
	prefix := sharedPrefix(paths)
	found := map[string]*resource{}
	for _, segments := range paths {
		names := segmentNames(segments)
		for i, seg := range segments {
			last := i == len(segments)-1
			if !seg.keyed && !last {
				continue
			}
			path := names[:i+1]
			key := strings.Join(path, "/")
			if found[key] == nil {
				found[key] = &resource{
					service: service,
					path:    path,
					prefix:  min(prefix, i),
				}
			}
			found[key].defined = found[key].defined || last
		}
	}
	for path, res := range found {
		owner := res
		for _, other := range found {
			if len(other.local()) < len(owner.local()) && res.local().endsWith(other.local()) {
				owner = other
			}
		}
		r.owners[resourceKey{
			service: service,
			path:    path,
		}] = owner
		owner.defined = owner.defined || res.defined
		if owner == res {
			r.distinct = append(r.distinct, res)
		}
	}
}

func (r *resourceIndex) owner(service serviceID, segments []pathSegment) *resource {
	return r.owners[resourceKey{
		service: service,
		path:    strings.Join(segmentNames(segments), "/"),
	}]
}

func (r *resourceIndex) find(service serviceID, name string) []*resource {
	var local, defined, mentioned []*resource
	for _, res := range r.distinct {
		switch {
		case !res.named(name):
		case !res.defined:
			mentioned = append(mentioned, res)
		case res.service == service:
			local = append(local, res)
		default:
			defined = append(defined, res)
		}
	}
	switch {
	case len(local) != 0:
		return local
	case len(defined) != 0:
		return defined
	default:
		return mentioned[:min(len(mentioned), 1)]
	}
}

func (r *resourceIndex) findLabel(res *resource) string {
	for n := 1; n < len(res.path); n++ {
		suffix := res.path[len(res.path)-n:]
		if !slices.ContainsFunc(r.distinct, func(other *resource) bool {
			return other.defined && !slices.Equal(other.path, res.path) &&
				other.path.endsWith(suffix)
		}) {
			return strings.Join(suffix, "_")
		}
	}
	return strings.Join(res.path, "_")
}

func (r *resource) entity() string {
	return r.path[len(r.path)-1]
}

func (r *resource) named(name string) bool {
	return name == r.entity() || name == r.label
}

func (r *resource) local() resourcePath {
	return r.path[r.prefix:]
}

func (r resourcePath) startsWith(prefix resourcePath) bool {
	return len(r) >= len(prefix) && slices.Equal(r[:len(prefix)], prefix)
}

func (r resourcePath) endsWith(suffix resourcePath) bool {
	n := len(r) - len(suffix)
	return n >= 0 && slices.Equal(r[n:], suffix)
}

func indexResources(routes []route) *resourceIndex {
	byService := map[serviceID][][]pathSegment{}
	for _, r := range routes {
		if len(r.segments) != 0 {
			byService[r.service] = append(byService[r.service], r.segments)
		}
	}
	res := &resourceIndex{owners: map[resourceKey]*resource{}}
	for service, paths := range byService {
		res.addService(service, paths)
	}
	slices.SortFunc(res.distinct, func(a, b *resource) int {
		return cmp.Or(cmp.Compare(a.service, b.service), slices.Compare(a.path, b.path))
	})
	for _, r := range res.distinct {
		r.label = res.findLabel(r)
	}
	return res
}

func pathSegments(path string) []pathSegment {
	var res []pathSegment
	for part := range strings.SplitSeq(path, "/") {
		if isParamSegment(part) && len(res) != 0 {
			res[len(res)-1].keyed = true
		}
		if part == "" || isParamSegment(part) || versionSegment.MatchString(part) {
			continue
		}
		part = slugWord(part)
		if part == "" || strings.HasPrefix(part, "by_") || actionWords.Contains(part) {
			continue
		}
		res = append(res, pathSegment{name: singularize(part)})
	}
	return res
}

func segmentNames(segments []pathSegment) resourcePath {
	res := make(resourcePath, len(segments))
	for i, seg := range segments {
		res[i] = seg.name
	}
	return res
}

func sharedPrefix(paths [][]pathSegment) int {
	for n := 0; ; n++ {
		for _, path := range paths {
			if len(path) <= n+1 || path[n].keyed || path[n].name != paths[0][n].name {
				return n
			}
		}
	}
}
