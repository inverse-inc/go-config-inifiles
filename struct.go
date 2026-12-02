package inifiles

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Marshaler encodes a struct field or list item as one INI value.
type Marshaler interface {
	MarshalINI() (string, error)
}

// Unmarshaler decodes one INI value into a struct field or list item.
// ReadStruct calls UnmarshalINI on a fresh value and assigns it on success.
type Unmarshaler interface {
	UnmarshalINI(string) error
}

var (
	marshalerType   = reflect.TypeFor[Marshaler]()
	unmarshalerType = reflect.TypeFor[Unmarshaler]()
)

// ReadStruct reads a section into dst, which must be a non-nil pointer to a
// struct. It falls back to the configured default section for missing fields.
// Missing parameters leave their fields unchanged. If any field fails to
// decode, dst is left unchanged.
//
// Exported fields use the first available name from the ini tag, the json
// tag, or the Go field name. A tag of "-" skips the field when that tag
// takes precedence. JSON tag options are ignored. Supported field types
// are strings, booleans, integers, unsigned integers, and floats, including
// named types with those underlying types. Arrays and slices of these types
// use comma-separated values by default. Use ini_sep:"|" to set a different
// separator, or ini_indexed:"true" to use numbered keys such as key.0 and
// key.1. Use ini_indexed:"no-dot" for key0 and key1. Whitespace around
// delimited items is trimmed. A field or item can implement Unmarshaler
// to decode its own value.
func (c *Config) ReadStruct(sect string, dst any) error {
	if sect == "" {
		return ErrEmptyArg
	}
	ptr := reflect.ValueOf(dst)
	if ptr.Kind() != reflect.Pointer || ptr.IsNil() || ptr.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("inifiles: ReadStruct requires a non-nil pointer to a struct, got %T", dst)
	}
	target := ptr.Elem()
	fields, err := c.structFields(target.Type(), unmarshalerType)
	if err != nil {
		return err
	}

	decoded := reflect.New(target.Type()).Elem()
	decoded.Set(target)
	for _, field := range fields {
		if err := c.readStructField(sect, field, decoded.Field(field.index)); err != nil {
			return fmt.Errorf("inifiles: section %q, parameter %q, field %s: %w",
				sect, field.key, target.Type().Field(field.index).Name, err)
		}
	}
	target.Set(decoded)
	return nil
}

// WriteStruct updates a section from src, which must be a struct or a
// non-nil pointer to a struct. It uses the same field rules as ReadStruct.
// A field or item can implement Marshaler to encode its own value.
// Zero values are written, and other parameters and comments are preserved
// by NewVal. Use WriteFile or Rewrite to save the updated configuration.
func (c *Config) WriteStruct(sect string, src any) error {
	if sect == "" {
		return ErrEmptyArg
	}
	header := sectionRe.FindStringSubmatch("[" + sect + "]")
	if strings.ContainsAny(sect, "\r\n\x15") || header == nil || header[1] != sect {
		return fmt.Errorf("inifiles: invalid section name %q", sect)
	}
	value := reflect.Indirect(reflect.ValueOf(src))
	if value.Kind() != reflect.Struct {
		return fmt.Errorf("inifiles: WriteStruct requires a struct or a non-nil pointer to a struct, got %T", src)
	}
	fields, err := c.structFields(value.Type(), marshalerType)
	if err != nil {
		return err
	}

	values := make([][]string, len(fields))
	for i, field := range fields {
		raw, err := formatStructField(value.Field(field.index), field)
		if err != nil {
			return fmt.Errorf("inifiles: section %q, parameter %q, field %s: %w",
				sect, field.key, value.Type().Field(field.index).Name, err)
		}
		values[i] = raw
	}
	for i, field := range fields {
		if err := c.writeStructField(sect, field, values[i]); err != nil {
			return err
		}
	}
	return nil
}

type structField struct {
	index       int
	key         string
	separator   string
	indexPrefix string
}

func (c *Config) readStructField(sect string, field structField, dst reflect.Value) error {
	if field.indexPrefix != "" {
		items, err := c.readIndexedStructItems(sect, field.key, field.indexPrefix)
		if err != nil || items == nil {
			return err
		}
		return parseStructItems(dst, items)
	}
	if raw, ok := c.Val(sect, field.key); ok {
		return parseStructValue(dst, raw, field.separator)
	}
	return nil
}

