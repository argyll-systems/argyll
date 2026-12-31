package main_test

import (
	_ "embed"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	refresh "github.com/argyll-systems/argyll/workers/agent/cmd/argyll-agent-gemini/internal/refresh"
	"github.com/argyll-systems/argyll/workers/agent/internal/catalog"
	"github.com/argyll-systems/argyll/workers/agent/internal/worker"
)

const docsURL = "https://ai.google.dev/gemini-api/docs/"

var (
	//go:embed testdata/models.md
	modelsDoc string

	//go:embed testdata/thinking.md
	thinkingDoc string

	//go:embed testdata/pricing.md
	pricingDoc string

	errOffline = errors.New("offline")
)

func TestRefresh(t *testing.T) {
	for _, tc := range []struct {
		name  string
		today time.Time
		input float64
		cache float64
	}{
		{
			name:  "rates through a date",
			today: time.Date(2026, time.November, 30, 23, 0, 0, 0, time.UTC),
			input: 2,
			cache: 0.1,
		},
		{
			name:  "rates starting a date",
			today: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC),
			input: 4,
			cache: 0.2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			capsPath := filepath.Join(dir, "model-capabilities.json")
			before := []byte(`{"gemini/gemini-pro":{"orchestrator":true}}`)
			if !assert.NoError(t, os.WriteFile(capsPath, before, 0o600)) {
				return
			}
			err := refresh.Refresh(refresh.RefreshArgs{
				Dir:   dir,
				Fetch: fixtureFetch(publishedDocs()),
				Today: tc.today,
			})
			if !assert.NoError(t, err) {
				return
			}
			caps, err := catalog.ReadTable[worker.Capabilities](capsPath)
			assert.NoError(t, err)
			assert.Equal(t, map[string]worker.Capabilities{
				"gemini/gemini-4-neon": {Efforts: []api.Effort{"low", "medium", "high", "xhigh"}},
				"gemini/gemini-pro":    {Efforts: []api.Effort{"low", "high"}, Orchestrator: true},
				"gemini/gemini-image":  {Hidden: true},
				"gemini/gemini-old":    {Hidden: true},
				"gemini/gemini-tts":    {Hidden: true},
			}, caps)
			prices, err := catalog.ReadTable[worker.Price](filepath.Join(dir, "model-prices.json"))
			assert.NoError(t, err)
			neon := prices["gemini/gemini-4-neon"]
			assert.Equal(t, tc.input, *neon.Input)
			assert.Equal(t, tc.input*5, *neon.Output)
			assert.Equal(t, tc.cache, *neon.CacheInput)
			assert.Nil(t, neon.CacheOutput)
			assert.Empty(t, neon.Tiers)

			pro := worker.Price{
				Input:      new(float64(2)),
				Output:     new(float64(12)),
				CacheInput: new(0.2),
				Tiers: []worker.PriceTier{{
					InputOver:  200_000,
					Input:      new(float64(4)),
					Output:     new(float64(18)),
					CacheInput: new(0.2),
				}},
			}
			assert.Equal(t, pro, prices["gemini/gemini-pro"])
			assert.Equal(t, pro, prices["gemini/gemini-pro-tools"])
			assert.NotContains(t, prices, "gemini/gemini-image")
			assert.NotContains(t, prices, "gemini/gemini-decision")
		})
	}
}

func TestRefreshFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		docs map[string]string
		err  error
	}{
		{
			name: "unreachable docs",
			docs: map[string]string{},
			err:  errOffline,
		},
		{
			name: "no thinking table",
			docs: withDocs(map[string]string{docsURL + "thinking": "# Gemini thinking\n"}),
			err:  refresh.ErrIncompleteModels,
		},
		{
			name: "no media models",
			docs: withDocs(map[string]string{docsURL + "models": "# Models\n"}),
			err:  refresh.ErrIncompleteModels,
		},
		{
			name: "no prices",
			docs: withDocs(map[string]string{docsURL + "pricing": "# Pricing\n"}),
			err:  refresh.ErrNoPrices,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			err := refresh.Refresh(refresh.RefreshArgs{
				Dir:   dir,
				Fetch: fixtureFetch(tc.docs),
				Today: time.Now(),
			})
			assert.ErrorIs(t, err, tc.err)
			caps, err := catalog.ReadTable[worker.Capabilities](
				filepath.Join(dir, "model-capabilities.json"),
			)
			assert.NoError(t, err)
			assert.Empty(t, caps)
		})
	}
}

func publishedDocs() map[string]string {
	return map[string]string{
		docsURL + "models":   modelsDoc,
		docsURL + "thinking": thinkingDoc,
		docsURL + "pricing":  pricingDoc,
	}
}

func withDocs(replaced map[string]string) map[string]string {
	docs := publishedDocs()
	maps.Copy(docs, replaced)
	return docs
}

func fixtureFetch(docs map[string]string) func(string) (string, error) {
	return func(url string) (string, error) {
		if doc, ok := docs[url]; ok {
			return doc, nil
		}
		return "", errOffline
	}
}
