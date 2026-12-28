// Follows Garmin's FIT SDK, so Garmin's FIT Protocol License applies to this file and not the MIT
// license of this repository. See THIRD-PARTY-NOTICES.md.

package main

// A FIT decoder that follows the decoder of Garmin's FIT JavaScript SDK (src/decoder.js, with the
// options the original uses: raw enum values, sub-fields and components expanded, scale and offset
// applied). It reads the whole file, with the same checks (header, sizes, CRC), but keeps only the
// messages the tools read: session, lap, set, workout, workout step and exercise title. Their
// profile is generated from the SDK (fitprofile_gen.go).

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
)

type fitMesgProfile struct {
	Key    string
	Fields map[int]*fitFieldProfile
}

type fitFieldProfile struct {
	Num           int
	Name          string
	Numeric       bool
	IsString      bool
	ComponentBase int // the base type that the bits of a field with components are read as; -1 without one
	Array         bool
	Scale         []float64
	ScaleIsArray  bool
	Offset        []float64
	Components    []int
	Bits          []int
	SubFields     []fitSubField
}

type fitSubField struct {
	Name         string
	Numeric      bool
	Scale        []float64
	ScaleIsArray bool
	Offset       []float64
	Map          []fitSubMap
}

type fitSubMap struct {
	Name  string
	Value float64
}

type fitEnumName struct{ Raw, Const string }

// The most messages of each kind kept from one file. A real activity has far fewer; a wrong or
// hostile file with millions of tiny messages would otherwise take gigabytes of memory, and the
// plan of a strength session is compared step against step.
var fitMaxMessages = map[string]int{
	"sessionMesgs":       1_000,
	"lapMesgs":           20_000,
	"setMesgs":           20_000,
	"workoutMesgs":       100,
	"workoutStepMesgs":   2_000,
	"exerciseTitleMesgs": 2_000,
}

// fitMesg is a decoded message: field name -> float64, string, or []any of them (nil for an invalid
// value inside an array). A field without a valid value is absent.
type fitMesg map[string]any

// fitMessages by their key (lapMesgs, setMesgs...), as the SDK names them.
type fitFile map[string][]fitMesg

type fitBase struct {
	size    int
	invalid float64
	isFloat bool
}

var fitBaseTypes = map[byte]fitBase{
	0x00: {1, 0xFF, false},
	0x01: {1, 0x7F, false},
	0x02: {1, 0xFF, false},
	0x03: {2, 0x7FFF, false},
	0x04: {2, 0xFFFF, false},
	0x05: {4, 0x7FFFFFFF, false},
	0x06: {4, 0xFFFFFFFF, false},
	0x07: {1, 0x00, false},
	0x08: {4, 0xFFFFFFFF, true},
	0x09: {8, 0xFFFFFFFFFFFFFFFF, true},
	0x0A: {1, 0x00, false},
	0x0B: {2, 0x0000, false},
	0x0C: {4, 0x00000000, false},
	0x0D: {1, 0xFF, false},
	0x0E: {8, 0x7FFFFFFFFFFFFFFF, false},
	0x0F: {8, 0xFFFFFFFFFFFFFFFF, false},
	0x10: {8, 0x0000000000000000, false},
}

const (
	fitBaseString = 0x07
	fitBaseByte   = 0x0D
)

type fitFieldDef struct {
	num      int
	size     int
	baseType byte
}

type fitDef struct {
	littleEndian bool
	globalNum    int
	fields       []fitFieldDef
	size         int
	devSize      int
	profile      *fitMesgProfile
}

type fitDecoder struct {
	data []byte
	pos  int
	crc  uint16
	defs [16]*fitDef
	out  fitFile
}

type fitError struct{ msg string }

func (e *fitError) Error() string { return e.msg }

func (d *fitDecoder) fail(msg string) {
	panic(&fitError{strings.TrimRight(fmt.Sprintf("FIT Runtime Error at byte %d %s", d.pos, msg), " ")})
}

var fitCRCTable = [16]uint16{
	0x0000, 0xCC01, 0xD801, 0x1400, 0xF001, 0x3C00, 0x2800, 0xE401,
	0xA001, 0x6C00, 0x7800, 0xB401, 0x5000, 0x9C01, 0x8801, 0x4400,
}

func fitCRC(crc uint16, b []byte) uint16 {
	for _, v := range b {
		tmp := fitCRCTable[crc&0xF]
		crc = (crc >> 4) & 0x0FFF
		crc = crc ^ tmp ^ fitCRCTable[v&0xF]
		tmp = fitCRCTable[crc&0xF]
		crc = (crc >> 4) & 0x0FFF
		crc = crc ^ tmp ^ fitCRCTable[(v>>4)&0xF]
	}
	return crc
}