func (c *Config) writeStructField(sect string, field structField, values []string) error {
	if field.indexPrefix != "" {
		return c.writeIndexedStructItems(sect, field.key, field.indexPrefix, values)
	}
	return c.NewVal(sect, field.key, strings.Split(values[0], "\n")...)
}

func (c *Config) structFields(t, hook reflect.Type) ([]structField, error) {
	var fields []structField
	seen := make(map[string]string)
	allowed := map[rune]struct{}{c.opts.CommentChar: {}}
	for _, r := range c.opts.AllowedCommentChars {
		allowed[r] = struct{}{}
	}

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		key := field.Tag.Get("ini")
		if key == "-" {
			continue
		}
		if key == "" {
			tag := field.Tag.Get("json")
			if tag == "-" {
				continue
			}
			key, _, _ = strings.Cut(tag, ",")
		}
		if key == "" {
			key = field.Name
		}
		storedKey := c.caseify(key)
		if c.opts.PHPCompat {
			storedKey = stripPHPTailArray(storedKey)
			if strings.HasSuffix(storedKey, "[]") {
				return nil, fmt.Errorf("inifiles: field %s has invalid parameter name %q", field.Name, key)
			}
		}
		match := paramRe.FindStringSubmatch(storedKey + "=")
		if strings.ContainsAny(storedKey, "\r\n\x15") || match == nil || match[1] != storedKey ||
			lineStartsWithComment(storedKey, allowed) {
			return nil, fmt.Errorf("inifiles: field %s has invalid parameter name %q", field.Name, key)
		}
		if previous, ok := seen[storedKey]; ok {
			return nil, fmt.Errorf("inifiles: fields %s and %s map to parameter %q", previous, field.Name, storedKey)
		}
		separator, tagged := field.Tag.Lookup("ini_sep")
		var indexPrefix string
		if tag, ok := field.Tag.Lookup("ini_indexed"); ok {
			if tag == "no-dot" {
				indexPrefix = storedKey
			} else {
				enabled, err := strconv.ParseBool(tag)
				if err != nil {
					return nil, fmt.Errorf("inifiles: field %s has invalid ini_indexed value %q", field.Name, tag)
				}
				if enabled {
					indexPrefix = storedKey + "."
				}
			}
		}
		indexed := indexPrefix != ""
		element := field.Type
		list := (element.Kind() == reflect.Slice || element.Kind() == reflect.Array) &&
			(indexed || tagged || !hasStructHook(element, hook))
		if list {
			element = element.Elem()
		}
		if !isStructScalar(element.Kind()) && !hasStructHook(element, hook) {
			return nil, fmt.Errorf("inifiles: field %s has unsupported type %s", field.Name, field.Type)
		}
		switch {
		case indexed && !list:
			return nil, fmt.Errorf("inifiles: field %s uses ini_indexed outside an array or slice", field.Name)
		case indexed && tagged:
			return nil, fmt.Errorf("inifiles: field %s uses both ini_indexed and ini_sep", field.Name)
		case tagged && !list:
			return nil, fmt.Errorf("inifiles: field %s uses ini_sep on a scalar", field.Name)
		case tagged:
			r, size := utf8.DecodeRuneInString(separator)
			if size != len(separator) || !utf8.ValidString(separator) || !unicode.IsPrint(r) || unicode.IsSpace(r) {
				return nil, fmt.Errorf("inifiles: field %s requires a single printable, non-whitespace ini_sep", field.Name)
			}
		case list && !indexed:
			separator = ","
		}
		seen[storedKey] = field.Name
		fields = append(fields, structField{index: i, key: storedKey, separator: separator, indexPrefix: indexPrefix})
	}
	for _, indexed := range fields {
		if indexed.indexPrefix == "" {
			continue
		}
		for _, other := range fields {
			if indexed.index == other.index {
				continue
			}
			conflict := other.key
			if indexed.indexPrefix == other.indexPrefix {
				conflict = indexed.indexPrefix + "0"
			} else if indexedStructSuffix(other.key, indexed.indexPrefix) == "" {
				continue
			}
			return nil, fmt.Errorf("inifiles: fields %s and %s both map to parameter %q",
				t.Field(indexed.index).Name, t.Field(other.index).Name, conflict)
		}
	}
	return fields, nil
}

func hasStructHook(t, hook reflect.Type) bool {
	return t.Kind() != reflect.Interface && (t.Implements(hook) || reflect.PointerTo(t).Implements(hook))
}

