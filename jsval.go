package main

// JSON values with the behaviour of the Node.js original: objects keep the order of their keys,
// numbers are float64 and print as JavaScript prints them, and strings are escaped as
// JSON.stringify escapes them. The tool results are compared byte for byte with the original.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Obj is a JSON object that keeps the insertion order of its keys.
type Obj struct {
	keys []string
	m    map[string]any
}

func newObj() *Obj { return &Obj{m: map[string]any{}} }

// Set adds a key at the end, or replaces the value of an existing key in place.
func (o *Obj) Set(k string, v any) *Obj {
	if _, ok := o.m[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.m[k] = v
	return o
}

func (o *Obj) Get(k string) (any, bool) {
	if o == nil {
		return nil, false
	}
	v, ok := o.m[k]
	return v, ok
}

// V is the value of a key; nil when the key is absent (as undefined) or null.
func (o *Obj) V(k string) any {
	if o == nil {
		return nil
	}
	return o.m[k]
}

func (o *Obj) Has(k string) bool {
	if o == nil {
		return false
	}
	_, ok := o.m[k]
	return ok
}

func (o *Obj) Keys() []string {
	if o == nil {
		return nil
	}
	return o.keys
}

func (o *Obj) Len() int {
	if o == nil {
		return 0
	}
	return len(o.keys)
}

// jsKeyOrder gives the keys in JavaScript's property order: integer keys ascending, then the others in
// insertion order.
func jsKeyOrder(keys []string) []string {
	var ints []uint64
	isInt := map[string]bool{}
	for _, k := range keys {
		if n, ok := arrayIndex(k); ok {
			ints = append(ints, n)
			isInt[k] = true
		}
	}
	if len(ints) == 0 {
		return keys
	}
	sort.Slice(ints, func(i, j int) bool { return ints[i] < ints[j] })
	out := make([]string, 0, len(keys))
	for _, n := range ints {
		out = append(out, strconv.FormatUint(n, 10))
	}
	for _, k := range keys {
		if !isInt[k] {
			out = append(out, k)
		}
	}
	return out
}

// arrayIndex: a canonical integer key (0 .. 2^32-2), which JavaScript orders first.
func arrayIndex(k string) (uint64, bool) {
	if k == "" || len(k) > 10 || (len(k) > 1 && k[0] == '0') {
		return 0, false
	}
	for i := 0; i < len(k); i++ {
		if k[i] < '0' || k[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseUint(k, 10, 64)
	if err != nil || n > 4294967294 {
		return 0, false
	}
	return n, true
}

// parseJSON reads one JSON document as JSON.parse does: objects as *Obj, arrays as []any, numbers as
// float64, and nothing but white space after it.
func parseJSON(data []byte) (any, error) {
	if !utf8.Valid(data) {
		// TextDecoder replaces invalid bytes before JSON.parse sees them
		data = bytes.ToValidUTF8(data, []byte("�"))
	}
	// TextDecoder drops a byte order mark
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := parseValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("unexpected data after the JSON value")
	}
	return v, nil
}

func parseValue(dec *json.Decoder) (any, error) {
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch x := t.(type) {
	case json.Delim:
		switch x {
		case '{':
			o := newObj()
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, ok := kt.(string)
				if !ok {
					return nil, errors.New("object key is not a string")
				}
				v, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				o.Set(k, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			o.keys = jsKeyOrder(o.keys)
			return o, nil
		case '[':
			a := []any{}
			for dec.More() {
				v, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				a = append(a, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return a, nil
		}
		return nil, fmt.Errorf("unexpected %q", x)
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil && !math.IsInf(f, 0) {
			return nil, err
		}
		return f, nil
	case string, bool, nil:
		return x, nil
	}
	return nil, errors.New("unexpected token")
}

// jsNumber prints a number as JavaScript's Number.prototype.toString does.
func jsNumber(f float64) string {
	if f == 0 {
		return "0"
	}
	if math.IsNaN(f) {
		return "NaN"
	}
	if math.IsInf(f, 1) {
		return "Infinity"
	}
	if math.IsInf(f, -1) {
		return "-Infinity"
	}
	neg := f < 0
	if neg {
		f = -f
	}
	// shortest digits that read back as f, and the decimal exponent
	s := strconv.FormatFloat(f, 'e', -1, 64)
	mant, expText, _ := strings.Cut(s, "e")
	exp, _ := strconv.Atoi(expText)
	digits := strings.Replace(mant, ".", "", 1)
	k := len(digits)
	n := exp + 1
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	switch {
	case k <= n && n <= 21:
		b.WriteString(digits)
		b.WriteString(strings.Repeat("0", n-k))
	case 0 < n && n <= 21:
		b.WriteString(digits[:n])
		b.WriteByte('.')
		b.WriteString(digits[n:])
	case -6 < n && n <= 0:
		b.WriteString("0.")
		b.WriteString(strings.Repeat("0", -n))
		b.WriteString(digits)
	default:
		b.WriteString(digits[:1])
		if k > 1 {
			b.WriteByte('.')
			b.WriteString(digits[1:])
		}
		b.WriteByte('e')
		if n-1 >= 0 {
			b.WriteByte('+')
		}
		b.WriteString(strconv.Itoa(n - 1))
	}
	return b.String()
}

const hexDigits = "0123456789abcdef"

// writeJSString escapes as JSON.stringify: the quote, the backslash and the control characters only.
func writeJSString(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c != '"' && c != '\\' {
			continue
		}
		b.WriteString(s[start:i])
		switch c {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteString(`\u00`)
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&0xf])
		}
		start = i + 1
	}
	b.WriteString(s[start:])
	b.WriteByte('"')
}

// undefined marks a value that JSON.stringify leaves out of an object and prints as null in an array.
type undefinedT struct{}

var undefined = undefinedT{}

func isUndefined(v any) bool {
	_, ok := v.(undefinedT)
	return ok
}

// stringify prints a value as JSON.stringify(value) without indentation.
func stringify(v any) string {
	var b bytes.Buffer
	writeValue(&b, v)
	return b.String()
}

func writeValue(b *bytes.Buffer, v any) {
	switch x := v.(type) {
	case nil, undefinedT:
		b.WriteString("null")
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			b.WriteString("null")
		} else {
			b.WriteString(jsNumber(x))
		}
	case int:
		b.WriteString(strconv.Itoa(x))
	case string:
		writeJSString(b, x)
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			writeValue(b, e)
		}
		b.WriteByte(']')
	case []string:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSString(b, e)
		}
		b.WriteByte(']')
	case *Obj:
		if x == nil {
			b.WriteString("null")
			return
		}
		b.WriteByte('{')
		first := true
		for _, k := range x.keys {
			e := x.m[k]
			if isUndefined(e) {
				continue
			}
			if !first {
				b.WriteByte(',')
			}
			first = false
			writeJSString(b, k)
			b.WriteByte(':')
			writeValue(b, e)
		}
		b.WriteByte('}')
	default:
		panic(fmt.Sprintf("stringify: unsupported type %T", v))
	}
}

