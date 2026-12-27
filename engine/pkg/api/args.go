package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

type (
	// Args represents a map of named arguments passed to or from Steps
	Args Map[Name, any]

	// InitArgs represents initial Flow Attribute values
	InitArgs = Map[Name, []any]

	// Name is a string identifier for arguments and Attributes
	Name string
)

var (
	ErrMarshalArgs = errors.New("failed to marshal args")
)

// Set creates a new Args with the specified name-value pair added
func (a Args) Set(name Name, value any) Args {
	return Set(a, name, value)
}

// GetString retrieves a string value from args, returning defaultValue if not found or wrong type
func (a Args) GetString(name Name, defaultValue string) string {
	val, ok := a[name]
	if !ok {
		return defaultValue
	}
	str, ok := val.(string)
	if !ok {
		return defaultValue
	}
	return str
}

// GetBool retrieves a boolean value from args, returning defaultValue if not found or wrong type
func (a Args) GetBool(name Name, defaultValue bool) bool {
	val, ok := a[name]
	if !ok {
		return defaultValue
	}
	b, ok := val.(bool)
	if !ok {
		return defaultValue
	}
	return b
}

// GetInt retrieves an integer value from args, returning defaultValue if not found or wrong type.
// Supports both int and float64 (converting from JSON numbers)
func (a Args) GetInt(name Name, defaultValue int) int {
	val, ok := a[name]
	if !ok {
		return defaultValue
	}
	if i, ok := val.(int); ok {
		return i
	}
	if f, ok := val.(float64); ok {
		return int(f)
	}
	return defaultValue
}

// Apply will merge the keys/values of the other arg set into this one
func (a Args) Apply(other Args) Args {
	return Apply(a, other)
}

// HashKey returns the SHA-256 digest of Args with JSON object keys in sorted order
func (a Args) HashKey() (string, error) {
	if len(a) == 0 {
		return sha256Hex(nil), nil
	}
	data, err := json.Marshal(a)
	if err != nil {
		return "", errors.Join(ErrMarshalArgs, err)
	}
	return sha256Hex(data), nil
}

func sha256Hex(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}
