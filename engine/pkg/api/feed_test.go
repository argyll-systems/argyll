package api_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

func TestFeedValidate(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*api.Feed)
		want   error
	}{
		{
			name:   "valid",
			mutate: func(*api.Feed) {},
			want:   nil,
		},
		{
			name:   "empty ID",
			mutate: func(f *api.Feed) { f.ID = "" },
			want:   api.ErrFeedIDEmpty,
		},
		{
			name:   "bad ID",
			mutate: func(f *api.Feed) { f.ID = "Bad ID" },
			want:   api.ErrFeedIDInvalid,
		},
		{
			name:   "empty name",
			mutate: func(f *api.Feed) { f.Name = "" },
			want:   api.ErrFeedNameEmpty,
		},
		{
			name:   "empty value",
			mutate: func(f *api.Feed) { f.Seed = "" },
			want:   api.ErrFeedSeedRequired,
		},
		{
			name:   "bad value",
			mutate: func(f *api.Feed) { f.Seed = "{" },
			want:   api.ErrFeedSeedRequired,
		},
		{
			name:   "nil fold",
			mutate: func(f *api.Feed) { f.Fold = nil },
			want:   api.ErrFeedFoldEmpty,
		},
		{
			name:   "empty fold",
			mutate: func(f *api.Feed) { f.Fold.Source = "" },
			want:   api.ErrFeedFoldEmpty,
		},
		{
			name:   "empty fold language",
			mutate: func(f *api.Feed) { f.Fold.Language = "" },
			want:   api.ErrScriptLanguageEmpty,
		},
		{
			name:   "lua fold",
			mutate: func(f *api.Feed) { f.Fold.Language = api.ScriptLangLua },
			want:   api.ErrExpressionLanguage,
		},
		{
			name:   "no attributes",
			mutate: func(f *api.Feed) { f.Attributes = nil },
			want:   api.ErrFeedAttributesEmpty,
		},
		{
			name:   "empty attribute",
			mutate: func(f *api.Feed) { f.Attributes = api.Slice[api.Name]{""} },
			want:   api.ErrFeedAttributeEmpty,
		},
		{
			name: "reserved attribute",
			mutate: func(f *api.Feed) {
				f.Attributes = api.Slice[api.Name]{api.FeedCurrent}
			},
			want: api.ErrFeedAttributeReserved,
		},
		{
			name: "repeated attribute",
			mutate: func(f *api.Feed) {
				f.Attributes = api.Slice[api.Name]{"amount", "amount"}
			},
			want: api.ErrFeedAttributeRepeated,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFeed()
			tt.mutate(f)
			err := f.Validate()
			if tt.want == nil {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, api.ErrInvalidFeed)
			assert.ErrorIs(t, err, tt.want)
		})
	}
}

func TestFeedVersion(t *testing.T) {
	b := newFeed()
	vb := b.Version()
	assert.True(t, b.Equal(newFeed()))

	for _, tc := range []struct {
		name    string
		space   api.SpaceID
		version string
	}{
		{
			name:    "global",
			version: "a12056b3859b85a38da1a681ff089bdec1a968d33a46894b8b6d777ef3485d1c",
		},
		{
			name:    "scoped",
			space:   "risk",
			version: "00dbe2ab5f1ddeb49c4365fa0fa429277fa63822de1438a41c9c1a465d4ea1fe",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFeed()
			f.SpaceID = tc.space
			assert.Equal(t, tc.version, f.Version())
			data, err := json.Marshal(f)
			assert.NoError(t, err)
			if tc.space == api.NoSpace {
				assert.NotContains(t, string(data), `"space_id"`)
			}
			var decoded api.Feed
			assert.NoError(t, json.Unmarshal(data, &decoded))
			assert.True(t, f.Equal(&decoded))
		})
	}

	t.Run("name and description keep the version", func(t *testing.T) {
		c := newFeed()
		c.Name = "Renamed"
		c.Description = "described"
		assert.Equal(t, vb, c.Version())
		assert.False(t, c.Equal(b))
	})

	t.Run("attribute order keeps the version", func(t *testing.T) {
		ab := newFeed()
		ab.Attributes = api.Slice[api.Name]{"a", "b"}
		ba := newFeed()
		ba.Attributes = api.Slice[api.Name]{"b", "a"}
		assert.Equal(t, ab.Version(), ba.Version())
		assert.Equal(t, api.Slice[api.Name]{"b", "a"}, ba.Attributes)
	})

	t.Run("seed, fold, attributes, and space change it", func(t *testing.T) {
		seed := newFeed()
		seed.Seed = "1"
		fold := newFeed()
		fold.Fold = &api.ScriptConfig{
			Language: api.ScriptLangArgyll,
			Source:   "1",
		}
		attr := newFeed()
		attr.Attributes = api.Slice[api.Name]{"amount", "other"}
		space := newFeed()
		space.SpaceID = "risk"
		for _, f := range []*api.Feed{seed, fold, attr, space} {
			assert.NotEqual(t, vb, f.Version())
			assert.False(t, f.Equal(b))
		}
	})
}

