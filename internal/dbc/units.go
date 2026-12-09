package dbc

import (
	_ "embed"
	"strconv"
	"strings"
	"sync"
)

// units.dat is a copy of testdata/units.dat, the PAM unit keyword catalog.
// It is embedded so the binary stays self-contained. The file lists unit
// symbols (DEG_C, KM, RPM, ...) with a quantity class and aliases; it does
// not map signal names to units, so it is only used to recognise a unit that
// a signal name already carries.
//
//go:embed units.dat
var unitCatalogData []byte

type unitDef struct {
	Keyword  string // canonical symbol from units.dat, e.g. "DEG_C"
	Quantity string // quantity class, e.g. "Temperature"
	Flag     int    // 1 = preferred spelling, 2 = alias
}

type unitChoice struct {
	def       unitDef
	ambiguous bool
}

var (
	unitCatalogOnce sync.Once
	unitCatalogMap  map[string]unitChoice
)

// manualUnits covers common spellings that units.dat does not list, plus
// plurals that appear in hand-written DBC files.
var manualUnits = map[string]unitDef{
	"kph":          {Keyword: "KM/HR", Quantity: "Speed,Velocity", Flag: 1},
	"kmh":          {Keyword: "KM/HR", Quantity: "Speed,Velocity", Flag: 1},
	"percent":      {Keyword: "%", Quantity: "Miscellaneous", Flag: 1},
	"pct":          {Keyword: "%", Quantity: "Miscellaneous", Flag: 1},
	"volts":        {Keyword: "V", Quantity: "VOLTAGE (also ELECTRIC POTENTIAL DIFFERENCE)", Flag: 1},
	"amps":         {Keyword: "A", Quantity: "Current", Flag: 1},
	"seconds":      {Keyword: "SEC", Quantity: "Time", Flag: 2},
	"secs":         {Keyword: "SEC", Quantity: "Time", Flag: 2},
	"minutes":      {Keyword: "MIN", Quantity: "Time", Flag: 2},
	"hours":        {Keyword: "HR", Quantity: "Time", Flag: 2},
	"hrs":          {Keyword: "HR", Quantity: "Time", Flag: 2},
	"watts":        {Keyword: "W", Quantity: "Power", Flag: 1},
	"joules":       {Keyword: "J", Quantity: "Energy", Flag: 1},
	"newtons":      {Keyword: "N", Quantity: "Force", Flag: 1},
	"pascals":      {Keyword: "PA", Quantity: "Pressure", Flag: 1},
	"liters":       {Keyword: "L", Quantity: "Volume", Flag: 1},
	"litres":       {Keyword: "L", Quantity: "Volume", Flag: 1},
	"meters":       {Keyword: "M", Quantity: "Length", Flag: 1},
	"metres":       {Keyword: "M", Quantity: "Length", Flag: 1},
	"feet":         {Keyword: "FT", Quantity: "Length", Flag: 1},
	"inches":       {Keyword: "IN", Quantity: "Length", Flag: 1},
	"miles":        {Keyword: "MI", Quantity: "Length", Flag: 1},
	"grams":        {Keyword: "G", Quantity: "Mass", Flag: 1},
	"kilograms":    {Keyword: "KG", Quantity: "Mass", Flag: 1},
	"hertz":        {Keyword: "HZ", Quantity: "Frequency", Flag: 1},
	"celsius":      {Keyword: "DEG_C", Quantity: "Temperature", Flag: 1},
	"fahrenheit":   {Keyword: "DEG_F", Quantity: "Temperature", Flag: 1},
	"kelvin":       {Keyword: "DEG_K", Quantity: "Temperature", Flag: 2},
	"count":        {Keyword: "COUNTS", Quantity: "Miscellaneous", Flag: 2},
	"lbs":          {Keyword: "LB", Quantity: "Mass", Flag: 1},
	"milliamp":     {Keyword: "MA", Quantity: "Current", Flag: 1},
	"milliamps":    {Keyword: "MA", Quantity: "Current", Flag: 1},
	"milliampere":  {Keyword: "MA", Quantity: "Current", Flag: 1},
	"milliamperes": {Keyword: "MA", Quantity: "Current", Flag: 1},
}