func (d *fitDecoder) read(n int) []byte {
	if d.pos+n > len(d.data) {
		panic(&fitError{fmt.Sprintf("FIT Runtime Error end of stream at byte %d", d.pos)})
	}
	b := d.data[d.pos : d.pos+n]
	d.pos += n
	d.crc = fitCRC(d.crc, b)
	return b
}

func (d *fitDecoder) peek() byte {
	if d.pos >= len(d.data) {
		panic(&fitError{"Offset is outside the bounds of the DataView"})
	}
	return d.data[d.pos]
}

// isFIT: a header of 12 or 14 bytes with ".FIT" as its data type, and room for the CRC.
func (d *fitDecoder) isFIT() bool {
	if d.pos >= len(d.data) {
		return false
	}
	size := int(d.data[d.pos])
	if size != 14 && size != 12 {
		return false
	}
	// the SDK compares the length of the whole stream, not what is left of it
	if len(d.data) < size+2 {
		return false
	}
	if d.pos+12 > len(d.data) {
		return false
	}
	return string(d.data[d.pos+8:d.pos+12]) == ".FIT"
}

// decodeFIT decodes every FIT file in the data (a .fit download can chain several).
func decodeFIT(data []byte) (out fitFile, err error) {
	d := &fitDecoder{data: data, out: fitFile{}}
	defer func() {
		if r := recover(); r != nil {
			if fe, ok := r.(*fitError); ok {
				out, err = nil, fe
				return
			}
			out, err = nil, &fitError{fmt.Sprint(r)}
		}
	}()
	for d.pos < len(d.data) {
		d.decodeNextFile()
	}
	return d.out, nil
}

func (d *fitDecoder) decodeNextFile() {
	start := d.pos
	if !d.isFIT() {
		d.fail("input is not a FIT file")
	}
	d.crc = 0
	headerSize := int(d.read(1)[0])
	d.read(1) // protocol version
	d.read(2) // profile version
	dataSize := int(binary.LittleEndian.Uint32(d.read(4)))
	d.read(4) // ".FIT"
	if headerSize == 14 {
		d.read(2) // header CRC
	}
	for d.pos < start+headerSize+dataSize {
		d.decodeNextRecord()
	}
	calculated := d.crc
	crc := binary.LittleEndian.Uint16(d.read(2))
	if crc != calculated {
		d.fail("CRC error")
	}
}

func (d *fitDecoder) decodeNextRecord() {
	header := d.peek()
	switch {
	case header&0x80 == 0x80:
		d.fail("unexpected compressed timestamp header found")
	case header&0x40 == 0:
		d.decodeMessage()
	default:
		d.decodeDefinition()
	}
}

func (d *fitDecoder) decodeDefinition() {
	header := d.read(1)[0]
	def := &fitDef{}
	local := header & 0x0F
	d.read(1) // reserved
	def.littleEndian = d.read(1)[0] == 0
	g := d.read(2)
	if def.littleEndian {
		def.globalNum = int(binary.LittleEndian.Uint16(g))
	} else {
		def.globalNum = int(binary.BigEndian.Uint16(g))
	}
	n := int(d.read(1)[0])
	for i := 0; i < n; i++ {
		b := d.read(3)
		f := fitFieldDef{num: int(b[0]), size: int(b[1]), baseType: b[2] & 0x1F}
		if _, ok := fitBaseTypes[f.baseType]; !ok {
			d.fail("")
		}
		def.fields = append(def.fields, f)
		def.size += f.size
	}
	if header&0x20 == 0x20 {
		devFields := int(d.read(1)[0])
		for i := 0; i < devFields; i++ {
			def.devSize += int(d.read(3)[1])
		}
	}
	def.profile = fitMessages[def.globalNum]
	d.defs[local] = def
	if def.profile != nil {
		if _, ok := d.out[def.profile.Key]; !ok {
			d.out[def.profile.Key] = []fitMesg{}
		}
	}
}

// fitValue is a field while its message is decoded.
type fitValue struct {
	raw        any // float64, string or []any
	value      any
	num        int
	isSub      bool
	isExpanded bool
}

