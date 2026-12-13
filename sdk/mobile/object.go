package mobile

import "encoding/json"

// Object is a JSON object from a mobile command or observation.
type Object = map[string]any

// ObjectAt returns a nested object or nil for absent or non-object fields.
func ObjectAt(obj Object, key string) Object {
	value, _ := obj[key].(Object)
	return value
}

// String reads a string field, defaulting to an empty string.
func String(obj Object, key string) string {
	s, _ := obj[key].(string)
	return s
}

// Objects returns only the object entries of an array field.
func Objects(obj Object, key string) []Object {
	if list, ok := obj[key].([]Object); ok {
		return list
	}
	items, _ := obj[key].([]any)
	out := make([]Object, 0, len(items))
	for _, item := range items {
		if value, ok := item.(Object); ok {
			out = append(out, value)
		}
	}
	return out
}

// Integer reads both decoded JSON numbers and native values. A bad revision or
// array index must never round or saturate to a usable one.
func Integer(value any) (int64, bool) {
	switch n := value.(type) {
	case json.Number:
		if v, err := n.Int64(); err == nil {
			return v, true
		}
	case int:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case uint32:
		return int64(n), true
	case uint64:
		if int64(n) >= 0 {
			return int64(n), true
		}
	case float64:
		if v := int64(n); float64(v) == n {
			return v, true
		}
	}
	return 0, false
}
