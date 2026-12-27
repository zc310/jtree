package jtree

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// GetInt reads an integer at path, defaulting as described by Get.
func (v *Value) GetInt(path string, def ...int) int {
	return Get[int](v, path, def...)
}

// GetInt64 reads an int64 at path, defaulting as described by Get.
func (v *Value) GetInt64(path string, def ...int64) int64 {
	return Get[int64](v, path, def...)
}

// GetUint64 reads an unsigned integer at path, defaulting as described by Get.
func (v *Value) GetUint64(path string, def ...uint64) uint64 {
	return Get[uint64](v, path, def...)
}

// GetTime reads an RFC 3339 string at path, defaulting as described by Get.
func (v *Value) GetTime(path string, def ...time.Time) time.Time {
	return Get[time.Time](v, path, def...)
}

// GetFloat reads a number at path, defaulting as described by Get.
func (v *Value) GetFloat(path string, def ...float64) float64 {
	return Get[float64](v, path, def...)
}

// GetString reads a string at path, defaulting as described by Get.
func (v *Value) GetString(path string, def ...string) string {
	return Get[string](v, path, def...)
}

// GetBool reads a boolean at path, defaulting as described by Get.
func (v *Value) GetBool(path string, def ...bool) bool {
	return Get[bool](v, path, def...)
}

// GetArray returns a shallow copy of the array at path, or nil on failure.
// The nodes, including JSON null nodes, belong to the original tree.
func (v *Value) GetArray(path string) []*Value {
	return Get[[]*Value](v, path)
}

// Get reads path as T. Missing or invalid paths, nil receivers, JSON null
// and conversion failures return the first default, or the zero value of T.
// An empty path selects v. Use v.Get to distinguish lookup errors.
func Get[T any](v *Value, path string, def ...T) T {
	node := v.getNode(path)
	if node != nil && node.kind != KindNull {
		var result T
		if readInto(node, &result) {
			return result
		}
	}
	if len(def) > 0 {
		return def[0]
	}
	var zero T
	return zero
}

// Typed getters return the same default for invalid and missing paths. Resolve
// each segment immediately so a failed lookup can skip the rest of the path.
func (v *Value) getNode(path string) *Value {
	for len(path) != 0 && v != nil {
		if path[0] == '[' {
			part, next, err := parseBracket(path, 0)
			if err != nil {
				return nil
			}
			if part.isIndex {
				if v.kind != KindArray {
					return nil
				}
				items := v.data.([]*Value)
				i := pathIndex(part.index, len(items))
				if i < 0 || i >= len(items) {
					return nil
				}
				v = items[i]
			} else {
				if v.kind != KindObject || !utf8.ValidString(path[:next]) {
					return nil
				}
				v, _ = v.lookup(part.key)
			}
			path = path[next:]
		} else {
			if v.kind != KindObject {
				return nil
			}
			i := 0
			var high byte
			for i < len(path) && path[i] != '.' && path[i] != '[' && path[i] != ']' {
				high |= path[i]
				i++
			}
			if i == 0 || (high >= utf8.RuneSelf && !utf8.ValidString(path[:i])) {
				return nil
			}
			v, _ = v.lookup(path[:i])
			if i == len(path) {
				return v
			}
			path = path[i:]
		}
		if len(path) == 0 || path[0] == '[' {
			continue
		}
		if path[0] != '.' || len(path) == 1 || path[1] == '[' {
			return nil
		}
		path = path[1:]
	}
	return v
}

