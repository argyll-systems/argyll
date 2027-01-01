package api

import "reflect"

// Metadata contains additional context passed to Step handlers
type Metadata Map[string, any]

const (
	// Keys describing the current invocation
	MetaFlowID     = "flow_id"
	MetaStepID     = "step_id"
	MetaWorkToken  = "work_token"
	MetaWebhookURL = "webhook_url"

	// Keys linking a child Flow to the work that started it
	MetaParentFlowID    = "parent_flow_id"
	MetaParentStepID    = "parent_step_id"
	MetaParentWorkToken = "parent_work_token"
)

// Apply will merge the keys/values of the other metadata set into this one
func (m Metadata) Apply(other Metadata) Metadata {
	return Apply(m, other)
}

// ForWork returns the metadata with the keys that identify a Work Item
func (m Metadata) ForWork(fs FlowStep, tkn Token) Metadata {
	return m.Apply(Metadata{
		MetaFlowID:    fs.FlowID,
		MetaStepID:    fs.StepID,
		MetaWorkToken: tkn,
	})
}

// GetString retrieves a value of any string type from the metadata as the requested string type,
// returning false if it is missing, empty, or not a string
func (m Metadata) GetString[T ~string](key string) (T, bool) {
	var zero T
	v := reflect.ValueOf(m[key])
	if v.Kind() != reflect.String || v.Len() == 0 {
		return zero, false
	}
	return T(v.String()), true
}
