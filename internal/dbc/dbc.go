// Package dbc parses Vector DBC files on a best-effort basis.
//
// Only the constructs needed to inventory messages and signals are
// interpreted. Unknown or malformed lines are skipped and reported as
// warnings, so one bad line never prevents the rest of a manufacturer file
// from loading.
package dbc

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxWarnings = 500

// Database is the parsed inventory of a DBC file.
type Database struct {
	Version  string    `json:"version"`
	Encoding string    `json:"encoding"`
	Nodes    []string  `json:"nodes"`
	Messages []Message `json:"messages"`
	Warnings []Warning `json:"warnings"`
	Stats    Stats     `json:"stats"`

	seenIDs   map[uint32]string
	seenNames map[string]seenName
}

type seenName struct {
	line int
	id   uint32
}

// Message is a BO_ entry.
type Message struct {
	RawID       uint32   `json:"rawId"`
	ID          uint32   `json:"id"`
	Extended    bool     `json:"extended"`
	Name        string   `json:"name"`
	DLC         int      `json:"dlc"`
	Transmitter string   `json:"transmitter"`
	Line        int      `json:"line"`
	Signals     []Signal `json:"signals"`
}

// Signal is an SG_ entry.
type Signal struct {
	Name      string   `json:"name"`
	StartBit  int      `json:"startBit"`
	Length    int      `json:"length"`
	ByteOrder string   `json:"byteOrder"` // "intel" (little endian) or "motorola" (big endian)
	Signed    bool     `json:"signed"`
	Factor    float64  `json:"factor"`
	Offset    float64  `json:"offset"`
	Min       float64  `json:"min"`
	Max       float64  `json:"max"`
	HasRange  bool     `json:"hasRange"`
	Unit      string   `json:"unit"`
	Receivers []string `json:"receivers"`
	Multiplex string   `json:"multiplex,omitempty"`
	Complete  bool     `json:"complete"`
	Line      int      `json:"line"`
	Raw       string   `json:"raw,omitempty"`

	// Values is the VAL_ enumeration for this signal, or a matching named
	// VAL_TABLE_, when the file has one. It is also the reason most empty
	// units are empty: the signal is a state or bitfield, not a measurement.
	Values []SignalValue `json:"values,omitempty"`

	// SuggestedUnit is inferred from the signal name using the embedded
	// units.dat catalog. It is never written back to Unit or Raw; the UI only
	// offers it as a hint because the file itself has no unit.
	SuggestedUnit         string `json:"suggestedUnit,omitempty"`
	SuggestedUnitQuantity string `json:"suggestedUnitQuantity,omitempty"`
}

// SignalValue is one entry of a VAL_ table.
type SignalValue struct {
	Value int64  `json:"value"`
	Text  string `json:"text"`
}

// Warning describes a line that could not be fully interpreted.
type Warning struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
	Raw     string `json:"raw,omitempty"`
}

// Stats summarises a parse.
type Stats struct {
	Lines    int `json:"lines"`
	Messages int `json:"messages"`
	Signals  int `json:"signals"`
	Warnings int `json:"warnings"`
}

var (
	bitLayoutRe = regexp.MustCompile(`^\s*(\d+)\s*\|\s*(\d+)\s*@\s*([01])\s*([+-])`)
)