func (d *fitDecoder) decodeMessage() {
	header := d.read(1)[0]
	def := d.defs[header&0x0F]
	if def == nil {
		d.fail("")
	}
	if def.profile == nil {
		// a message the tools do not read: its bytes count for the CRC only
		d.read(def.size)
		d.read(def.devSize)
		return
	}
	if len(d.out[def.profile.Key]) >= fitMaxMessages[def.profile.Key] {
		panic(&fitError{fmt.Sprintf("the file has more than %d %s", fitMaxMessages[def.profile.Key], def.profile.Key)})
	}
	fields := def.profile.Fields
	message := map[string]*fitValue{}
	var order []string
	set := func(name string, v *fitValue) {
		if _, ok := message[name]; !ok {
			order = append(order, name)
		}
		message[name] = v
	}
	var withSubFields, toExpand []string
	for _, fd := range def.fields {
		field := fields[fd.num]
		isArray := fd.size > fitBaseTypes[fd.baseType].size
		if field != nil {
			isArray = field.Array
		}
		raw := d.readValue(fd, def.littleEndian, isArray)
		if raw == nil || field == nil {
			continue
		}
		set(field.Name, &fitValue{raw: raw, num: fd.num})
		if len(field.SubFields) > 0 {
			withSubFields = append(withSubFields, field.Name)
		}
		if len(field.Components) > 0 {
			toExpand = append(toExpand, field.Name)
		}
	}
	d.read(def.devSize)

	// sub-fields: a copy of the field under the name that its reference field selects
	for _, name := range withSubFields {
		field := fields[message[name].num]
		for i := range field.SubFields {
			sub := &field.SubFields[i]
			for _, m := range sub.Map {
				ref := message[m.Name]
				if ref == nil {
					continue
				}
				if f, ok := ref.raw.(float64); ok && f == m.Value {
					src := message[field.Name]
					raw := src.raw
					if a, ok := raw.([]any); ok {
						raw = append([]any{}, a...)
					}
					set(sub.Name, &fitValue{raw: raw, num: src.num, isSub: true})
					break
				}
			}
		}
	}

	// components: the bits of a field give the value of another field (avgSpeed -> enhancedAvgSpeed)
	expanded := map[string]*fitValue{}
	var expandedOrder []string
	expandedArray := map[string]bool{}
	expandedInvalid := map[string]float64{}
	for len(toExpand) > 0 {
		name := toExpand[0]
		toExpand = toExpand[1:]
		src := message[name]
		if src == nil {
			src = expanded[name]
		}
		field := fields[src.num]
		if src.isSub || len(field.Components) == 0 || field.ComponentBase < 0 {
			continue
		}
		base := fitBaseTypes[byte(field.ComponentBase)]
		if fitOnlyInvalid(src.raw, base.invalid) {
			continue
		}
		bits := newFitBitStream(src.raw, base.size*8)
		for j, component := range field.Components {
			if bits.available < field.Bits[j] {
				break
			}
			target := fields[component]
			if target == nil {
				// the SDK fails here too (a TypeError): no profile has such a component
				d.fail("")
			}
			if expanded[target.Name] == nil {
				invalid := 255.0
				if target.ComponentBase >= 0 {
					invalid = fitBaseTypes[byte(target.ComponentBase)].invalid
				}
				expanded[target.Name] = &fitValue{raw: []any{}, value: []any{}, num: target.Num, isExpanded: true}
				expandedOrder = append(expandedOrder, target.Name)
				expandedArray[target.Name] = target.Array
				expandedInvalid[target.Name] = invalid
			}
			value := bits.readBits(field.Bits[j])
			// undo the scale and offset of the component, then apply the target field's
			value = value/field.Scale[j] - field.Offset[j]
			rawValue := (value + target.Offset[0]) * target.Scale[0]
			e := expanded[target.Name]
			e.raw = append(e.raw.([]any), rawValue)
			if rawValue == expandedInvalid[target.Name] {
				e.value = append(e.value.([]any), nil)
			} else {
				e.value = append(e.value.([]any), value)
			}
			if len(target.Components) > 0 {
				toExpand = append(toExpand, target.Name)
			}
			if bits.available <= 0 {
				break
			}
		}
	}
	for _, key := range expandedOrder {
		e := expanded[key]
		e.value = fitSanitize(e.value.([]any), expandedArray[key])
		e.raw = fitSanitize(e.raw.([]any), expandedArray[key])
		set(key, e)
	}

	// scale and offset
	out := fitMesg{}
	for _, name := range order {
		v := message[name]
		if !v.isExpanded {
			field := fields[v.num]
			numeric, scale, scaleIsArray, offset := field.Numeric, field.Scale, field.ScaleIsArray, field.Offset
			if v.isSub {
				numeric = false
				for i := range field.SubFields {
					if field.SubFields[i].Name == name {
						s := &field.SubFields[i]
						numeric, scale, scaleIsArray, offset = s.Numeric, s.Scale, s.ScaleIsArray, s.Offset
					}
				}
			}
			v.value = v.raw
			if numeric && !(scaleIsArray && len(scale) > 1) {
				s, o := scale[0], offset[0]
				switch raw := v.raw.(type) {
				case float64:
					v.value = raw/s - o
				case []any:
					scaled := make([]any, len(raw))
					for i, x := range raw {
						if f, ok := x.(float64); ok {
							scaled[i] = f/s - o
						}
					}
					v.value = scaled
				}
			}
		}
		// a key with a null value stays in the SDK's message; every reader treats it as absent
		if v.value != nil {
			out[name] = v.value
		}
	}
	d.out[def.profile.Key] = append(d.out[def.profile.Key], out)
}

