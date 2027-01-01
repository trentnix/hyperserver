// Package reflectutil checks interface values at framework boundaries.
package reflectutil

import "reflect"

// IsNil reports whether v is nil or holds a typed nil.
func IsNil(v any) bool {
	switch value := reflect.ValueOf(v); value.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}
