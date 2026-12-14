package argyll

type (
	// Capabilities lists the declarative Step features an agent can rely on
	Capabilities struct {
		AttributeMapping MappingCapability  `json:"attribute_mapping"`
		EndpointArgs     EndpointCapability `json:"endpoint_args"`
		Match            MatchCapability    `json:"match"`
	}

	// MappingCapability describes where attribute mappings live and how they rename or transform
	MappingCapability struct {
		InputLocations  []string `json:"input_locations"`
		OutputLocation  string   `json:"output_location"`
		RenameField     string   `json:"rename_field"`
		TransformField  string   `json:"transform_field"`
		ScriptLanguages []string `json:"script_languages"`
		Supported       bool     `json:"supported"`
	}

	// MatchCapability describes where a match predicate lives, the Attribute roles that accept
	// one, and the languages it accepts
	MatchCapability struct {
		Location        string   `json:"location"`
		Roles           []string `json:"roles"`
		ScriptLanguages []string `json:"script_languages"`
		Supported       bool     `json:"supported"`
	}

	// EndpointCapability describes how runtime arguments reach HTTP endpoint templates
	EndpointCapability struct {
		PlaceholderSyntax string   `json:"placeholder_syntax"`
		Locations         []string `json:"locations"`
		Supported         bool     `json:"supported"`
	}
)

// Defaults returns the capabilities the engine supports
func Defaults() Capabilities {
	return Capabilities{
		AttributeMapping: MappingCapability{
			Supported:       true,
			InputLocations:  []string{"required.mapping", "optional.mapping"},
			OutputLocation:  "output.mapping",
			RenameField:     "name",
			TransformField:  "selector",
			ScriptLanguages: []string{"argyll", "lua"},
		},
		Match: MatchCapability{
			Supported:       true,
			Location:        "match",
			Roles:           []string{"required", "optional", "feed"},
			ScriptLanguages: []string{"lua", "argyll"},
		},
		EndpointArgs: EndpointCapability{
			Supported:         true,
			Locations:         []string{"path", "query"},
			PlaceholderSyntax: "{attribute_name}",
		},
	}
}