func TestFeedSeed(t *testing.T) {
	f := newFeed()
	seed, err := f.SeedValue()
	assert.NoError(t, err)
	assert.EqualValues(t, 0, seed)

	f.Seed = "{"
	_, err = f.SeedValue()
	assert.True(t, errors.Is(err, api.ErrFeedSeedRequired))
}

func TestFeedFolds(t *testing.T) {
	charge := &api.Step{
		ID: "charge",
		Attributes: api.AttributeSpecs{
			"amount": {Role: api.RoleOutput},
		},
	}
	reader := &api.Step{
		ID: "reader",
		Attributes: api.AttributeSpecs{
			"amount": {Role: api.RoleRequired},
		},
	}
	measured := &api.Step{
		ID: "measured",
		Attributes: api.AttributeSpecs{
			"amount": {
				Role: api.RoleMetric,
				Metric: &api.MetricConfig{
					Selector: &api.ScriptConfig{
						Language: api.ScriptLangArgyll,
						Source:   "elapsed",
					},
				},
			},
		},
	}
	f := newFeed()
	assert.True(t, f.Folds(charge, nil))
	assert.False(t, f.Folds(reader, nil))
	assert.True(t, f.Folds(measured, nil))

	f.Attributes = api.Slice[api.Name]{"refunded", "amount"}
	assert.True(t, f.Folds(charge, nil))

	f.SpaceID = "risk"
	assert.False(t, f.Folds(charge, nil))
	assert.True(t, f.Folds(charge, []api.StepID{"charge"}))
}

func TestFeedAttributeRole(t *testing.T) {
	ok := &api.AttributeSpec{
		Role: api.RoleFeed,
		Feed: &api.FeedConfig{ID: "order-total"},
	}
	assert.NoError(t, ok.Validate("total"))
	assert.True(t, ok.IsFeed())
	assert.True(t, ok.IsRuntimeInput())
	assert.False(t, ok.IsConsumer())
	assert.Equal(t, api.FeedID("order-total"), ok.FeedID())

	missing := &api.AttributeSpec{Role: api.RoleFeed}
	assert.True(t, errors.Is(missing.Validate("total"), api.ErrFeedIDRequired))
	assert.Equal(t, api.FeedID(""), missing.FeedID())

	wrong := &api.AttributeSpec{
		Role:  api.RoleConst,
		Const: &api.ConstConfig{Value: "1"},
		Feed:  &api.FeedConfig{ID: "order-total"},
	}
	assert.True(t, errors.Is(wrong.Validate("total"), api.ErrWrongRoleConfig))

	other := &api.AttributeSpec{
		Role: api.RoleFeed,
		Feed: &api.FeedConfig{ID: "other"},
	}
	assert.True(t, ok.Equal(ok))
	assert.False(t, ok.Equal(other))
	assert.False(t, ok.Equal(missing))
}

func TestCatalogFeeds(t *testing.T) {
	f := newFeed()
	cat := api.CatalogState{
		Steps: api.Steps{
			"reader": {
				ID: "reader",
				Attributes: api.AttributeSpecs{
					"total": {
						Role: api.RoleFeed,
						Feed: &api.FeedConfig{ID: f.ID},
					},
				},
			},
			"plain": {
				ID:         "plain",
				Attributes: api.AttributeSpecs{},
			},
		},
		Feeds: api.Feeds{},
	}
	cat = cat.SetFeed(f.ID, f)
	assert.Equal(t, f, cat.Feeds[f.ID])
	assert.Equal(t, []api.StepID{"reader"}, cat.FeedConsumers(f.ID))
	assert.Empty(t, cat.FeedConsumers("other"))

	cat = cat.DeleteFeed(f.ID)
	assert.Empty(t, cat.Feeds)
}

func newFeed() *api.Feed {
	return &api.Feed{
		ID:   "order-total",
		Name: "Order Total",
		Seed: "0",
		Fold: &api.ScriptConfig{
			Language: api.ScriptLangArgyll,
			Source:   "feed + amount",
		},
		Attributes: api.Slice[api.Name]{"amount"},
	}
}