// Parse reads a DBC file. It never fails: anything it cannot understand is
// recorded in Database.Warnings and the rest is still returned.
func Parse(data []byte) *Database {
	db := &Database{
		Nodes:     []string{},
		Messages:  []Message{},
		Warnings:  []Warning{},
		seenIDs:   make(map[uint32]string),
		seenNames: make(map[string]seenName),
	}
	text := decode(data, db)
	lines := strings.Split(text, "\n")
	db.Stats.Lines = len(lines)

	var pendingValues []pendingValue
	var pendingTables []pendingTable
	inComment := false
	for i, raw := range lines {
		lineNo := i + 1
		trimmed := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if trimmed == "" {
			continue
		}

		// Multi-line CM_ comments can contain anything, including text that
		// looks like a message definition. Skip the whole block.
		if inComment {
			if strings.Contains(trimmed, ";") {
				inComment = false
			}
			continue
		}
		if strings.HasPrefix(trimmed, "//") {
			continue
		}

		fields := strings.Fields(trimmed)
		switch fields[0] {
		case "VERSION":
			db.Version = unquote(strings.TrimSpace(trimmed[len("VERSION"):]))
		case "BU_:":
			db.Nodes = append(db.Nodes, strings.Fields(trimmed[len("BU_:"):])...)
		case "BU_":
			rest := strings.TrimPrefix(strings.TrimSpace(trimmed[len("BU_"):]), ":")
			db.Nodes = append(db.Nodes, strings.Fields(rest)...)
		case "BO_":
			parseMessage(db, trimmed, lineNo)
		case "SG_":
			parseSignal(db, trimmed, lineNo)
		case "VAL_":
			// A bare "VAL_" is the keyword listing inside the NS_ block.
			if strings.TrimSpace(trimmed[len("VAL_"):]) == "" {
				continue
			}
			if pv, ok := parseValueLine(trimmed, lineNo); ok {
				pendingValues = append(pendingValues, pv)
			} else {
				db.warnf(lineNo, trimmed, "could not parse the VAL_ value table")
			}
		case "VAL_TABLE_":
			// A bare "VAL_TABLE_" is the keyword listing inside the NS_ block.
			if strings.TrimSpace(trimmed[len("VAL_TABLE_"):]) == "" {
				continue
			}
			if pt, ok := parseValueTableLine(trimmed, lineNo); ok {
				pendingTables = append(pendingTables, pt)
			} else {
				db.warnf(lineNo, trimmed, "could not parse the VAL_TABLE_ value table")
			}
		case "CM_":
			rest := strings.TrimSpace(trimmed[len("CM_"):])
			// A bare "CM_" is the keyword listing inside the NS_ block, not
			// a comment. Real comments always have content after "CM_".
			if rest == "" {
				continue
			}
			if !strings.Contains(rest, ";") {
				inComment = true
			}
		}
	}

	db.Stats.Messages = len(db.Messages)
	for i := range db.Messages {
		db.Stats.Signals += len(db.Messages[i].Signals)
	}
	db.resolveValues(pendingValues)
	db.resolveValueTables(pendingTables)
	db.assignSuggestedUnits()
	db.Stats.Warnings = len(db.Warnings)
	return db
}

func parseMessage(db *Database, line string, lineNo int) {
	rest := strings.TrimSpace(line[len("BO_"):])
	colon := strings.IndexByte(rest, ':')
	if colon < 0 {
		db.warnf(lineNo, line, "message line has no ':' separator")
		return
	}

	left := strings.Fields(rest[:colon])
	if len(left) < 2 {
		db.warnf(lineNo, line, "message line is missing an ID or name")
		return
	}

	rawID, err := parseID(left[0])
	if err != nil {
		db.warnf(lineNo, line, "invalid message ID %q", left[0])
		return
	}
	name := strings.Join(left[1:], " ")

	m := Message{
		RawID:   uint32(rawID),
		ID:      uint32(rawID) & 0x1FFFFFFF,
		Name:    name,
		Line:    lineNo,
		Signals: []Signal{},
	}
	// Extended frames either carry the flag bit or simply cannot fit in 11 bits.
	m.Extended = rawID&0x80000000 != 0 || m.ID > 0x7FF

	right := strings.Fields(rest[colon+1:])
	if len(right) > 0 {
		dlc, err := strconv.Atoi(right[0])
		switch {
		case err != nil:
			db.warnf(lineNo, line, "invalid DLC %q (using 0)", right[0])
		case dlc < 0:
			db.warnf(lineNo, line, "negative DLC %d (using 0)", dlc)
		default:
			// DBC files legitimately use values beyond CAN FD's 64, e.g.
			// 100 to mark ISO-TP traffic, so do not treat that as an error.
			m.DLC = dlc
		}
	} else {
		db.warnf(lineNo, line, "message line has no DLC")
	}
	if len(right) > 1 {
		m.Transmitter = right[1]
	}

	if prev, ok := db.seenIDs[m.RawID]; ok {
		if prev != name {
			db.warnf(lineNo, line, "duplicate message ID 0x%X (already used by %q)", m.ID, prev)
		}
	} else {
		db.seenIDs[m.RawID] = name
	}
	if prev, ok := db.seenNames[name]; ok {
		// The same name on a different ID is normal in CANopen and in files
		// stitched together from several nodes; only a same-ID repeat is a
		// real duplicate.
		if prev.id == m.RawID {
			db.warnf(lineNo, line, "duplicate message name %q on the same ID (first seen on line %d)", name, prev.line)
		}
	} else {
		db.seenNames[name] = seenName{line: lineNo, id: m.RawID}
	}

	db.Messages = append(db.Messages, m)
}

