package theme

import (
	"iter"
	"reflect"
)

func isDerived(field reflect.StructField) bool {
	return field.Tag.Get("json") == "-"
}

// rawFields walks serializable fields in declaration order. Derived render
// values are tagged json:"-" and are neither copied nor validated.
func rawFields(typ reflect.Type) iter.Seq2[int, reflect.StructField] {
	return func(yield func(int, reflect.StructField) bool) {
		for index := range typ.NumField() {
			field := typ.Field(index)
			if !field.IsExported() || isDerived(field) {
				continue
			}

			if !yield(index, field) {
				return
			}
		}
	}
}

// clone returns a deep copy of the theme: serializable fields (pointers, slices,
// arrays and nested structs) are copied recursively, derived fields are recomputed
// by derive, so the copy is render-ready and never aliases the source.
func (t Theme) clone() Theme {
	return cloneValue(reflect.ValueOf(t)).Interface().(Theme).derive() //nolint:forcetypeassert // cloneValue preserves the Theme type
}

// cloneValue recursively deep-copies a serializable theme value.
//
//nolint:cyclop // one branch per reflect kind
func cloneValue(value reflect.Value) reflect.Value {
	switch value.Kind() {
	case reflect.Struct:
		cloned := reflect.New(value.Type()).Elem()

		for index := range rawFields(value.Type()) {
			cloned.Field(index).Set(cloneValue(value.Field(index)))
		}

		return cloned
	case reflect.Pointer:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}

		cloned := reflect.New(value.Type().Elem())
		cloned.Elem().Set(cloneValue(value.Elem()))

		return cloned
	case reflect.Slice:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}

		cloned := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
		for index := range value.Len() {
			cloned.Index(index).Set(cloneValue(value.Index(index)))
		}

		return cloned
	case reflect.Array:
		cloned := reflect.New(value.Type()).Elem()
		for index := range value.Len() {
			cloned.Index(index).Set(cloneValue(value.Index(index)))
		}

		return cloned
	default:
		return value
	}
}
