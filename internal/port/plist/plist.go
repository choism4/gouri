// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Extracted from internal/port/cargomobile2/apple/target.go (translated from
// plist 1.10.0 stream/{mod,xml_reader,binary_reader,ascii_reader}.rs,
// date.rs, and integer.rs) so both cargomobile2/apple and tauri/process share
// one validated, cycle-safe, work-bounded property list reader.

package plist

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

var (
	// ErrNotDict is returned when the root plist value is not a dictionary.
	ErrNotDict = errors.New("plist root is not a dictionary")
	// ErrKeyNotFound is returned when the target key is absent from the root dictionary.
	ErrKeyNotFound = errors.New("plist key not found")
	// ErrNotString is returned when the target key maps to a non-string value.
	ErrNotString = errors.New("plist value is not a string")
)

func ReadTopLevelString(data []byte, targetKey string) (string, error) {
	if len(data) < 8 {
		return "", fmt.Errorf("plist shorter than 8 bytes")
	}
	if bytes.Equal(data[:8], []byte("bplist00")) {
		return parseBinaryPlistString(data, targetKey)
	}
	// Match plist 1.10.0 stream/mod.rs: try XML first; fall back to ASCII only if
	// no XML document markup was started.
	ver, xmlStarted, err := parseXMLPlistString(data, targetKey)
	if err == nil {
		return ver, nil
	}
	if xmlStarted {
		return "", err
	}
	return parseOpenStepPlistString(data, targetKey)
}

const maxPlistDepth = 512

// parsePlistInteger mirrors plist::Integer::from_str (plist 1.10.0 src/integer.rs).
func parsePlistInteger(s string) bool {
	if strings.ContainsRune(s, '_') {
		return false
	}
	if strings.HasPrefix(s, "0x") {
		trimmed := s
		for strings.HasPrefix(trimmed, "0x") {
			trimmed = trimmed[2:]
		}
		// Rust u64::from_str_radix accepts a single leading '+'.
		if strings.HasPrefix(trimmed, "+") {
			trimmed = trimmed[1:]
		}
		if trimmed == "" {
			return false
		}
		_, err := strconv.ParseUint(trimmed, 16, 64)
		return err == nil
	}
	if _, err := strconv.ParseInt(s, 10, 64); err == nil {
		return true
	}
	if strings.HasPrefix(s, "+") {
		_, err := strconv.ParseUint(s[1:], 10, 64)
		return err == nil
	}
	_, err := strconv.ParseUint(s, 10, 64)
	return err == nil
}

// parsePlistReal mirrors Rust str::parse::<f64> (plist 1.10.0 src/stream/xml_reader.rs).
// Rejects whitespace, underscores, and hexadecimal floats (e.g. 0x1p0) that Go's
// strconv.ParseFloat would otherwise accept.
func parsePlistReal(s string) bool {
	if s == "" || strings.TrimSpace(s) != s {
		return false
	}
	lower := strings.ToLower(s)
	switch lower {
	case "inf", "+inf", "-inf", "infinity", "+infinity", "-infinity", "nan", "+nan", "-nan":
		return true
	}
	if strings.ContainsAny(s, "_xXpP") {
		return false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		// Rust str::parse::<f64> accepts overflow to ±Inf and underflow to ±0.0.
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange && (math.IsInf(f, 0) || f == 0) {
			return true
		}
		return false
	}
	return true
}

// parsePlistRFC3339Date mirrors Date::from_xml_format (RFC 3339 via `time` crate).
func parsePlistRFC3339Date(s string) bool {
	if len(s) < 20 {
		return false
	}
	if _, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return true
	}
	// Accept lowercase 't' or 'z' or space separator per RFC 3339 / `time` crate.
	buf := []byte(s)
	if buf[10] == 't' || buf[10] == ' ' {
		buf[10] = 'T'
	}
	if buf[len(buf)-1] == 'z' {
		buf[len(buf)-1] = 'Z'
	}
	_, err := time.Parse(time.RFC3339Nano, string(buf))
	return err == nil
}

func isUnicodeWhitespace(r rune) bool {
	return unicode.IsSpace(r)
}