func parseSignal(db *Database, line string, lineNo int) {
	if len(db.Messages) == 0 {
		db.warnf(lineNo, line, "signal appears before the first message; ignored")
		return
	}

	rest := strings.TrimSpace(line[len("SG_"):])
	colon := strings.IndexByte(rest, ':')
	if colon < 0 {
		db.warnf(lineNo, line, "signal line has no ':' separator")
		return
	}

	left := strings.Fields(rest[:colon])
	if len(left) == 0 {
		db.warnf(lineNo, line, "signal line has no name")
		return
	}

	sig := Signal{Name: left[0], Factor: 1, Line: lineNo, Raw: strings.TrimSpace(line)}
	if len(left) > 1 {
		sig.Multiplex = left[1]
	}
	if !parseSignalDetails(&sig, rest[colon+1:]) {
		db.warnf(lineNo, line, "could not parse the bit layout for signal %q", sig.Name)
	}

	msg := &db.Messages[len(db.Messages)-1]
	msg.Signals = append(msg.Signals, sig)
}

func parseSignalDetails(sig *Signal, s string) bool {
	m := bitLayoutRe.FindStringSubmatch(s)
	if m == nil {
		return false
	}

	sig.StartBit, _ = strconv.Atoi(m[1])
	sig.Length, _ = strconv.Atoi(m[2])
	sig.ByteOrder = "motorola"
	if m[3] == "1" {
		sig.ByteOrder = "intel"
	}
	sig.Signed = m[4] == "-"
	sig.Complete = true

	rest := strings.TrimSpace(s[len(m[0]):])

	// (factor,offset)
	if open := strings.IndexByte(rest, '('); open >= 0 {
		if end := strings.IndexByte(rest[open:], ')'); end >= 0 {
			parts := strings.Split(rest[open+1:open+end], ",")
			if len(parts) > 0 {
				if v, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64); err == nil {
					sig.Factor = v
				}
			}
			if len(parts) > 1 {
				if v, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64); err == nil {
					sig.Offset = v
				}
			}
			rest = rest[open+end+1:]
		}
	}
	rest = strings.TrimSpace(rest)

	// [min|max]
	if open := strings.IndexByte(rest, '['); open >= 0 {
		if end := strings.IndexByte(rest[open:], ']'); end >= 0 {
			parts := strings.Split(rest[open+1:open+end], "|")
			if len(parts) == 2 {
				lo, errLo := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
				hi, errHi := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
				if errLo == nil && errHi == nil {
					sig.Min, sig.Max, sig.HasRange = lo, hi, true
				}
			}
			rest = rest[open+end+1:]
		}
	}
	rest = strings.TrimSpace(rest)

	// "unit"
	if strings.HasPrefix(rest, `"`) {
		if end := strings.IndexByte(rest[1:], '"'); end >= 0 {
			sig.Unit = strings.TrimSpace(rest[1 : 1+end])
			rest = rest[1+end+1:]
		}
	}
	rest = strings.TrimSpace(rest)

	// Receiver1,Receiver2
	if rest != "" {
		for _, r := range strings.Split(rest, ",") {
			if r = strings.TrimSpace(r); r != "" {
				sig.Receivers = append(sig.Receivers, r)
			}
		}
	}
	return true
}

