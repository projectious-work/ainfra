package template

import (
	"testing"

	documentfile "github.com/projectious-work/ainfra/internal/document"
)

func FuzzDecodeManifest(f *testing.F) {
	f.Add([]byte(`apiVersion: ainfra.projectious.work/v1
kind: Template
metadata:
  name: fuzz-template
  version: 1.0.0
spec:
  engines:
    tofu:
      directory: tofu
      version: ">= 1.9.0"
  outputs:
    inventory: none
`))
	f.Add([]byte("kind: Template\nunknown: &recursive [*recursive]\n"))
	f.Fuzz(func(t *testing.T, contents []byte) {
		var parsed document
		_, _ = documentfile.Decode("ainfra-template.yaml", "template manifest", contents, &parsed)
	})
}
