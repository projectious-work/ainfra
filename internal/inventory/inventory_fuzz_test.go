package inventory_test

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/projectious-work/ainfra/internal/inventory"
)

// FuzzParse checks that every accepted standard output is valid and survives
// encoding and parsing.
func FuzzParse(f *testing.F) {
	example, err := os.ReadFile("../../docs/specs/target-handover/v1/examples/handover/result.json")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(example)
	f.Add([]byte(`{"schema_version":"1","hosts":{"local":{"groups":["all_nodes"],"connection":{"type":"local"}}}}`))
	f.Add([]byte(`{"schema_version":"2","hosts":{},"hosts":null}{}`))
	f.Fuzz(func(t *testing.T, contents []byte) {
		output, err := inventory.Parse(contents)
		if err != nil {
			return
		}
		encoded, err := json.Marshal(output)
		if err != nil {
			t.Fatal(err)
		}
		again, err := inventory.Parse(encoded)
		if err != nil || !reflect.DeepEqual(output, again) {
			t.Fatalf("output changed: %#v, %#v, %v", output, again, err)
		}
	})
}