// ambiguousUnitSuffixes are real unit symbols that are also common trailing
// words in signal names, or that describe a data type rather than a physical
// unit. "DigitalIn" is not inches, "SpeedMin" is not minutes, a serial
// "Number" is not a numeric unit, and "DTC" is a diagnostic trouble code.
var ambiguousUnitSuffixes = map[string]bool{
	"in":          true,
	"min":         true,
	"number":      true,
	"character":   true,
	"dtc":         true,
	"binary":      true,
	"decimal":     true,
	"hexadecimal": true,
	"integer":     true,

	// Common signal-name words and vendor acronyms that happen to match a
	// unit symbol. A wrong unit is worse than no unit.
	"rev":  true, // revision, not revolutions
	"raw":  true, // raw/unscaled value
	"hr":   true, // German hinten rechts, or a node suffix
	"cs":   true, // checksum
	"cc":   true, // cruise/climate control, communication controller
	"gr":   true, // gear
	"pas":  true, // power-assisted steering, not pascal-seconds
	"mi":   true, // Mitte/middle, or a node suffix
	"va":   true, // value
	"amp":  true, // amplifier/amplitude; "amps" still works
	"bar":  true, // UI bar, not pressure
	"lh":   true, // left-hand, not litres/hour
	"ps":   true, // position, not picoseconds
	"ft":   true, // fault/front, not feet
	"gs":   true, // gear shift, not grams/second
	"cal":  true, // calibration, not calories
	"ton":  true, // tone, not tons
	"day":  true, // calendar/date fields
	"week": true, // GPS/calendar week number
	"mass": true, // %_MASS is a mass ratio, not a mass unit
	"cp":   true, // charge port/control panel, not centipoise
	"lb":   true, // low beam/left back, not pounds (use "lbs")
	"ma":   true, // master/message suffix, not milliamps (use "milliamps")
	"us":   true, // "fuel used", not microseconds (use "usec")
}

// camelCaseUnsafeUnits are short symbols that are valid units when they are a
// separate chunk ("Angle_rad", "Fuel_gal"), but are usually abbreviations when
// they are glued onto a CamelCase word ("AbsRad", "CnorGal", "...Degr").
var camelCaseUnsafeUnits = map[string]bool{
	"rad":  true,
	"gal":  true,
	"degr": true,
}

// twoLetterCamelCaseUnits are unambiguous two-letter symbols that may appear
// as a CamelCase suffix ("DistanceKm"). Ambiguous ones (ms, nm) are not here.
var twoLetterCamelCaseUnits = map[string]bool{
	"km": true,
	"kg": true,
	"mm": true,
	"ml": true,
	"kw": true,
	"mv": true,
	"kv": true,
	"ah": true,
	"oz": true,
}

func unitCatalog() map[string]unitChoice {
	unitCatalogOnce.Do(func() {
		unitCatalogMap = parseUnitCatalog(unitCatalogData)
	})
	return unitCatalogMap
}

func parseUnitCatalog(data []byte) map[string]unitChoice {
	out := make(map[string]unitChoice)
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "@") {
			continue
		}
		fields := splitQuotedFields(line)
		if len(fields) < 7 {
			continue
		}
		if _, err := strconv.Atoi(fields[1]); err != nil {
			continue
		}
		flag, err := strconv.Atoi(fields[6])
		if err != nil {
			continue
		}
		key := normalizeUnitKey(fields[0])
		if key == "" {
			continue
		}
		def := unitDef{
			Keyword:  strings.TrimSpace(fields[0]),
			Quantity: strings.TrimSpace(fields[5]),
			Flag:     flag,
		}
		addUnitChoice(out, key, def)
	}
	// Curated spellings win over anything the catalog inferred.
	for key, def := range manualUnits {
		out[key] = unitChoice{def: def}
	}
	return out
}

func addUnitChoice(out map[string]unitChoice, key string, def unitDef) {
	prev, ok := out[key]
	if !ok {
		out[key] = unitChoice{def: def}
		return
	}
	if prev.ambiguous {
		return
	}
	if prev.def.Quantity != def.Quantity {
		// The same spelling means two different things (e.g. "ms" is both
		// milliseconds and metres per second); do not guess.
		out[key] = unitChoice{ambiguous: true}
		return
	}
	if def.Flag < prev.def.Flag {
		out[key] = unitChoice{def: def}
	}
}

// normalizeUnitKey lowercases a unit symbol and drops punctuation so that
// "deg_c", "degC" and "DEG_C" share a key.
func normalizeUnitKey(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + ('a' - 'A'))
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		}
	}
	return b.String()
}

func camelTokens(s string) []string {
	runes := []rune(s)
	if len(runes) == 0 {
		return nil
	}
	var tokens []string
	start := 0
	for i := 1; i < len(runes); i++ {
		prev, cur := runes[i-1], runes[i]
		next := rune(0)
		if i+1 < len(runes) {
			next = runes[i+1]
		}
		split := false
		switch {
		case isLower(prev) || isDigit(prev):
			split = isUpper(cur)
		case isUpper(prev):
			// Keep acronyms together: "RPMValue" -> "RPM", "Value".
			split = isUpper(cur) && isLower(next)
		}
		if split {
			tokens = append(tokens, string(runes[start:i]))
			start = i
		}
	}
	return append(tokens, string(runes[start:]))
}