// ---- small helpers with JavaScript's meaning

func asObj(v any) *Obj {
	o, _ := v.(*Obj)
	return o
}

func isObject(v any) bool {
	o, ok := v.(*Obj)
	return ok && o != nil
}

func asArray(v any) ([]any, bool) {
	a, ok := v.([]any)
	return a, ok
}

// field is the value of a key of an object; nil for anything that is not an object.
func field(v any, name string) any {
	if o := asObj(v); o != nil {
		return o.V(name)
	}
	return nil
}

func isNumber(v any) (float64, bool) {
	f, ok := v.(float64)
	return f, ok
}

// finiteNumber: a number that is not NaN or infinite.
func finiteNumber(v any) (float64, bool) {
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

func isInteger(v any) bool {
	f, ok := finiteNumber(v)
	return ok && f == math.Trunc(f)
}

// jsRound is Math.round: halves go up, also below zero.
func jsRound(f float64) float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return f
	}
	// f - floor(f) is exact, where floor(f + 0.5) is not (0.49999999999999994 + 0.5 is 1)
	r := math.Floor(f)
	if f-r >= 0.5 {
		r++
	}
	if r == 0 && f < 0 {
		return math.Copysign(0, -1)
	}
	return r
}

// round is the original's round(v, decimals): Math.round(v * 10^d) / 10^d.
func round(v float64, decimals int) float64 {
	f := math.Pow(10, float64(decimals))
	return jsRound(v*f) / f
}

// numericText matches /^\s*[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?\s*$/ and gives Number(text).
func numericText(s string) (float64, bool) {
	t := strings.TrimFunc(s, isJSSpace)
	if t == "" {
		return 0, false
	}
	i := 0
	if t[i] == '+' || t[i] == '-' {
		i++
	}
	intDigits := 0
	for i < len(t) && t[i] >= '0' && t[i] <= '9' {
		i++
		intDigits++
	}
	fracDigits := 0
	if i < len(t) && t[i] == '.' {
		i++
		for i < len(t) && t[i] >= '0' && t[i] <= '9' {
			i++
			fracDigits++
		}
	}
	if intDigits == 0 && fracDigits == 0 {
		return 0, false
	}
	if i < len(t) && (t[i] == 'e' || t[i] == 'E') {
		i++
		if i < len(t) && (t[i] == '+' || t[i] == '-') {
			i++
		}
		n := 0
		for i < len(t) && t[i] >= '0' && t[i] <= '9' {
			i++
			n++
		}
		if n == 0 {
			return 0, false
		}
	}
	if i != len(t) {
		return 0, false
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil && !math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// isJSSpace: the characters of \s in a JavaScript regular expression, and of String.prototype.trim.
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func jsTrim(s string) string { return strings.TrimFunc(s, isJSSpace) }

// asDouble: a number, or text holding one; the default otherwise.
func asDouble(v any, d float64) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		if f, ok := numericText(x); ok {
			return f
		}
	}
	return d
}

// asString: text, or a number as text; ok is false otherwise.
func asString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case float64:
		return jsNumber(x), true
	}
	return "", false
}

// jsString is String(v) for the values a JSON document holds.
func jsString(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case undefinedT:
		return "undefined"
	case string:
		return x
	case float64:
		return jsNumber(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			if e != nil && !isUndefined(e) {
				parts[i] = jsString(e)
			}
		}
		return strings.Join(parts, ",")
	}
	return "[object Object]"
}

// utf16Len is the length of a string as JavaScript counts it.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xffff {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// utf16Prefix is s.slice(0, n) with JavaScript's count; a cut inside a surrogate pair drops the pair.
func utf16Prefix(s string, n int) string {
	count := 0
	for i, r := range s {
		w := 1
		if r > 0xffff {
			w = 2
		}
		if count+w > n {
			return s[:i]
		}
		count += w
	}
	return s
}