func isASCIIWS(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

// parseXMLPlistVersion mirrors plist 1.10.0 stream/xml_reader.rs.
func parseXMLPlistString(data []byte, targetKey string) (string, bool, error) {
	if !utf8.Valid(data) {
		return "", false, fmt.Errorf("invalid UTF-8 in XML plist")
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	xmlStarted := false
	sawPlist := false
	plistClosed := false
	sawRootValue := false
	rootIsDict := false
	foundVersion := false
	var versionVal string
	versionIsString := false

	type dictState struct {
		expectVal bool
		lastKey   string
		isRoot    bool
	}
	var stack []string
	var dicts []dictState

	finishValue := func(isString bool, strVal string) error {
		if len(dicts) == 0 || stack[len(stack)-1] != "dict" {
			return nil
		}
		d := &dicts[len(dicts)-1]
		if !d.expectVal {
			return fmt.Errorf("expected <key> in <dict>")
		}
		d.expectVal = false
		if d.isRoot && d.lastKey == targetKey {
			foundVersion = true
			versionIsString = isString
			versionVal = strVal
		}
		return nil
	}

	readScalarText := func(endName string) (string, error) {
		var sb strings.Builder
		for {
			tok, err := dec.Token()
			if err == io.EOF {
				return "", fmt.Errorf("unclosed XML element <%s>", endName)
			}
			if err != nil {
				return "", err
			}
			switch t := tok.(type) {
			case xml.CharData:
				sb.Write(t)
			case xml.EndElement:
				if t.Name.Local != endName {
					return "", fmt.Errorf("mismatched closing tag </%s>, expected </%s>", t.Name.Local, endName)
				}
				return sb.String(), nil
			case xml.StartElement:
				return "", fmt.Errorf("unexpected opening tag <%s> inside <%s>", t.Name.Local, endName)
			case xml.Comment, xml.ProcInst, xml.Directive:
				// Match xml_reader.rs read_content: skip.
			}
		}
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			// Match xml_reader.rs:90-94: ReadResult::Eof marks xml_doc_started() = true,
			// so <plist/> and <plist></plist> fail instead of falling back to AsciiReader.
			xmlStarted = true
			break
		}
		if err != nil {
			return "", xmlStarted, err
		}
		switch el := tok.(type) {
		case xml.ProcInst, xml.Directive:
			xmlStarted = true
			continue
		case xml.Comment:
			continue
		case xml.CharData:
			for _, r := range string(el) {
				if !isUnicodeWhitespace(r) {
					return "", xmlStarted, fmt.Errorf("unexpected character data in XML plist")
				}
			}
		case xml.StartElement:
			name := el.Name.Local
			if !sawPlist {
				if name != "plist" {
					// Match xml_reader.rs: allow bare plist value elements (e.g. <dict>...</dict>)
					// only if they are valid plist tags; unknown tags error before xmlStarted is set.
					switch name {
					case "dict", "array", "string", "key", "data", "date", "integer", "real", "true", "false":
						sawPlist = true
						stack = append(stack, "plist")
					default:
						return "", xmlStarted, fmt.Errorf("unknown plist XML element <%s>", name)
					}
				} else {
					sawPlist = true
					stack = append(stack, "plist")
					continue
				}
			}
			if plistClosed {
				return "", xmlStarted, fmt.Errorf("unexpected element <%s> after </plist>", name)
			}
			if len(stack) > maxPlistDepth {
				return "", xmlStarted, fmt.Errorf("XML plist nesting exceeds maximum depth")
			}
			parent := stack[len(stack)-1]
			if parent == "plist" {
				if sawRootValue {
					return "", xmlStarted, fmt.Errorf("multiple root values inside <plist>")
				}
				sawRootValue = true
				if name == "dict" {
					rootIsDict = true
				}
			} else if parent == "dict" {
				d := &dicts[len(dicts)-1]
				if name == "key" {
					if d.expectVal {
						return "", xmlStarted, fmt.Errorf("expected value after <key> %q, got <key>", d.lastKey)
					}
					k, err := readScalarText("key")
					if err != nil {
						return "", xmlStarted, err
					}
					d.lastKey = k
					d.expectVal = true
					continue
				}
				if !d.expectVal {
					return "", xmlStarted, fmt.Errorf("expected <key> in <dict>, got <%s>", name)
				}
			} else if parent != "array" {
				return "", xmlStarted, fmt.Errorf("unexpected element <%s> inside <%s>", name, parent)
			}

			switch name {
			case "dict":
				if err := finishValue(false, ""); err != nil {
					return "", xmlStarted, err
				}
				xmlStarted = true
				dicts = append(dicts, dictState{isRoot: parent == "plist"})
				stack = append(stack, "dict")
			case "array":
				if err := finishValue(false, ""); err != nil {
					return "", xmlStarted, err
				}
				xmlStarted = true
				stack = append(stack, "array")
			case "string":
				v, err := readScalarText("string")
				if err != nil {
					return "", xmlStarted, err
				}
				if err := finishValue(true, v); err != nil {
					return "", xmlStarted, err
				}
				xmlStarted = true
			case "data":
				raw, err := readScalarText("data")
				if err != nil {
					return "", xmlStarted, err
				}
				var clean strings.Builder
				clean.Grow(len(raw))
				for i := 0; i < len(raw); i++ {
					if !isASCIIWS(raw[i]) {
						clean.WriteByte(raw[i])
					}
				}
				if _, err := base64.StdEncoding.DecodeString(clean.String()); err != nil {
					return "", xmlStarted, fmt.Errorf("invalid base64 in <data>: %w", err)
				}
				if err := finishValue(false, ""); err != nil {
					return "", xmlStarted, err
				}
				xmlStarted = true
			case "date":
				raw, err := readScalarText("date")
				if err != nil {
					return "", xmlStarted, err
				}
				if !parsePlistRFC3339Date(raw) {
					return "", xmlStarted, fmt.Errorf("invalid date %q in <date>", raw)
				}
				if err := finishValue(false, ""); err != nil {
					return "", xmlStarted, err
				}
				xmlStarted = true
			case "integer":
				raw, err := readScalarText("integer")
				if err != nil {
					return "", xmlStarted, err
				}
				if !parsePlistInteger(raw) {
					return "", xmlStarted, fmt.Errorf("invalid integer %q in <integer>", raw)
				}
				if err := finishValue(false, ""); err != nil {
					return "", xmlStarted, err
				}
				xmlStarted = true
			case "real":
				raw, err := readScalarText("real")
				if err != nil {
					return "", xmlStarted, err
				}
				if !parsePlistReal(raw) {
					return "", xmlStarted, fmt.Errorf("invalid real %q in <real>", raw)
				}
				if err := finishValue(false, ""); err != nil {
					return "", xmlStarted, err
				}
				xmlStarted = true
			case "true", "false":
				// Match xml_reader.rs: emit boolean on start tag and let any non-whitespace
				// text or child element before </true> or </false> fail.
				if err := finishValue(false, ""); err != nil {
					return "", xmlStarted, err
				}
				xmlStarted = true
				stack = append(stack, name)
			default:
				return "", xmlStarted, fmt.Errorf("unknown plist XML element <%s>", name)
			}
		case xml.EndElement:
			name := el.Name.Local
			if len(stack) == 0 || stack[len(stack)-1] != name {
				return "", xmlStarted, fmt.Errorf("unexpected closing tag </%s>", name)
			}
			if name == "dict" {
				d := dicts[len(dicts)-1]
				if d.expectVal {
					return "", xmlStarted, fmt.Errorf("missing value for <key> %q in <dict>", d.lastKey)
				}
				dicts = dicts[:len(dicts)-1]
			} else if name == "plist" {
				plistClosed = true
			}
			stack = stack[:len(stack)-1]
		}
	}
	if !sawPlist || !sawRootValue || len(stack) > 1 || (len(stack) == 1 && stack[0] != "plist") {
		if !xmlStarted {
			return "", false, fmt.Errorf("empty XML plist")
		}
		return "", xmlStarted, fmt.Errorf("incomplete XML plist")
	}
	if !plistClosed && len(stack) == 1 && stack[0] == "plist" && bytes.Contains(data, []byte("<plist")) {
		return "", xmlStarted, fmt.Errorf("unclosed <plist> element")
	}
	if !rootIsDict {
		return "", xmlStarted, ErrNotDict
	}
	if !foundVersion {
		return "", xmlStarted, ErrKeyNotFound
	}
	if !versionIsString {
		return "", xmlStarted, ErrNotString
	}
	return versionVal, xmlStarted, nil
}

func readBEUint(b []byte) uint64 {
	var v uint64
	for _, c := range b {
		v = (v << 8) | uint64(c)
	}
	return v
}

func parseBPListCount(data []byte, pos uint64, maxOffset uint64, lowNibble byte) (uint64, uint64, error) {
	if lowNibble < 0x0F {
		return uint64(lowNibble), pos + 1, nil
	}
	if pos+1 >= maxOffset {
		return 0, 0, fmt.Errorf("truncated bplist length marker")
	}
	// Match plist 1.10.0 binary_reader.rs read_object_len: masks low 2 bits of int marker byte.
	shift := data[pos+1] & 0x03
	byteLen := uint64(1) << shift
	start := pos + 2
	if byteLen > maxOffset-start {
		return 0, 0, fmt.Errorf("truncated bplist length value")
	}
	n := readBEUint(data[start : start+byteLen])
	if n > maxOffset {
		return 0, 0, fmt.Errorf("bplist length %d exceeds data section", n)
	}
	return n, start + byteLen, nil
}

func decodeStrictUTF16BE(raw []byte) (string, error) {
	if len(raw)%2 != 0 {
		return "", fmt.Errorf("odd UTF-16BE byte length")
	}
	count := len(raw) / 2
	units := make([]uint16, count)
	for i := 0; i < count; i++ {
		units[i] = binary.BigEndian.Uint16(raw[i*2 : i*2+2])
	}
	var out strings.Builder
	out.Grow(len(raw))
	for i := 0; i < len(units); i++ {
		u := units[i]
		if utf16.IsSurrogate(rune(u)) {
			if u >= 0xD800 && u <= 0xDBFF {
				if i+1 >= len(units) {
					return "", fmt.Errorf("unpaired UTF-16BE high surrogate")
				}
				lo := units[i+1]
				if lo < 0xDC00 || lo > 0xDFFF {
					return "", fmt.Errorf("unpaired UTF-16BE high surrogate")
				}
				out.WriteRune(utf16.DecodeRune(rune(u), rune(lo)))
				i++
			} else {
				return "", fmt.Errorf("unpaired UTF-16BE low surrogate")
			}
		} else {
			out.WriteRune(rune(u))
		}
	}
	return out.String(), nil
}

// isValidBPListTrailerSize mirrors binary_reader.rs: matches 1 | 2 | 3 | 4 | 8.
func isValidBPListTrailerSize(s uint64) bool {
	return s == 1 || s == 2 || s == 3 || s == 4 || s == 8
}

// parseBinaryPlistVersion mirrors plist 1.10.0 stream/binary_reader.rs.
func parseBinaryPlistString(data []byte, targetKey string) (string, error) {
	if len(data) < 40 {
		return "", fmt.Errorf("bplist too short")
	}
	dataLen := uint64(len(data))
	tableEnd := dataLen - 32
	trailer := data[tableEnd:]
	offsetIntSize := uint64(trailer[6])
	objectRefSize := uint64(trailer[7])
	numObjects := binary.BigEndian.Uint64(trailer[8:16])
	topObject := binary.BigEndian.Uint64(trailer[16:24])
	offsetTableOffset := binary.BigEndian.Uint64(trailer[24:32])

	if !isValidBPListTrailerSize(offsetIntSize) || !isValidBPListTrailerSize(objectRefSize) {
		return "", fmt.Errorf("invalid bplist trailer sizes")
	}
	if offsetTableOffset < 8 || offsetTableOffset > tableEnd {
		return "", fmt.Errorf("invalid bplist offset table offset")
	}
	if topObject >= numObjects {
		return "", fmt.Errorf("invalid bplist top object index")
	}
	tableBytes := tableEnd - offsetTableOffset
	if numObjects > tableBytes/offsetIntSize {
		return "", fmt.Errorf("truncated bplist offset table")
	}

	readOffset := func(idx uint64) (uint64, error) {
		if idx >= numObjects {
			return 0, fmt.Errorf("bplist object ref out of bounds")
		}
		p := offsetTableOffset + idx*offsetIntSize
		off := readBEUint(data[p : p+offsetIntSize])
		// Documented safety departure: reject offsets pointing into the 8-byte "bplist00" header.
		if off < 8 || off >= tableEnd {
			return 0, fmt.Errorf("bplist object offset %d out of bounds", off)
		}
		return off, nil
	}

	// Stricter than plist 1.10.0 binary_reader.rs: validate every offset table
	// entry up front against [8, tableEnd) (including unreachable entries).
	for i := uint64(0); i < numObjects; i++ {
		if _, err := readOffset(i); err != nil {
			return "", err
		}
	}

	const (
		stateUnvisited byte = 0
		stateVisiting  byte = 1
		stateValid     byte = 2
	)
	state := make(map[uint64]byte)
	strCache := make(map[uint64]string)
	isStrObj := make(map[uint64]bool)

	maxWork := uint64(100000)
	if dataLen*16 > maxWork {
		maxWork = dataLen * 16
	}
	var work uint64
	charge := func(n uint64) error {
		if n > maxWork || work > maxWork-n {
			return fmt.Errorf("bplist expansion limit exceeded")
		}
		work += n
		return nil
	}

	// Date bounds match Rust SystemTime::checked_add/checked_sub around plist epoch 2001-01-01.
	const plistEpochUnixSecs = 978307200.0

	var validateObj func(idx uint64, depth int) error
	validateObj = func(idx uint64, depth int) error {
		if depth > maxPlistDepth {
			return fmt.Errorf("bplist nesting exceeds maximum depth")
		}
		switch state[idx] {
		case stateValid:
			return nil
		case stateVisiting:
			return fmt.Errorf("bplist contains cycle at object %d", idx)
		}
		if err := charge(1); err != nil {
			return err
		}
		off, err := readOffset(idx)
		if err != nil {
			return err
		}
		state[idx] = stateVisiting
		marker := data[off]
		high := marker & 0xF0
		low := marker & 0x0F

		switch high {
		case 0x00:
			// plist 1.10.0 binary_reader.rs: 0x00 (null) and 0x0F (fill) are unimplemented errors!
			if low != 0x08 && low != 0x09 {
				return fmt.Errorf("unsupported bplist marker 0x%02x", marker)
			}
		case 0x10:
			if low > 4 {
				return fmt.Errorf("invalid bplist int size 0x%02x", marker)
			}
			nBytes := uint64(1) << low
			if nBytes > tableEnd-(off+1) {
				return fmt.Errorf("truncated bplist integer")
			}
			if low == 4 {
				// 16-byte signed big-endian i128 must fit in u64 (upper 64 bits == 0).
				hi64 := binary.BigEndian.Uint64(data[off+1 : off+9])
				if hi64 != 0 {
					return fmt.Errorf("bplist integer out of range")
				}
			}
		case 0x20:
			if low != 2 && low != 3 {
				return fmt.Errorf("invalid bplist real size 0x%02x", marker)
			}
			nBytes := uint64(1) << low
			if nBytes > tableEnd-(off+1) {
				return fmt.Errorf("truncated bplist real")
			}
		case 0x30:
			if low != 3 {
				return fmt.Errorf("invalid bplist date marker 0x%02x", marker)
			}
			if 8 > tableEnd-(off+1) {
				return fmt.Errorf("truncated bplist date")
			}
			secs := math.Float64frombits(binary.BigEndian.Uint64(data[off+1 : off+9]))
			if math.IsNaN(secs) || math.IsInf(secs, 0) {
				return fmt.Errorf("infinite or NaN bplist date")
			}
			// Guard against huge timestamps overflowing Go/Rust SystemTime (approx u64 seconds).
			abs := math.Abs(secs)
			if abs+plistEpochUnixSecs > float64(math.MaxInt64) {
				return fmt.Errorf("bplist date out of range")
			}
		case 0x40:
			count, bodyStart, err := parseBPListCount(data, off, tableEnd, low)
			if err != nil {
				return err
			}
			if count > tableEnd-bodyStart {
				return fmt.Errorf("truncated bplist data")
			}
		case 0x50:
			count, bodyStart, err := parseBPListCount(data, off, tableEnd, low)
			if err != nil {
				return err
			}
			if count > tableEnd-bodyStart {
				return fmt.Errorf("truncated bplist ASCII string")
			}
			raw := data[bodyStart : bodyStart+count]
			if !utf8.Valid(raw) {
				return fmt.Errorf("invalid UTF-8 in bplist string")
			}
			strCache[idx] = string(raw)
			isStrObj[idx] = true
		case 0x60:
			count, bodyStart, err := parseBPListCount(data, off, tableEnd, low)
			if err != nil {
				return err
			}
			if count > (tableEnd-bodyStart)/2 {
				return fmt.Errorf("truncated bplist UTF-16 string")
			}
			s, err := decodeStrictUTF16BE(data[bodyStart : bodyStart+count*2])
			if err != nil {
				return err
			}
			strCache[idx] = s
			isStrObj[idx] = true
		case 0x80:
			if low >= 8 {
				return fmt.Errorf("invalid bplist uid marker 0x%02x", marker)
			}
			nBytes := uint64(low) + 1
			if nBytes > tableEnd-(off+1) {
				return fmt.Errorf("truncated bplist uid")
			}
		case 0xA0:
			count, refsStart, err := parseBPListCount(data, off, tableEnd, low)
			if err != nil {
				return err
			}
			if count > (tableEnd-refsStart)/objectRefSize {
				return fmt.Errorf("truncated bplist array refs")
			}
			if err := charge(count); err != nil {
				return err
			}
			for i := uint64(0); i < count; i++ {
				rp := refsStart + i*objectRefSize
				ref := readBEUint(data[rp : rp+objectRefSize])
				if err := validateObj(ref, depth+1); err != nil {
					return err
				}
			}
		case 0xD0:
			count, refsStart, err := parseBPListCount(data, off, tableEnd, low)
			if err != nil {
				return err
			}
			if count > (tableEnd-refsStart)/(2*objectRefSize) {
				return fmt.Errorf("truncated bplist dict refs")
			}
			if err := charge(count * 2); err != nil {
				return err
			}
			for i := uint64(0); i < count; i++ {
				kp := refsStart + i*objectRefSize
				vp := refsStart + (count+i)*objectRefSize
				kRef := readBEUint(data[kp : kp+objectRefSize])
				vRef := readBEUint(data[vp : vp+objectRefSize])
				if err := validateObj(kRef, depth+1); err != nil {
					return err
				}
				if !isStrObj[kRef] {
					return fmt.Errorf("bplist dict key is not a string")
				}
				if err := validateObj(vRef, depth+1); err != nil {
					return err
				}
			}
		default:
			return fmt.Errorf("unknown bplist marker 0x%02x", marker)
		}
		state[idx] = stateValid
		return nil
	}

	if err := validateObj(topObject, 0); err != nil {
		return "", err
	}
	topOff, err := readOffset(topObject)
	if err != nil {
		return "", err
	}
	topMarker := data[topOff]
	if topMarker&0xF0 != 0xD0 {
		return "", ErrNotDict
	}
	count, refsStart, err := parseBPListCount(data, topOff, tableEnd, topMarker&0x0F)
	if err != nil {
		return "", err
	}
	found := false
	var versionValRef uint64
	for i := uint64(0); i < count; i++ {
		kp := refsStart + i*objectRefSize
		vp := refsStart + (count+i)*objectRefSize
		kRef := readBEUint(data[kp : kp+objectRefSize])
		vRef := readBEUint(data[vp : vp+objectRefSize])
		if strCache[kRef] == targetKey {
			found = true
			versionValRef = vRef
		}
	}
	if !found {
		return "", ErrKeyNotFound
	}
	if !isStrObj[versionValRef] {
		return "", ErrNotString
	}
	return strCache[versionValRef], nil
}

// nextStepUnicodeMapping mirrors map_next_step_to_unicode in plist 1.10.0 stream/ascii_reader.rs.
var nextStepUnicodeMapping = [128]rune{
	0x00A0, 0x00C0, 0x00C1, 0x00C2, 0x00C3, 0x00C4, 0x00C5, 0x00C7,
	0x00C8, 0x00C9, 0x00CA, 0x00CB, 0x00CC, 0x00CD, 0x00CE, 0x00CF,
	0x00D0, 0x00D1, 0x00D2, 0x00D3, 0x00D4, 0x00D5, 0x00D6, 0x00D9,
	0x00DA, 0x00DB, 0x00DC, 0x00DD, 0x00DE, 0x00B5, 0x00D7, 0x00F7,
	0x00A9, 0x00A1, 0x00A2, 0x00A3, 0x2044, 0x00A5, 0x0192, 0x00A7,
	0x00A4, 0x2019, 0x201C, 0x00AB, 0x2039, 0x203A, 0xFB01, 0xFB02,
	0x00AE, 0x2013, 0x2020, 0x2021, 0x00B7, 0x00A6, 0x00B6, 0x2022,
	0x201A, 0x201E, 0x201D, 0x00BB, 0x2026, 0x2030, 0x00AC, 0x00BF,
	0x00B9, 0x02CB, 0x00B4, 0x02C6, 0x02DC, 0x00AF, 0x02D8, 0x02D9,
	0x00A8, 0x00B2, 0x02DA, 0x00B8, 0x00B3, 0x02DD, 0x02DB, 0x02C7,
	0x2014, 0x00B1, 0x00BC, 0x00BD, 0x00BE, 0x00E0, 0x00E1, 0x00E2,
	0x00E3, 0x00E4, 0x00E5, 0x00E7, 0x00E8, 0x00E9, 0x00EA, 0x00EB,
	0x00EC, 0x00C6, 0x00ED, 0x00AA, 0x00EE, 0x00EF, 0x00F0, 0x00F1,
	0x0141, 0x00D8, 0x0152, 0x00BA, 0x00F2, 0x00F3, 0x00F4, 0x00F5,
	0x00F6, 0x00E6, 0x00F9, 0x00FA, 0x00FB, 0x0131, 0x00FC, 0x00FD,
	0x0142, 0x00F8, 0x0153, 0x00DF, 0x00FE, 0x00FF, 0xFFFD, 0xFFFD,
}

func mapNextStepToUnicode(r rune) rune {
	if r < 128 || r > 0xff {
		return r
	}
	return nextStepUnicodeMapping[r-128]
}

// asciiReader mirrors plist 1.10.0 stream/ascii_reader.rs line-for-line.
type asciiReader struct {
	src     []byte
	pos     int
	hasCurr bool
	curr    byte
	hasPeek bool
	peek    byte
	started bool
}

type asciiEventKind uint8

const (
	asciiEvStartArray asciiEventKind = iota
	asciiEvStartDict
	asciiEvEndCollection
	asciiEvString
	asciiEvInteger
)

type asciiEvent struct {
	kind asciiEventKind
	str  string
}

func (r *asciiReader) readOne() (byte, bool) {
	if r.pos >= len(r.src) {
		return 0, false
	}
	b := r.src[r.pos]
	r.pos++
	return b, true
}

func (r *asciiReader) advance() (byte, bool) {
	r.curr, r.hasCurr = r.peek, r.hasPeek
	r.peek, r.hasPeek = r.readOne()
	if !r.started {
		r.started = true
		r.curr, r.hasCurr = r.peek, r.hasPeek
		r.peek, r.hasPeek = r.readOne()
	}
	return r.curr, r.hasCurr
}

func (r *asciiReader) advanceQuoted() (byte, error) {
	b, ok := r.advance()
	if !ok {
		return 0, fmt.Errorf("unclosed ASCII plist string")
	}
	return b, nil
}

func (r *asciiReader) readUTF16CodeUnit() (uint16, error) {
	var hex [4]byte
	for i := 0; i < 4; i++ {
		b, err := r.advanceQuoted()
		if err != nil {
			return 0, err
		}
		hex[i] = b
	}
	v, err := strconv.ParseUint(string(hex[:]), 16, 16)
	if err != nil {
		return 0, fmt.Errorf("invalid UTF-16 escape in ASCII plist")
	}
	return uint16(v), nil
}

func (r *asciiReader) readUTF16Escape() (string, error) {
	u0, err := r.readUTF16CodeUnit()
	if err != nil {
		return "", err
	}
	if u0 >= 0xD800 && u0 <= 0xDFFF {
		b, err := r.advanceQuoted()
		if err != nil {
			return "", err
		}
		if b != '\\' || !r.hasPeek || (r.peek != 'u' && r.peek != 'U') {
			return "", fmt.Errorf("invalid UTF-16 surrogate in ASCII plist")
		}
		if _, err := r.advanceQuoted(); err != nil {
			return "", err
		}
		u1, err := r.readUTF16CodeUnit()
		if err != nil {
			return "", err
		}
		if u0 >= 0xDC00 || u1 < 0xDC00 || u1 > 0xDFFF {
			return "", fmt.Errorf("invalid UTF-16 surrogate pair in ASCII plist")
		}
		return string(utf16.DecodeRune(rune(u0), rune(u1))), nil
	}
	return string(rune(u0)), nil
}

func (r *asciiReader) readQuotedString(quote byte) (asciiEvent, error) {
	var acc strings.Builder
	for {
		c, err := r.advanceQuoted()
		if err != nil {
			return asciiEvent{}, err
		}
		if c == quote {
			return asciiEvent{kind: asciiEvString, str: acc.String()}, nil
		}
		if c == '\\' {
			esc, err := r.advanceQuoted()
			if err != nil {
				return asciiEvent{}, err
			}
			switch esc {
			case '\\', '"':
				acc.WriteByte(esc)
			case 'a':
				acc.WriteByte('\a')
			case 'b':
				acc.WriteByte('\b')
			case 'f':
				acc.WriteByte('\f')
			case 'n':
				acc.WriteByte('\n')
			case 'r':
				acc.WriteByte('\r')
			case 't':
				acc.WriteByte('\t')
			case 'v':
				acc.WriteByte('\v')
			case 'U':
				s, err := r.readUTF16Escape()
				if err != nil {
					return asciiEvent{}, err
				}
				acc.WriteString(s)
			case '0', '1', '2', '3', '4', '5', '6', '7':
				b1, err := r.advanceQuoted()
				if err != nil {
					return asciiEvent{}, err
				}
				b2, err := r.advanceQuoted()
				if err != nil {
					return asciiEvent{}, err
				}
				oct := string([]byte{esc, b1, b2})
				val, err := strconv.ParseUint(oct, 8, 16)
				if err != nil || !utf8.ValidRune(rune(val)) {
					return asciiEvent{}, fmt.Errorf("invalid octal escape in ASCII plist")
				}
				acc.WriteRune(mapNextStepToUnicode(rune(val)))
			default:
				return asciiEvent{}, fmt.Errorf("invalid escape sequence in ASCII plist")
			}
		} else {
			// Match ascii_reader.rs: `c as char` (Latin-1 byte to Unicode scalar).
			acc.WriteRune(rune(c))
		}
	}
}

func (r *asciiReader) readUnquotedString(first byte) (asciiEvent, error) {
	acc := []byte{first}
	// Exact delimiters from plist 1.10.0 ascii_reader.rs:88-93.
	for r.hasPeek {
		c := r.peek
		if c == ' ' || c == ')' || c == '\r' || c == '\t' || c == ';' || c == ',' {
			break
		}
		b, ok := r.advance()
		if !ok {
			return asciiEvent{}, fmt.Errorf("unclosed ASCII plist string")
		}
		acc = append(acc, b)
	}
	if !utf8.Valid(acc) {
		return asciiEvent{}, fmt.Errorf("invalid UTF-8 in ASCII plist")
	}
	s := string(acc)
	if parsePlistInteger(s) {
		return asciiEvent{kind: asciiEvInteger, str: s}, nil
	}
	return asciiEvent{kind: asciiEvString, str: s}, nil
}

func (r *asciiReader) readLineComment() {
	for r.hasPeek && r.peek != '\n' {
		r.advance()
	}
}

func (r *asciiReader) readBlockComment() error {
	var last byte = ' '
	for {
		if last == '*' {
			c, ok := r.advance()
			if ok && c == '/' {
				return nil
			}
			if !ok {
				return fmt.Errorf("incomplete ASCII plist comment")
			}
			last = c
			continue
		}
		c, ok := r.advance()
		if !ok {
			return fmt.Errorf("incomplete ASCII plist comment")
		}
		last = c
	}
}

func (r *asciiReader) nextEvent() (asciiEvent, bool, error) {
	for {
		c, ok := r.advance()
		if !ok {
			return asciiEvent{}, false, nil
		}
		switch c {
		case '(':
			return asciiEvent{kind: asciiEvStartArray}, true, nil
		case '{':
			return asciiEvent{kind: asciiEvStartDict}, true, nil
		case ')', '}':
			return asciiEvent{kind: asciiEvEndCollection}, true, nil
		case '\'', '"':
			ev, err := r.readQuotedString(c)
			return ev, true, err
		case '/':
			if !r.hasPeek {
				return asciiEvent{}, false, fmt.Errorf("incomplete ASCII plist comment")
			}
			switch r.peek {
			case '/':
				r.readLineComment()
			case '*':
				if err := r.readBlockComment(); err != nil {
					return asciiEvent{}, false, err
				}
			default:
				ev, err := r.readUnquotedString(r.peek)
				return ev, true, err
			}
		case ',', ';', '=', ' ', '\r', '\t', '\n':
			// Consumed without emitting an event.
		default:
			ev, err := r.readUnquotedString(c)
			return ev, true, err
		}
	}
}

// parseOpenStepPlistVersion mirrors plist 1.10.0 AsciiReader + Value::from_events (Builder).
func parseOpenStepPlistString(data []byte, targetKey string) (string, error) {
	r := asciiReader{src: data}
	type frame struct {
		isDict    bool
		expectVal bool
		lastKey   string
		isRoot    bool
	}
	var stack []frame
	sawRoot := false
	rootIsDict := false
	foundVersion := false
	versionIsStr := false
	var versionVal string

	recordScalar := func(isStr bool, str string) error {
		if len(stack) == 0 {
			if sawRoot {
				// Match plist 1.10.0 value.rs Builder::write_value: ExpectedEndOfEventStream.
				return fmt.Errorf("expected end of ASCII plist event stream")
			}
			sawRoot = true
			return nil
		}
		top := &stack[len(stack)-1]
		if !top.isDict {
			return nil
		}
		if !top.expectVal {
			if !isStr {
				return fmt.Errorf("expected dictionary key string in ASCII plist")
			}
			top.lastKey = str
			top.expectVal = true
			return nil
		}
		top.expectVal = false
		if top.isRoot && top.lastKey == targetKey {
			foundVersion = true
			versionIsStr = isStr
			versionVal = str
		}
		return nil
	}

	for {
		ev, ok, err := r.nextEvent()
		if err != nil {
			return "", err
		}
		if !ok {
			break
		}
		switch ev.kind {
		case asciiEvStartArray, asciiEvStartDict:
			isDict := ev.kind == asciiEvStartDict
			if len(stack) > maxPlistDepth {
				return "", fmt.Errorf("ASCII plist nesting exceeds maximum depth")
			}
			isRoot := false
			if len(stack) == 0 {
				if sawRoot {
					return "", fmt.Errorf("expected end of ASCII plist event stream")
				}
				sawRoot = true
				rootIsDict = isDict
				isRoot = true
			} else {
				top := &stack[len(stack)-1]
				if top.isDict {
					if !top.expectVal {
						return "", fmt.Errorf("expected dictionary key string in ASCII plist")
					}
					top.expectVal = false
					if top.isRoot && top.lastKey == targetKey {
						foundVersion = true
						versionIsStr = false
					}
				}
			}
			stack = append(stack, frame{isDict: isDict, isRoot: isRoot})
		case asciiEvEndCollection:
			if len(stack) == 0 {
				return "", fmt.Errorf("unexpected collection end in ASCII plist")
			}
			top := stack[len(stack)-1]
			if top.isDict && top.expectVal {
				return "", fmt.Errorf("expected dictionary value in ASCII plist")
			}
			stack = stack[:len(stack)-1]
		case asciiEvString:
			if err := recordScalar(true, ev.str); err != nil {
				return "", err
			}
		case asciiEvInteger:
			if err := recordScalar(false, ""); err != nil {
				return "", err
			}
		}
	}
	if !sawRoot || len(stack) != 0 {
		return "", fmt.Errorf("incomplete ASCII plist")
	}
	if !rootIsDict {
		return "", ErrNotDict
	}
	if !foundVersion {
		return "", ErrKeyNotFound
	}
	if !versionIsStr {
		return "", ErrNotString
	}
	return versionVal, nil
}
