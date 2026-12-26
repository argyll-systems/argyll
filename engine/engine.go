package engine

const (
	// Name is the engine's service name
	Name = "argyll-engine"

	// Version is the engine's release version
	Version = "0.1"

	// UserAgent identifies this engine to the services its steps call
	UserAgent = Name + "/" + Version
)
