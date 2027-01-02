package step_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/step"
)

func TestHashResource(t *testing.T) {
	hash := func(st *api.Step) step.ResourceID {
		res, err := step.HashResource(st)
		assert.NoError(t, err)
		assert.Nil(t, res.Check)
		return res.ID
	}
	script := func(src string) *api.Step {
		return &api.Step{
			ID:     "s",
			Type:   api.StepTypeScript,
			Script: &api.ScriptConfig{Source: src},
		}
	}
	id := hash(script("a"))
	assert.Contains(t, id, "urn:argyll:script:")

	same := script("a")
	same.ID = "other"
	same.Name = "renamed"
	same.Description = "edited"
	assert.Equal(t, id, hash(same))

	assert.NotEqual(t, id, hash(script("b")))
}

func TestRunsAdd(t *testing.T) {
	var runs step.Runs
	for range 3 {
		runs = runs.Add(true)
	}
	for range 16 {
		runs = runs.Add(false)
	}
	assert.Equal(t, 19, runs.Total)
	assert.Equal(t, 3.0, runs.Failed)

	runs = runs.Add(false)
	assert.Equal(t, 10, runs.Total)
	assert.Equal(t, 1.5, runs.Failed)
}
