package security_test

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/projectious-work/ainfra/internal/security"
)

func TestRedactorCoversEncodedForms(t *testing.T) {
	t.Parallel()
	const value = "a+b/c?d\"ä😀!~~1"
	redactor := &security.Redactor{}
	redactor.Add("a+b/c?d\"") // The longer value must win.
	redactor.Add(value)
	for name, form := range map[string]string{
		"plain":               value,
		"JSON with quote":     `a+b/c?d\"`,
		"standard base64":     base64.StdEncoding.EncodeToString([]byte(value)),
		"unpadded base64":     base64.RawStdEncoding.EncodeToString([]byte(value)),
		"URL base64":          base64.URLEncoding.EncodeToString([]byte(value)),
		"unpadded URL base64": base64.RawURLEncoding.EncodeToString([]byte(value)),
		"percent upper":       "a%2Bb%2Fc%3Fd%22%C3%A4%F0%9F%98%80%21~~1",
		"percent lower":       "a%2bb%2fc%3fd%22%c3%a4%f0%9f%98%80%21~~1",
		"percent, path":       "a%2Bb/c%3Fd%22%C3%A4%F0%9F%98%80%21~~1",
		"percent, JavaScript": "a%2Bb%2Fc%3Fd%22%C3%A4%F0%9F%98%80!~~1",
		"JSON, ASCII only":    `a+b/c?d\"\u00e4\ud83d\ude00!~~1`,
		"JSON, ASCII, upper":  `a+b/c?d\"\u00E4\uD83D\uDE00!~~1`,
		"JSON":                `a+b/c?d\"ä😀!~~1`,
	} {
		got := redactor.String("before " + form + " after")
		if strings.Contains(got, form) || strings.Contains(got, "~~1") ||
			!strings.HasPrefix(got, "before ") || !strings.HasSuffix(got, " after") {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestRedactorCopiesStructuredValues(t *testing.T) {
	t.Parallel()
	type nested struct {
		Message string
		Details map[string]any
		Items   []string
	}
	redactor := &security.Redactor{}
	redactor.Add("credential-1")
	source := nested{Message: "is credential-1", Details: map[string]any{"value": "credential-1", "count": 3},
		Items: []string{"credential-1", "other"}}
	got, ok := redactor.Value(source).(nested)
	if !ok || strings.Contains(got.Message, "credential-1") || got.Details["value"] == "credential-1" ||
		got.Details["count"] != 3 || got.Items[0] == "credential-1" || got.Items[1] != "other" {
		t.Errorf("redacted: %+v", got)
	}
	if source.Items[0] != "credential-1" || source.Details["value"] != "credential-1" {
		t.Error("the redactor changed its input")
	}
}
