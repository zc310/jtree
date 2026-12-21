package jtree

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

// Compact removes insignificant whitespace from one complete JSON value.
// It preserves object order, duplicate keys, number spelling and escapes.
// Invalid input returns an empty string and an error.
func Compact(text string) (string, error) {
	out, err := CompactBytes([]byte(text))
	return string(out), err
}

// CompactBytes is like [Compact] but returns an independent slice or nil on error.
func CompactBytes(data []byte) ([]byte, error) {
	var dst bytes.Buffer
	if err := json.Compact(&dst, data); err != nil {
		return nil, err
	}
	return dst.Bytes(), nil
}

// Pretty formats one complete JSON value without a trailing newline.
// The optional indent defaults to two spaces and may contain only spaces
// and tabs. An empty indent keeps line breaks without indentation.
// Invalid input or indentation returns an empty string and an error.
func Pretty(text string, indent ...string) (string, error) {
	out, err := PrettyBytes([]byte(text), indent...)
	return string(out), err
}

// PrettyBytes is like [Pretty] but returns an independent slice or nil on error.
func PrettyBytes(data []byte, indent ...string) ([]byte, error) {
	unit := "  "
	if len(indent) > 1 {
		return nil, errors.New("jtree: expected at most one indent string")
	}
	if len(indent) == 1 {
		unit = indent[0]
		if strings.Trim(unit, " \t") != "" {
			return nil, errors.New("jtree: indent must contain only spaces and tabs")
		}
	}
	// json.Indent preserves trailing whitespace. Strip only JSON whitespace
	// so invalid suffixes such as a non-breaking space are still rejected.
	var dst bytes.Buffer
	if err := json.Indent(&dst, bytes.TrimRight(data, " \t\r\n"), "", unit); err != nil {
		return nil, err
	}
	return dst.Bytes(), nil
}