func readInto[T any](v *Value, dst *T) bool {
	switch out := any(dst).(type) {
	case *int:
		if v.kind != KindNumber {
			return false
		}
		n, err := strconv.Atoi(v.text)
		*out = n
		return err == nil
	case *int64:
		return readSigned(v, out, 64)
	case *int32:
		return readSigned(v, out, 32)
	case *int16:
		return readSigned(v, out, 16)
	case *int8:
		return readSigned(v, out, 8)
	case *uint:
		return readUnsigned(v, out, strconv.IntSize)
	case *uint64:
		return readUnsigned(v, out, 64)
	case *time.Time:
		if v.kind != KindString {
			return false
		}
		t, err := time.Parse(time.RFC3339, v.text)
		*out = t
		return err == nil
	case *uint32:
		return readUnsigned(v, out, 32)
	case *uint16:
		return readUnsigned(v, out, 16)
	case *uint8:
		return readUnsigned(v, out, 8)
	case *float32:
		return readFloat(v, out, 32)
	case *float64:
		return readFloat(v, out, 64)
	case *json.Number:
		if !isNumberText(v) {
			return false
		}
		*out = json.Number(v.ownedString(v.text))
		return true
	case *string:
		if v.kind != KindString {
			return false
		}
		*out = v.ownedString(v.text)
		return true
	case *bool:
		*out = v.boolean
		return v.kind == KindBool
	case **Value:
		*out = v
		return true
	case *[]*Value:
		if v.kind != KindArray {
			return false
		}
		*out = append([]*Value{}, v.data.([]*Value)...)
		return true
	case *[]int:
		return readSlice(v, out)
	case *[]int64:
		return readSlice(v, out)
	case *[]int32:
		return readSlice(v, out)
	case *[]int16:
		return readSlice(v, out)
	case *[]int8:
		return readSlice(v, out)
	case *[]uint:
		return readSlice(v, out)
	case *[]uint64:
		return readSlice(v, out)
	case *[]uint32:
		return readSlice(v, out)
	case *[]uint16:
		return readSlice(v, out)
	case *[]uint8:
		return readSlice(v, out)
	case *[]float32:
		return readSlice(v, out)
	case *[]float64:
		return readSlice(v, out)
	case *[]json.Number:
		return readTextSlice(v, out, KindNumber)
	case *[]string:
		return readTextSlice(v, out, KindString)
	case *[]bool:
		return readSlice(v, out)
	}

	// encoding/json silently accepts null for non-nullable elements and
	// truncates or pads fixed arrays. Reject those conversions first.
	t := reflect.TypeOf(dst).Elem()
	if t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
		if v.kind != KindArray {
			return false
		}
		items := v.data.([]*Value)
		if t.Kind() == reflect.Array && len(items) != t.Len() {
			return false
		}
		switch t.Elem().Kind() {
		case reflect.Ptr, reflect.Map, reflect.Slice, reflect.Interface:
		default:
			for _, item := range items {
				if item.kind == KindNull {
					return false
				}
			}
		}
	}
	// Keep the fast-path destination from escaping through json.Unmarshal.
	var decoded T
	data, err := v.MarshalTo(nil)
	if err != nil || json.Unmarshal(data, &decoded) != nil {
		return false
	}
	*dst = decoded
	return true
}

// encoding/json also accepts strings containing exactly one JSON number.
func isNumberText(v *Value) bool {
	if v.kind != KindString {
		return v.kind == KindNumber
	}
	p := jsonParser{data: v.text}
	return len(p.data) != 0 && p.scanNumber() == nil && p.pos == len(p.data)
}

func readTextSlice[T string | json.Number](v *Value, dst *[]T, kind Kind) bool {
	if v.kind != KindArray {
		return false
	}
	items := v.data.([]*Value)
	// Validate before allocating and size only the first bounded text block.
	size := 0
	for _, item := range items {
		if item.kind != kind && (kind != KindNumber || !isNumberText(item)) {
			return false
		}
		if item.borrowed && size < textBlockLimit && len(item.text) <= packedTextLimit {
			size += len(item.text)
		}
	}
	var buf strings.Builder
	buf.Grow(minInt(size, textBlockLimit))
	result := make([]T, len(items))
	for i, item := range items {
		result[i] = T(cloneText(item, item.text, &buf))
	}
	*dst = result
	return true
}

func readFloat[T float32 | float64](v *Value, dst *T, bits int) bool {
	if v.kind != KindNumber {
		return false
	}
	// Parse at the destination precision to avoid double rounding.
	n, err := strconv.ParseFloat(v.text, bits)
	*dst = T(n)
	return err == nil
}

func readSigned[T int8 | int16 | int32 | int64](v *Value, dst *T, bits int) bool {
	if v.kind != KindNumber {
		return false
	}
	n, err := strconv.ParseInt(v.text, 10, bits)
	*dst = T(n)
	return err == nil
}

func readUnsigned[T uint | uint8 | uint16 | uint32 | uint64](v *Value, dst *T, bits int) bool {
	if v.kind != KindNumber {
		return false
	}
	n, err := strconv.ParseUint(v.text, 10, bits)
	*dst = T(n)
	return err == nil
}

func readSlice[T any](v *Value, dst *[]T) bool {
	if v.kind != KindArray {
		return false
	}
	items := v.data.([]*Value)
	result := make([]T, len(items))
	for i, item := range items {
		if !readInto(item, &result[i]) {
			return false
		}
	}
	*dst = result
	return true
}