// pendingValue is a VAL_ line discovered before its message/signal could be
// looked up. VAL_ lines normally come after the BO_/SG_ blocks, but resolving
// them at the end keeps the parser tolerant of files that reorder them.
type pendingValue struct {
	line   int
	raw    string
	msgID  uint64
	signal string
	values []SignalValue
}

func parseValueLine(line string, lineNo int) (pendingValue, bool) {
	rest := strings.TrimSpace(line[len("VAL_"):])
	rest = strings.TrimRight(rest, "; \t\r")
	fields := splitQuotedFields(rest)
	if len(fields) < 2 {
		return pendingValue{}, false
	}
	id, err := parseID(fields[0])
	if err != nil {
		return pendingValue{}, false
	}
	values, ok := parseValuePairs(fields, 2)
	if !ok {
		return pendingValue{}, false
	}
	return pendingValue{line: lineNo, raw: line, msgID: id, signal: fields[1], values: values}, true
}

// pendingTable is a VAL_TABLE_ definition. Some manufacturers (notably GM)
// name the table after the signal and omit the per-signal VAL_ line.
type pendingTable struct {
	line   int
	raw    string
	name   string
	values []SignalValue
}

func parseValueTableLine(line string, lineNo int) (pendingTable, bool) {
	rest := strings.TrimSpace(line[len("VAL_TABLE_"):])
	rest = strings.TrimRight(rest, "; \t\r")
	fields := splitQuotedFields(rest)
	if len(fields) < 1 {
		return pendingTable{}, false
	}
	values, ok := parseValuePairs(fields, 1)
	if !ok {
		return pendingTable{}, false
	}
	return pendingTable{line: lineNo, raw: line, name: fields[0], values: values}, true
}

func parseValuePairs(fields []string, start int) ([]SignalValue, bool) {
	values := make([]SignalValue, 0, (len(fields)-start)/2)
	for i := start; i < len(fields); {
		if i+1 >= len(fields) {
			return nil, false
		}
		value, err := strconv.ParseInt(fields[i], 10, 64)
		if err != nil {
			return nil, false
		}
		values = append(values, SignalValue{Value: value, Text: fields[i+1]})
		i += 2
	}
	return values, true
}

func (db *Database) resolveValues(pending []pendingValue) {
	for _, pv := range pending {
		msg := db.findMessage(pv.msgID)
		if msg == nil {
			db.warnf(pv.line, pv.raw, "VAL_ references unknown message ID 0x%X", pv.msgID)
			continue
		}
		found := false
		for i := range msg.Signals {
			if msg.Signals[i].Name == pv.signal {
				msg.Signals[i].Values = pv.values
				found = true
			}
		}
		if !found {
			// Some writers change the case between SG_ and VAL_
			// ("KickDownPressed" vs "KickdownPressed").
			for i := range msg.Signals {
				if strings.EqualFold(msg.Signals[i].Name, pv.signal) {
					msg.Signals[i].Values = pv.values
					found = true
				}
			}
		}
		if !found {
			db.warnf(pv.line, pv.raw, "VAL_ references unknown signal %q in message %q", pv.signal, msg.Name)
		}
	}
}

// resolveValueTables applies named VAL_TABLE_ definitions to signals that
// share the table's name. GM files in particular use this instead of VAL_.
func (db *Database) resolveValueTables(pending []pendingTable) {
	if len(pending) == 0 {
		return
	}
	tables := make(map[string][]SignalValue, len(pending))
	for _, pt := range pending {
		if pt.name == "" || len(pt.values) == 0 {
			continue
		}
		tables[strings.ToLower(pt.name)] = pt.values
	}
	if len(tables) == 0 {
		return
	}
	for mi := range db.Messages {
		for si := range db.Messages[mi].Signals {
			sig := &db.Messages[mi].Signals[si]
			if len(sig.Values) > 0 {
				continue
			}
			if values, ok := tables[strings.ToLower(sig.Name)]; ok {
				sig.Values = values
			}
		}
	}
}

