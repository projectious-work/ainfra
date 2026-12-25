package mcpserver

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"
)

// FuzzFrameLimit checks that only complete JSON frames within the limit pass,
// and that they pass unchanged.
func FuzzFrameLimit(f *testing.F) {
	const limit = 64
	f.Add([]byte("{\"jsonrpc\":\"2.0\"}\r\n[]\n"))
	f.Add([]byte("{\n}\n"))
	f.Add(bytes.Repeat([]byte("1"), limit+2))
	f.Fuzz(func(t *testing.T, input []byte) {
		output, err := io.ReadAll(newFrameLimitReadCloser(io.NopCloser(bytes.NewReader(input)), limit))
		if !bytes.HasPrefix(input, output) || err == nil && len(output) != len(input) {
			t.Fatalf("frames changed: %q became %q", input, output)
		}
		for _, frame := range bytes.Split(bytes.TrimSuffix(output, []byte{'\n'}), []byte{'\n'}) {
			if len(output) != 0 && (len(bytes.TrimSuffix(frame, []byte{'\r'})) > limit || !json.Valid(frame)) {
				t.Fatalf("invalid frame passed: %q", frame)
			}
		}
	})
}