func isStructScalar(kind reflect.Kind) bool {
	switch kind {
	case reflect.String, reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64:
		return true
	}
	return false
}

func parseStructValue(field reflect.Value, raw, separator string) error {
	if separator == "" {
		return parseStructScalar(field, raw)
	}
	var parts []string
	if raw = strings.TrimSpace(raw); raw != "" {
		parts = strings.Split(raw, separator)
	} else if field.Kind() == reflect.Array && field.Len() == 1 {
		parts = []string{""}
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parseStructItems(field, parts)
}

func parseStructItems(field reflect.Value, parts []string) error {
	if field.Kind() == reflect.Slice {
		field.Set(reflect.MakeSlice(field.Type(), len(parts), len(parts)))
	} else if len(parts) != field.Len() {
		return fmt.Errorf("expected array length %d, got %d", field.Len(), len(parts))
	}
	for i, part := range parts {
		if err := parseStructScalar(field.Index(i), part); err != nil {
			return fmt.Errorf("item %d: %w", i+1, err)
		}
	}
	return nil
}

func parseStructScalar(field reflect.Value, raw string) error {
	if hasStructHook(field.Type(), unmarshalerType) {
		t := field.Type()
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		value := reflect.New(t)
		if err := value.Interface().(Unmarshaler).UnmarshalINI(raw); err != nil {
			return err
		}
		if field.Kind() != reflect.Pointer {
			value = value.Elem()
		}
		field.Set(value)
		return nil
	}
	switch field.Kind() {
	case reflect.String:
		field.SetString(raw)
	case reflect.Bool:
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return err
		}
		field.SetBool(value)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		value, err := strconv.ParseInt(raw, 10, field.Type().Bits())
		if err != nil {
			return err
		}
		field.SetInt(value)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		value, err := strconv.ParseUint(raw, 10, field.Type().Bits())
		if err != nil {
			return err
		}
		field.SetUint(value)
	case reflect.Float32, reflect.Float64:
		value, err := strconv.ParseFloat(raw, field.Type().Bits())
		if err != nil {
			return err
		}
		field.SetFloat(value)
	}
	return nil
}

func formatStructField(value reflect.Value, field structField) ([]string, error) {
	if field.indexPrefix != "" {
		return formatStructItems(value)
	}
	raw, err := formatStructValue(value, field.separator)
	return []string{raw}, err
}

func formatStructValue(field reflect.Value, separator string) (string, error) {
	if separator == "" {
		return formatStructScalar(field)
	}
	parts, err := formatStructItems(field)
	if err != nil {
		return "", err
	}
	for i, raw := range parts {
		part := strings.TrimSpace(raw)
		if strings.Contains(part, separator) {
			return "", fmt.Errorf("item %d contains the separator %q", i+1, separator)
		}
		if strings.ContainsAny(part, "\r\n\x15") {
			return "", fmt.Errorf("item %d contains a line break", i+1)
		}
		parts[i] = part
	}
	if field.Kind() == reflect.Slice && len(parts) == 1 && parts[0] == "" {
		return "", fmt.Errorf("a single empty item cannot be encoded")
	}
	return strings.Join(parts, separator), nil
}

func formatStructItems(field reflect.Value) ([]string, error) {
	parts := make([]string, field.Len())
	for i := range parts {
		raw, err := formatStructScalar(field.Index(i))
		if err != nil {
			return nil, fmt.Errorf("item %d: %w", i+1, err)
		}
		parts[i] = raw
	}
	return parts, nil
}

func formatStructScalar(field reflect.Value) (string, error) {
	if hook, ok := field.Interface().(Marshaler); ok {
		if field.Kind() == reflect.Pointer && field.IsNil() {
			return "", fmt.Errorf("cannot marshal a nil %s", field.Type())
		}
		return hook.MarshalINI()
	}
	if reflect.PointerTo(field.Type()).Implements(marshalerType) {
		value := reflect.New(field.Type())
		value.Elem().Set(field)
		return value.Interface().(Marshaler).MarshalINI()
	}
	switch field.Kind() {
	case reflect.Bool:
		return strconv.FormatBool(field.Bool()), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(field.Int(), 10), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return strconv.FormatUint(field.Uint(), 10), nil
	case reflect.Float32, reflect.Float64:
		return strconv.FormatFloat(field.Float(), 'g', -1, field.Type().Bits()), nil
	default:
		return field.String(), nil
	}
}
