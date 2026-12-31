package mcp

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/argyll-systems/argex"

	"github.com/argyll-systems/argyll/engine/pkg/api"
	"github.com/argyll-systems/argyll/engine/pkg/policy"
	"github.com/argyll-systems/argyll/engine/pkg/util"
)

type connectInput struct {
	Producer  api.StepID  `json:"producer_id" jsonschema:"Step supplying the output"`
	Consumer  api.StepID  `json:"consumer_id" jsonschema:"Step to update"`
	Attribute api.Name    `json:"attribute" jsonschema:"Exact producer output name"`
	Input     api.Name    `json:"input,omitempty" jsonschema:"Consumer input to wire or add"`
	Field     string      `json:"field,omitempty" jsonschema:"Nested path such as contact.email"`
	SpaceID   api.SpaceID `json:"space_id,omitempty"`
}

var fieldPathPattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*(\.[a-zA-Z_][a-zA-Z_0-9]*)*$`)

func (s *Server) connectSteps(ctx context.Context, args *connectInput) (any, error) {
	target := stepTarget{
		ID:      args.Consumer,
		SpaceID: args.SpaceID,
	}
	return s.editWiring(ctx, target, args.connect)
}

func (c *connectInput) connect(st *api.Step, cat *api.CatalogState) error {
	src := scopedSteps(cat, c.SpaceID)[c.Producer]
	if src == nil {
		return fmt.Errorf("%w: %s in selected scope", api.ErrStepNotFound, c.Producer)
	}
	if out := src.Attributes[c.Attribute]; out == nil || !out.IsProducer() {
		return fmt.Errorf("%w: %q does not produce %q", ErrInvalidParams, src.ID, c.Attribute)
	}
	name := c.Input
	if name == "" {
		name = c.Attribute
	}
	if _, ok := st.Attributes[c.Attribute]; ok && name != c.Attribute {
		return fmt.Errorf("%w: %q already declares %q", ErrInvalidParams, st.ID, c.Attribute)
	}
	attr := &api.AttributeSpec{Role: api.RoleRequired}
	if old := st.Attributes[name]; old != nil {
		if !old.IsConsumer() || old.Collect() == api.InputCollectNone {
			return errInvalidParams("input must accept values from a provider")
		}
		attr = util.MutableCopy(old)
	}
	if err := c.mapInput(attr, name, cat.Schemas[c.Attribute]); err != nil {
		return err
	}
	st.Attributes = api.Set(api.Delete(st.Attributes, name), c.Attribute, attr)
	return nil
}

func (c *connectInput) mapInput(attr *api.AttributeSpec, name api.Name, sch *api.Schema) error {
	if name == c.Attribute && c.Field == "" {
		return nil
	}
	m := util.MutableCopy(attr.Mapping())
	if m.Name == "" {
		m.Name = string(name)
	}
	if c.Field != "" {
		if m.Selector != nil || attr.Match != nil {
			return errInvalidParams("existing Selector or Match needs review")
		}
		if policy.CollectsList(attr.Collect()) {
			return errInvalidParams("use an explicit Selector for a collection of objects")
		}
		src := m.Name + "." + c.Field
		if !fieldPathPattern.MatchString(src) || strings.Contains(m.Name, ".") {
			return errInvalidParams("field must use dot-separated identifiers")
		}
		if err := checkField(sch, c.Field); err != nil {
			return err
		}
		m.Selector = &api.ScriptConfig{
			Language: api.ScriptLangArgyll,
			Source:   src,
		}
	}
	if attr.IsRequired() {
		attr.Required = util.MutableCopy(attr.Required)
		attr.Required.Mapping = m
		return nil
	}
	attr.Optional = util.MutableCopy(attr.Optional)
	attr.Optional.Mapping = m
	return nil
}

func checkField(sch *api.Schema, path string) error {
	if sch == nil {
		return nil
	}
	root, err := compileSchema(sch)
	if err != nil {
		return err
	}
	for key := range strings.SplitSeq(path, ".") {
		root = resolveSchema(root)
		if root == nil {
			return nil
		}
		field, ok := root.Properties[key]
		closed := root.AdditionalProperties == false && len(root.PatternProperties) == 0
		if !schemaKind(root).Has(argex.KindObject) || (!ok && closed) {
			return fmt.Errorf("%w: invalid field %q for %q", ErrInvalidParams, path, sch.Name)
		}
		root = field
	}
	return nil
}
