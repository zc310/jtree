package jtree

import (
	"errors"
	"strconv"
	"testing"
)

func TestNativeIntegerBounds(t *testing.T) {
	max := int(^uint(0) >> 1)
	min := -max - 1
	for _, n := range []int{min, max} {
		text := strconv.Itoa(n)
		if GetInt([]byte(text)) != n || mustParse(t, text).GetInt("") != n {
			t.Errorf("failed to read %d-bit boundary %s", strconv.IntSize, text)
		}
	}
	overflow := strconv.FormatUint(uint64(max)+1, 10)
	underflow := "-" + strconv.FormatUint(uint64(max)+2, 10)
	for _, text := range []string{overflow, underflow} {
		v := mustParse(t, text)
		if GetInt([]byte(text)) != 0 || v.GetInt("", 42) != 42 {
			t.Errorf("accepted out-of-range int %s", text)
		}
		if strconv.IntSize == 32 {
			want, err := strconv.ParseInt(text, 10, 64)
			if err != nil || GetInt64([]byte(text)) != want || v.GetInt64("") != want {
				t.Errorf("int64 lookup truncated %s", text)
			}
		}
	}
}

func TestNativeIndexBounds(t *testing.T) {
	max := int(^uint(0) >> 1)
	overflow := strconv.FormatUint(uint64(max)+1, 10)
	underflow := "-" + strconv.FormatUint(uint64(max)+2, 10)
	const input = `[1,2]`
	v := mustParse(t, input)
	for _, index := range []string{strconv.Itoa(max), strconv.Itoa(-max - 1)} {
		path := "[" + index + "]"
		if _, found, err := v.Get(path); found || err != nil {
			t.Errorf("Get(%s): found=%v err=%v", path, found, err)
		}
		if out, err := Set(input, path, 0); out != "" || !errors.Is(err, ErrIndexOutOfRange) {
			t.Errorf("Set(%s): %q, %v", path, out, err)
		}
		if out, err := Delete(input, path); out != input || err != nil {
			t.Errorf("Delete(%s): %q, %v", path, out, err)
		}
		raw, err := GetMany([]byte(input), path, "[0]")
		if err != nil || len(raw) != 2 || raw[0] != nil || string(raw[1]) != "1" {
			t.Errorf("GetMany(%s): %q, %v", path, raw, err)
		}
	}
	for _, index := range []string{overflow, underflow} {
		if _, err := CompilePath("[" + index + "]"); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("expected invalid path for %s, got %v", index, err)
		}
	}
	// RFC 6901 permits arbitrary decimal digits. A syntactically valid
	// index larger than int cannot name an element of a Go slice.
	if _, ok, err := v.GetPointer("/" + overflow); ok || err != nil {
		t.Errorf("oversized pointer: found=%v err=%v", ok, err)
	}
	if Exists([]byte(input), overflow) {
		t.Errorf("quick lookup accepted %s", overflow)
	}
}