func fitOnlyInvalid(raw any, invalid float64) bool {
	if a, ok := raw.([]any); ok {
		for _, x := range a {
			f, ok := x.(float64)
			if !ok || !(f == invalid || f != f) {
				return false
			}
		}
		return true
	}
	f, ok := raw.(float64)
	return ok && f == invalid
}

// fitSanitize: nil when every value is null; the list for an array field, else the first value.
func fitSanitize(values []any, isArray bool) any {
	all := true
	for _, v := range values {
		if v != nil {
			all = false
		}
	}
	if all {
		return nil
	}
	if isArray {
		return values
	}
	return values[0]
}

func (d *fitDecoder) readSingle(base byte, b []byte, little bool) float64 {
	var order binary.ByteOrder = binary.BigEndian
	if little {
		order = binary.LittleEndian
	}
	switch base {
	case 0x0D, 0x00, 0x02, 0x0A:
		return float64(b[0])
	case 0x01:
		return float64(int8(b[0]))
	case 0x04, 0x0B:
		return float64(order.Uint16(b))
	case 0x03:
		return float64(int16(order.Uint16(b)))
	case 0x06, 0x0C:
		return float64(order.Uint32(b))
	case 0x05:
		return float64(int32(order.Uint32(b)))
	case 0x0F, 0x10:
		return float64(order.Uint64(b))
	case 0x0E:
		return float64(int64(order.Uint64(b)))
	case 0x08:
		return float64(math.Float32frombits(order.Uint32(b)))
	case 0x09:
		return math.Float64frombits(order.Uint64(b))
	}
	panic(&fitError{fmt.Sprintf("Unsupported FIT base type: %d", base)})
}

// readValue reads one field: nil for an invalid value, a string, a number, or a list for an array field.
func (d *fitDecoder) readValue(fd fitFieldDef, little, isArray bool) any {
	base := fitBaseTypes[fd.baseType]
	b := d.read(fd.size)
	if fd.size%base.size != 0 {
		return nil
	}
	if fd.baseType == fitBaseString {
		// TextDecoder, then the replacement characters are removed
		s := strings.ReplaceAll(decodeFitText(b), "�", "")
		parts := strings.Split(s, "\x00")
		for len(parts) > 0 && parts[len(parts)-1] == "" {
			parts = parts[:len(parts)-1]
		}
		if len(parts) == 0 {
			return nil
		}
		return parts[0]
	}
	count := fd.size / base.size
	if count == 0 {
		// the SDK reads an empty list, which has only null values
		return nil
	}
	if count == 1 {
		v := d.readSingle(fd.baseType, b, little)
		if v == base.invalid || v != v {
			return nil
		}
		if !isArray {
			return v
		}
		return []any{v}
	}
	values := make([]any, count)
	onlyInvalid := true
	for i := 0; i < count; i++ {
		v := d.readSingle(fd.baseType, b[i*base.size:(i+1)*base.size], little)
		values[i] = v
		if !(v == base.invalid || v != v) {
			onlyInvalid = false
		}
	}
	if onlyInvalid {
		return nil
	}
	if fd.baseType != fitBaseByte {
		for i, x := range values {
			v := x.(float64)
			if v == base.invalid || v != v {
				values[i] = nil
			}
		}
	}
	return fitSanitize(values, isArray)
}

func decodeFitText(b []byte) string {
	// ignoreBOM is set in the SDK: a byte order mark stays
	return strings.ToValidUTF8(string(b), "�")
}

// fitBitStream reads the bits of a value, or of the values of an array, lowest bit first.
type fitBitStream struct {
	data      []uint64
	perValue  int
	available int
	bitPos    int
}

func newFitBitStream(raw any, bitsPerValue int) *fitBitStream {
	s := &fitBitStream{perValue: bitsPerValue}
	add := func(x any) {
		f, _ := x.(float64)
		// a JavaScript bit operation takes the value modulo 2^32
		s.data = append(s.data, uint64(int64(f)))
	}
	if a, ok := raw.([]any); ok {
		for _, x := range a {
			add(x)
		}
	} else {
		add(raw)
	}
	s.available = bitsPerValue * len(s.data)
	return s
}

func (s *fitBitStream) readBits(n int) float64 {
	var value uint64
	for i := 0; i < n; i++ {
		if s.available <= 0 {
			panic(&fitError{"FIT Runtime Error no bits available."})
		}
		idx := s.bitPos / s.perValue
		bit := (s.data[idx] >> uint(s.bitPos%s.perValue)) & 1
		value |= bit << uint(i)
		s.bitPos++
		s.available--
	}
	return float64(value)
}
