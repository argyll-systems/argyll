package plan

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type feedRead struct {
	value any
	err   error
}

var (
	ErrFeedReaderMissing = errors.New("feed reader missing")
)

// snapshotFeeds reads each Feed the candidate steps read, before any match prunes them. A Feed
// already read for the plan tree keeps its value, and a failed read keeps its error
func (p *planning) snapshotFeeds(steps []*api.Step) {
	for _, st := range steps {
		for _, attr := range st.Attributes {
			if !attr.IsFeed() {
				continue
			}
			if _, ok := p.feeds[attr.FeedID()]; !ok {
				p.feeds[attr.FeedID()] = p.readFeed(attr.FeedID())
			}
		}
	}
}

func (p *planning) readFeed(id api.FeedID) feedRead {
	f := p.catalog.Feeds[id]
	if f == nil {
		return feedRead{err: fmt.Errorf("%w: %s", api.ErrFeedNotFound, id)}
	}
	if p.read == nil {
		return feedRead{err: fmt.Errorf("%w: %s", ErrFeedReaderMissing, id)}
	}
	value, err := p.read(f)
	return feedRead{
		value: value,
		err:   err,
	}
}

func (p *planning) feedValue(id api.FeedID) (any, error) {
	if r, ok := p.feeds[id]; ok {
		return r.value, r.err
	}
	return nil, fmt.Errorf("%w: %s", api.ErrFeedNotFound, id)
}

// feedCandidates returns a Feed's value as the only value a match tests, and whether that value is
// known. An unreadable Feed leaves any match gate on it unknown
func (p *planning) feedCandidates(id api.FeedID) ([]*api.AttributeValue, bool) {
	value, err := p.feedValue(id)
	if err != nil {
		return nil, false
	}
	return []*api.AttributeValue{{Value: value}}, true
}

func (p *planning) planFeedValues(ids []api.FeedID) (api.FeedValues, error) {
	var res api.FeedValues
	for _, id := range ids {
		value, err := p.feedValue(id)
		if err != nil {
			return nil, err
		}
		if res == nil {
			res = api.FeedValues{}
		}
		res[id] = value
	}
	return res, nil
}

func readFeedIDs(steps api.Steps) []api.FeedID {
	ids := util.Set[api.FeedID]{}
	for _, st := range steps {
		for _, attr := range st.Attributes {
			if attr != nil && attr.IsFeed() {
				ids.Add(attr.FeedID())
			}
		}
	}
	return slices.Sorted(maps.Keys(ids))
}

// planFeeds selects the Feeds a plan folds into, and resolves each Feed's Space into the planned
// Steps whose outputs it folds
func planFeeds(cat *api.CatalogState, steps api.Steps) api.PlanFeeds {
	var res api.PlanFeeds
	sids := slices.Sorted(maps.Keys(steps))
	for _, f := range cat.Feeds {
		selected := cat.Spaces.Selected[f.SpaceID]
		var sources api.Slice[api.StepID]
		for _, sid := range sids {
			if f.Folds(steps[sid], selected) {
				sources = append(sources, sid)
			}
		}
		if len(sources) == 0 {
			continue
		}
		if res == nil {
			res = api.PlanFeeds{}
		}
		res[f.ID] = api.PlanFeed{
			Feed:    f,
			Sources: sources,
		}
	}
	return res
}
