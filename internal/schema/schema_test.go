package schema

import (
	"bytes"
	"encoding/json"
	"testing"

	"automagik.si/lmark/schemas"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestCommittedSchemaIsCurrent(t *testing.T) {
	if !bytes.Equal(JSON(), schemas.Measurements1) {
		t.Fatal("schemas/measurements-1.schema.json differs from internal/schema: run " +
			"`bin/lmark schema > schemas/measurements-1.schema.json`")
	}
}

func TestSchemaCompiles(t *testing.T) {
	var doc any
	if err := json.Unmarshal(JSON(), &doc); err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("measurements-1.schema.json", doc); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Compile("measurements-1.schema.json"); err != nil {
		t.Fatal(err)
	}
}

// Every object in the schema is closed.
func TestEveryObjectClosed(t *testing.T) {
	var walk func(path string, v any)
	walk = func(path string, v any) {
		m, ok := v.(map[string]any)
		if !ok {
			if l, ok := v.([]any); ok {
				for _, x := range l {
					walk(path, x)
				}
			}
			return
		}
		if _, has := m["properties"]; has {
			if m["additionalProperties"] != false {
				t.Errorf("%s: object without additionalProperties: false", path)
			}
		}
		if _, has := m["patternProperties"]; has {
			if m["additionalProperties"] != false {
				t.Errorf("%s: map without additionalProperties: false", path)
			}
		}
		for k, x := range m {
			walk(path+"/"+k, x)
		}
	}
	var doc any
	_ = json.Unmarshal(JSON(), &doc)
	walk("", doc)
}
