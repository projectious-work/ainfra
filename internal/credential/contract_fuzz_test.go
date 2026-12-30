package credential

import (
	"testing"

	"go.yaml.in/yaml/v3"
)

func FuzzParseContracts(f *testing.F) {
	f.Add([]byte("- name: hcloud-token\n  phases: [plan]\n  target: {environment: HCLOUD_TOKEN}\n"))
	f.Add([]byte("hcloud-token: operator-hcloud\n"))
	f.Add([]byte("operator: {provider: environment, variable: HCLOUD_TOKEN}\n"))
	f.Add([]byte("operator: {provider: sops, file: /secrets.yaml, key: [hcloud, 0]}\n"))
	f.Add([]byte("operator:\n  provider: openbao\n  address: https://bao.example.internal:8200\n" +
		"  auth: {method: jwt, role: ainfra, jwtFile: /run/identity.jwt}\n  engine: kv-v2\n  mount: infrastructure\n"))
	f.Add([]byte("&a [*a, !!int x, null]\n"))
	f.Fuzz(func(_ *testing.T, contents []byte) {
		var node yaml.Node
		if yaml.Unmarshal(contents, &node) != nil || len(node.Content) != 1 {
			return
		}
		_, _ = ParseSlots(node.Content[0])
		_, _ = ParseBindings(node.Content[0])
		_, _ = ParseProfiles(node.Content[0])
	})
}

func FuzzSelectKey(f *testing.F) {
	f.Add([]byte(`{"hcloud":["token"]}`), "hcloud", uint16(0))
	f.Add([]byte(`[null]`), "", uint16(9))
	f.Fuzz(func(_ *testing.T, contents []byte, name string, position uint16) {
		_, _ = selectKey(contents, []any{name, int64(position)})
		_, _ = selectKey(contents, []any{int64(position), name})
	})
}