func isUpper(r rune) bool { return r >= 'A' && r <= 'Z' }
func isLower(r rune) bool { return r >= 'a' && r <= 'z' }
func isDigit(r rune) bool { return r >= '0' && r <= '9' }

// suggestUnit looks for a unit symbol at the end of a signal name. It only
// recognises units that units.dat knows, and only when they are a whole
// suffix token, so "EngineSpeedRpm" -> RPM but "EngineSpeed" -> nothing.
func suggestUnit(name string) (unit, quantity string) {
	if name == "" {
		return "", ""
	}
	catalog := unitCatalog()
	chunks := splitNameChunks(name)
	if len(chunks) == 0 {
		return "", ""
	}

	const maxJoin = 3
	try := func(candidate string, wholeChunk, joined bool) (string, string, bool) {
		key := normalizeUnitKey(candidate)
		if len(key) < 2 {
			return "", "", false
		}
		// "1/S" and friends look like a trailing index, not a unit.
		if key[0] >= '0' && key[0] <= '9' {
			return "", "", false
		}
		if len(key) == 2 {
			// A join of separate chunks ("g"+"s" in MassFlow_g_s) is strong
			// evidence of a real unit, so it overrides the word blacklist.
			if !joined {
				if ambiguousUnitSuffixes[key] {
					return "", "", false
				}
				// Two-letter units are too easy to hit inside a CamelCase
				// word ("FobNm" is a fob number, not newton-metres). Only
				// accept them as a whole chunk ("Torque_Nm") or from the
				// unambiguous whitelist ("DistanceKm").
				if !wholeChunk && !twoLetterCamelCaseUnits[key] {
					return "", "", false
				}
			}
		} else {
			if ambiguousUnitSuffixes[key] {
				return "", "", false
			}
			if camelCaseUnsafeUnits[key] && !wholeChunk && !joined {
				return "", "", false
			}
		}
		choice, ok := catalog[key]
		if !ok || choice.ambiguous {
			return "", "", false
		}
		return choice.def.Keyword, choice.def.Quantity, true
	}

	// Suffixes that span separators, e.g. "CoolantTemp_deg_C" -> "degc" or
	// "VehicleSpeed_km_h" -> "kmh".
	first := len(chunks) - maxJoin
	if first < 0 {
		first = 0
	}
	for i := first; i < len(chunks); i++ {
		// "..._10_Hz" is an update rate, not a measurement in hertz.
		if i > 0 && endsWithDigit(chunks[i-1]) {
			continue
		}
		if u, q, ok := try(strings.Join(chunks[i:], ""), i == len(chunks)-1, i < len(chunks)-1); ok {
			return u, q
		}
	}

	// CamelCase suffixes inside the last chunk, e.g. "CoolantTempDegC".
	tokens := camelTokens(chunks[len(chunks)-1])
	first = len(tokens) - maxJoin
	if first < 0 {
		first = 0
	}
	for i := first; i < len(tokens); i++ {
		if i > 0 && endsWithDigit(tokens[i-1]) {
			continue
		}
		if u, q, ok := try(strings.Join(tokens[i:], ""), false, false); ok {
			return u, q
		}
	}
	return "", ""
}

func endsWithDigit(s string) bool {
	return len(s) > 0 && s[len(s)-1] >= '0' && s[len(s)-1] <= '9'
}

func splitNameChunks(name string) []string {
	return strings.FieldsFunc(name, func(r rune) bool {
		return r == '_' || r == ' ' || r == '\t'
	})
}

// splitQuotedFields splits on whitespace, keeping quoted text together and
// removing the quotes. DBC strings escape quotes and backslashes with '\'.
func splitQuotedFields(s string) []string {
	var fields []string
	for i := 0; i < len(s); {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r') {
			i++
		}
		if i >= len(s) {
			break
		}
		if s[i] == '"' {
			i++
			var b strings.Builder
			for i < len(s) {
				c := s[i]
				if c == '\\' && i+1 < len(s) {
					switch s[i+1] {
					case '"', '\\':
						b.WriteByte(s[i+1])
						i += 2
						continue
					}
					b.WriteByte(c)
					i++
					continue
				}
				if c == '"' {
					i++
					break
				}
				b.WriteByte(c)
				i++
			}
			fields = append(fields, b.String())
			continue
		}
		start := i
		for i < len(s) && s[i] != ' ' && s[i] != '\t' && s[i] != '\r' {
			i++
		}
		fields = append(fields, s[start:i])
	}
	return fields
}
