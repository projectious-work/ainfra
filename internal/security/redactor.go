package security

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"sync"
	"unicode/utf16"
)

// Redactor removes the credentials that one process acquired from everything
// the process prints. The zero value and a nil pointer redact nothing.
type Redactor struct {
	mu       sync.RWMutex
	values   map[string]struct{}
	replacer *strings.Replacer
}

// Add registers a credential together with its usual encodings.
func (redactor *Redactor) Add(value string) {
	if redactor == nil || value == "" {
		return
	}
	redactor.mu.Lock()
	defer redactor.mu.Unlock()
	if redactor.values == nil {
		redactor.values = map[string]struct{}{}
	}
	for _, form := range encodedForms(value) {
		redactor.values[form] = struct{}{}
	}
	ordered := make([]string, 0, len(redactor.values))
	for form := range redactor.values {
		ordered = append(ordered, form)
	}
	// The replacer prefers earlier arguments, so longer forms come first.
	sort.Slice(ordered, func(left, right int) bool {
		if len(ordered[left]) != len(ordered[right]) {
			return len(ordered[left]) > len(ordered[right])
		}
		return ordered[left] < ordered[right]
	})
	pairs := make([]string, 0, 2*len(ordered))
	for _, form := range ordered {
		pairs = append(pairs, form, redaction)
	}
	redactor.replacer = strings.NewReplacer(pairs...)
}

func encodedForms(value string) []string {
	raw := []byte(value)
	forms := []string{value,
		base64.StdEncoding.EncodeToString(raw), base64.RawStdEncoding.EncodeToString(raw),
		base64.URLEncoding.EncodeToString(raw), base64.RawURLEncoding.EncodeToString(raw)}
	percent := strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
	for _, escaped := range []string{url.QueryEscape(value), url.PathEscape(value), percent,
		strings.ReplaceAll(percent, "%2F", "/"), javaScriptPercent.Replace(percent)} {
		forms = append(forms, escaped, lowerPercent(escaped))
	}
	for _, escapeHTML := range []bool{true, false} {
		var text strings.Builder
		encoder := json.NewEncoder(&text)
		encoder.SetEscapeHTML(escapeHTML)
		if encoder.Encode(value) == nil {
			quoted := strings.TrimSuffix(text.String(), "\n")
			quoted = quoted[1 : len(quoted)-1]
			forms = append(forms, quoted, asciiJSON(quoted, "\\u%04x"), asciiJSON(quoted, "\\u%04X"))
		}
	}
	return forms
}

// javaScriptPercent restores what encodeURIComponent does not encode.
var javaScriptPercent = strings.NewReplacer("%21", "!", "%27", "'", "%28", "(", "%29", ")", "%2A", "*")

// asciiJSON escapes what encoders such as that of Ansible do not leave as
// UTF-8 in a JSON string.
func asciiJSON(quoted, format string) string {
	var text strings.Builder
	for _, character := range quoted {
		if character < 0x7f {
			text.WriteRune(character)
			continue
		}
		for _, unit := range utf16.Encode([]rune{character}) {
			fmt.Fprintf(&text, format, unit)
		}
	}
	return text.String()
}

func lowerPercent(value string) string {
	result := []byte(value)
	for index := 0; index+2 < len(result); index++ {
		if result[index] == '%' {
			copy(result[index+1:], strings.ToLower(string(result[index+1:index+3])))
			index += 2
		}
	}
	return string(result)
}

// String returns text without registered credentials.
func (redactor *Redactor) String(text string) string {
	if redactor == nil {
		return text
	}
	redactor.mu.RLock()
	defer redactor.mu.RUnlock()
	if redactor.replacer == nil {
		return text
	}
	return redactor.replacer.Replace(text)
}

// Value returns a copy of a result in which every string field is redacted.
// Field names and map keys stay unchanged.
func (redactor *Redactor) Value(value any) any {
	if redactor == nil || value == nil {
		return value
	}
	redactor.mu.RLock()
	empty := redactor.replacer == nil
	redactor.mu.RUnlock()
	if empty {
		return value
	}
	return redactor.copyValue(reflect.ValueOf(value)).Interface()
}

func (redactor *Redactor) copyValue(source reflect.Value) reflect.Value {
	switch source.Kind() {
	case reflect.String:
		target := reflect.New(source.Type()).Elem()
		target.SetString(redactor.String(source.String()))
		return target
	case reflect.Pointer:
		if source.IsNil() {
			return source
		}
		target := reflect.New(source.Type().Elem())
		target.Elem().Set(redactor.copyValue(source.Elem()))
		return target
	case reflect.Interface:
		if source.IsNil() {
			return source
		}
		target := reflect.New(source.Type()).Elem()
		target.Set(redactor.copyValue(source.Elem()))
		return target
	case reflect.Struct:
		target := reflect.New(source.Type()).Elem()
		target.Set(source)
		for index := range source.NumField() {
			if source.Type().Field(index).IsExported() {
				target.Field(index).Set(redactor.copyValue(source.Field(index)))
			}
		}
		return target
	case reflect.Slice:
		if source.IsNil() || source.Type().Elem().Kind() == reflect.Uint8 {
			return source
		}
		target := reflect.MakeSlice(source.Type(), source.Len(), source.Len())
		for index := range source.Len() {
			target.Index(index).Set(redactor.copyValue(source.Index(index)))
		}
		return target
	case reflect.Map:
		if source.IsNil() {
			return source
		}
		target := reflect.MakeMapWithSize(source.Type(), source.Len())
		for _, key := range source.MapKeys() {
			target.SetMapIndex(key, redactor.copyValue(source.MapIndex(key)))
		}
		return target
	default:
		return source
	}
}
