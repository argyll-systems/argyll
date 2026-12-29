package main_test

import (
	_ "embed"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	refresh "github.com/argyll-systems/argyll/workers/agent/cmd/argyll-agent-openai/internal/refresh"
	"github.com/argyll-systems/argyll/workers/agent/internal/catalog"
	"github.com/argyll-systems/argyll/workers/agent/internal/worker"
)

var (
	//go:embed testdata/catalog.md
	catalogPage string

	//go:embed testdata/pricing.md
	pricingPage string

	//go:embed testdata/model.md
	modelPage string

	//go:embed testdata/model-capabilities.json
	modelCapabilities string

	errMissingFixture = errors.New("missing fixture")
)

func TestRefresh(t *testing.T) {
	path := makeDefaults(t)
	before := []byte(`{"openai/example":{"hidden":true},"openai/legacy-voice":{"hidden":true}}`)
	assert.NoError(t, os.WriteFile(path, before, 0o600))
	err := refresh.Refresh(filepath.Dir(path), fetchPages(map[string]string{
		"all.md":     catalogPage,
		"pricing.md": pricingPage,
		"example.md": modelPage,
		"long-context.md": "\n- Output modalities: text\n" +
			"| Chat Completions | `v1/chat/completions` | Supported |\n" +
			"Prompts with more than 512K input tokens have long-context rates.",
	}))
	assert.NoError(t, err)
	data, err := os.ReadFile(path)
	assert.NoError(t, err)
	assert.JSONEq(t, modelCapabilities, string(data))
	prices, err := catalog.ReadTable[worker.Price](
		filepath.Join(filepath.Dir(path), "model-prices.json"),
	)
	assert.NoError(t, err)
	rate := prices["openai/example"]
	assert.Equal(t, new(float64(2)), rate.Input)
	assert.Equal(t, new(float64(10)), rate.Output)
	assert.Equal(t, new(0.1), rate.CacheInput)
	assert.Equal(t, new(2.5), rate.CacheOutput)
	if assert.Len(t, rate.Tiers, 1) {
		assert.Equal(t, int64(272000), rate.Tiers[0].InputOver)
	}
	long := prices["openai/long-context"]
	if assert.Len(t, long.Tiers, 1) {
		assert.Equal(t, int64(512000), long.Tiers[0].InputOver)
	}
	assert.NotContains(t, prices, "openai/unavailable")
	assert.Equal(t, rate, prices["openai/example-2026-01-01"])
}

func TestOutputModalities(t *testing.T) {
	for _, modality := range []string{"audio", "image", "video", "text, audio", "text, image"} {
		t.Run(modality, func(t *testing.T) {
			path := makeDefaults(t)
			assert.NoError(t, os.WriteFile(path, []byte(`{"openai/example":{}}`), 0o600))
			doc := strings.ReplaceAll(modelPage, "Output modalities: text",
				"Output modalities: "+modality)
			err := refresh.Refresh(filepath.Dir(path), fetchPages(map[string]string{
				"all.md":     catalogPage,
				"pricing.md": pricingPage,
				"example.md": doc,
			}))
			assert.NoError(t, err)
			models, err := catalog.ReadTable[worker.Capabilities](path)
			assert.NoError(t, err)
			assert.True(t, models["openai/example"].Hidden)
			assert.True(t, models["openai/example-2026-01-01"].Hidden)
		})
	}
}

func TestInvalidSource(t *testing.T) {
	for _, tc := range []struct {
		name    string
		catalog string
		pricing string
		want    error
	}{
		{
			name:    "missing category",
			catalog: "# Catalog",
			pricing: pricingPage,
			want:    refresh.ErrIncompleteCatalog,
		},
		{
			name:    "invalid price",
			catalog: catalogPage,
			pricing: strings.Replace(pricingPage, "$2", "?", 1),
			want:    catalog.ErrInvalidRate,
		},
		{
			name:    "missing table",
			catalog: catalogPage,
			pricing: "# Pricing",
			want:    refresh.ErrIncompletePricing,
		},
		{
			name:    "missing specialized table",
			catalog: catalogPage,
			pricing: strings.Split(pricingPage, "| Category")[0],
			want:    refresh.ErrIncompletePricing,
		},
		{
			name:    "invalid long-context price",
			catalog: catalogPage,
			pricing: strings.Replace(pricingPage, "$15", "?", 1),
			want:    catalog.ErrInvalidRate,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := makeDefaults(t)
			err := refresh.Refresh(filepath.Dir(path), fetchPages(map[string]string{
				"all.md":     tc.catalog,
				"pricing.md": tc.pricing,
			}))
			assert.ErrorIs(t, err, tc.want)
			data, err := os.ReadFile(path)
			assert.NoError(t, err)
			assert.Equal(t, "{}", string(data))
		})
	}
}

func TestFetchFailure(t *testing.T) {
	path := makeDefaults(t)
	assert.ErrorIs(t, refresh.Refresh(filepath.Dir(path), fetchPages(nil)), errMissingFixture)
	err := refresh.Refresh(filepath.Dir(path), fetchPages(map[string]string{"all.md": catalogPage}))
	assert.ErrorIs(t, err, errMissingFixture)
}

func makeDefaults(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "model-capabilities.json")
	assert.NoError(t, os.WriteFile(path, []byte("{}"), 0o600))
	assert.NoError(t, os.WriteFile(filepath.Join(dir, "model-prices.json"), []byte("{}"), 0o600))
	return path
}

func fetchPages(pages map[string]string) func(string) (string, error) {
	return func(url string) (string, error) {
		if page, ok := pages[filepath.Base(url)]; ok {
			return page, nil
		}
		return "", errMissingFixture
	}
}
