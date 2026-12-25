package contracts_test

import (
	"encoding/json"
	"testing"

	contracts "github.com/projectious-work/ainfra/internal/contracts"
)

func TestPublishedSchemaRegistryIsClosedAndValid(t *testing.T) {
	t.Parallel()
	names := contracts.Schemas()
	if len(names) != 13 {
		t.Fatalf("schema count = %d", len(names))
	}
	for _, name := range names {
		contents, ok := contracts.Schema(name)
		if !ok || !json.Valid(contents) {
			t.Fatalf("invalid embedded schema %q", name)
		}
	}
	if _, ok := contracts.Schema("../go.mod"); ok {
		t.Fatal("unregistered schema path succeeded")
	}
}

func TestAuthoringSchemasDescribeEveryField(t *testing.T) {
	t.Parallel()
	var walk func(path string, value any)
	walk = func(path string, value any) {
		node, ok := value.(map[string]any)
		if !ok {
			if list, isList := value.([]any); isList {
				for _, entry := range list {
					walk(path, entry)
				}
			}
			return
		}
		if properties, ok := node["properties"].(map[string]any); ok && node["type"] == "object" {
			for name, property := range properties {
				if fields, ok := property.(map[string]any); !ok || fields["description"] == nil {
					t.Errorf("%s.%s has no description", path, name)
				}
			}
		}
		for name, child := range node {
			walk(path+"."+name, child)
		}
	}
	for _, name := range []string{"ainfra.schema.json", "template-manifest.schema.json"} {
		contents, _ := contracts.Schema(name)
		var schema any
		if err := json.Unmarshal(contents, &schema); err != nil {
			t.Fatal(err)
		}
		walk(name, schema)
	}
}