func (db *Database) findMessage(rawID uint64) *Message {
	for i := range db.Messages {
		if uint64(db.Messages[i].RawID) == rawID {
			return &db.Messages[i]
		}
	}
	// Some writers put the masked 29-bit ID in VAL_ even though BO_ has the
	// extended-flag bit set.
	id := uint32(rawID) & 0x1FFFFFFF
	for i := range db.Messages {
		if db.Messages[i].ID == id {
			return &db.Messages[i]
		}
	}
	return nil
}

func (db *Database) assignSuggestedUnits() {
	for mi := range db.Messages {
		for si := range db.Messages[mi].Signals {
			sig := &db.Messages[mi].Signals[si]
			// An existing unit is authoritative, and an enum has no physical
			// unit to suggest.
			if sig.Unit != "" || len(sig.Values) > 0 {
				continue
			}
			// One-to-four-bit signals are status flags. A name like
			// "roadWheelAngleHealthDeg" means "degraded", not degrees.
			if sig.Length > 0 && sig.Length < 5 {
				continue
			}
			if unit, quantity := suggestUnit(sig.Name); unit != "" {
				sig.SuggestedUnit = unit
				sig.SuggestedUnitQuantity = quantity
			}
		}
	}
}

func parseID(s string) (uint64, error) {
	var (
		v   uint64
		err error
	)
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		v, err = strconv.ParseUint(s[2:], 16, 64)
	} else {
		v, err = strconv.ParseUint(s, 10, 64)
	}
	if err != nil {
		return 0, err
	}
	if v > 0xFFFFFFFF {
		return 0, fmt.Errorf("id %d is out of range", v)
	}
	return v, nil
}

func (db *Database) warnf(line int, raw, format string, args ...any) {
	if len(db.Warnings) > maxWarnings {
		return
	}
	if len(db.Warnings) == maxWarnings {
		db.Warnings = append(db.Warnings, Warning{
			Line:    line,
			Message: fmt.Sprintf("more than %d warnings; further warnings omitted", maxWarnings),
		})
		return
	}
	db.Warnings = append(db.Warnings, Warning{
		Line:    line,
		Message: fmt.Sprintf(format, args...),
		Raw:     snippet(raw),
	})
}

func snippet(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	const max = 220
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

func unquote(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

// DBC files are normally Windows-1252. Prefer UTF-8 when it is valid so that
// files containing UTF-8 comments keep their text, and fall back otherwise.
func decode(data []byte, db *Database) string {
	enc := "utf-8"
	if bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		data = data[3:]
		enc = "utf-8 (BOM)"
	}
	if utf8.Valid(data) {
		db.Encoding = enc
		return string(data)
	}
	db.Encoding = "windows-1252"
	return decodeCP1252(data)
}

// cp1252High maps bytes 0x80-0x9F to their Windows-1252 runes. Undefined
// slots become the replacement character.
var cp1252High = [32]rune{
	'\u20AC', '\uFFFD', '\u201A', '\u0192', '\u201E', '\u2026', '\u2020', '\u2021',
	'\u02C6', '\u2030', '\u0160', '\u2039', '\u0152', '\uFFFD', '\u017D', '\uFFFD',
	'\uFFFD', '\u2018', '\u2019', '\u201C', '\u201D', '\u2022', '\u2013', '\u2014',
	'\u02DC', '\u2122', '\u0161', '\u203A', '\u0153', '\uFFFD', '\u017E', '\u0178',
}

func decodeCP1252(data []byte) string {
	var b strings.Builder
	b.Grow(len(data))
	for _, c := range data {
		switch {
		case c < 0x80:
			b.WriteByte(c)
		case c < 0xA0:
			b.WriteRune(cp1252High[c-0x80])
		default:
			b.WriteRune(rune(c))
		}
	}
	return b.String()
}
