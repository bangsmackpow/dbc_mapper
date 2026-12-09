package dbc

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseBasic(t *testing.T) {
	src := `VERSION "1.2"

NS_ :
	CM_
	BA_DEF_

BS_:

BU_: ECM TCM GW

BO_ 256 EngineData: 8 ECM
 SG_ EngineSpeed : 0|16@1+ (0.25,0) [0|16383.75] "rpm" TCM,GW
 SG_ EngineTemp : 16|8@1- (1,-40) [-40|215] "degC" GW

BO_ 512 TransmissionData: 8 TCM
 SG_ Gear : 0|4@1+ (1,0) [0|15] "" GW
`
	db := Parse([]byte(src))

	if db.Version != "1.2" {
		t.Errorf("version = %q, want 1.2", db.Version)
	}
	if db.Encoding != "utf-8" {
		t.Errorf("encoding = %q, want utf-8", db.Encoding)
	}
	if got, want := strings.Join(db.Nodes, ","), "ECM,TCM,GW"; got != want {
		t.Errorf("nodes = %q, want %q", got, want)
	}
	if len(db.Messages) != 2 {
		t.Fatalf("messages = %d, want 2", len(db.Messages))
	}

	m := db.Messages[0]
	if m.Name != "EngineData" || m.ID != 256 || m.DLC != 8 || m.Transmitter != "ECM" || m.Extended {
		t.Errorf("unexpected message: %+v", m)
	}
	if len(m.Signals) != 2 {
		t.Fatalf("signals = %d, want 2", len(m.Signals))
	}

	s := m.Signals[0]
	if s.Name != "EngineSpeed" || s.StartBit != 0 || s.Length != 16 {
		t.Errorf("unexpected signal: %+v", s)
	}
	if s.ByteOrder != "intel" || s.Signed {
		t.Errorf("byte order/sign = %q/%v, want intel/false", s.ByteOrder, s.Signed)
	}
	if s.Factor != 0.25 || s.Offset != 0 || !s.HasRange || s.Min != 0 || s.Max != 16383.75 {
		t.Errorf("unexpected scaling: %+v", s)
	}
	if s.Unit != "rpm" || strings.Join(s.Receivers, ",") != "TCM,GW" {
		t.Errorf("unexpected unit/receivers: %+v", s)
	}

	temp := m.Signals[1]
	if !temp.Signed || temp.Offset != -40 || temp.Unit != "degC" {
		t.Errorf("unexpected signed signal: %+v", temp)
	}

	gear := db.Messages[1].Signals[0]
	if gear.Unit != "" || strings.Join(gear.Receivers, ",") != "GW" {
		t.Errorf("unexpected empty-unit signal: %+v", gear)
	}

	if db.Stats.Messages != 2 || db.Stats.Signals != 3 || db.Stats.Warnings != 0 {
		t.Errorf("unexpected stats: %+v", db.Stats)
	}
}

func TestParseExtendedIDs(t *testing.T) {
	src := `BO_ 2364539904 EEC1: 8 ECM
 SG_ Speed : 24|16@1+ (0.125,0) [0|8031.875] "rpm" GW
BO_ 419361024 VSS: 8 ABS
 SG_ WheelSpeed : 0|8@1+ (1,0) [0|255] "km/h" GW
BO_ 300 Standard: 8 ECM
`
	db := Parse([]byte(src))

	eec1 := db.Messages[0]
	if !eec1.Extended || eec1.ID != 0x0CF00400 {
		t.Errorf("EEC1 extended/id = %v/0x%X, want true/0xCF00400", eec1.Extended, eec1.ID)
	}
	vss := db.Messages[1]
	if !vss.Extended || vss.ID != 0x18FEF100 {
		t.Errorf("VSS extended/id = %v/0x%X, want true/0x18FEF100", vss.Extended, vss.ID)
	}
	if db.Messages[2].Extended {
		t.Errorf("standard message marked extended")
	}
}

func TestParseMotorolaAndMultiplex(t *testing.T) {
	src := `BO_ 768 Body: 8 BCM
 SG_ Mux M : 0|8@1+ (1,0) [0|255] "" GW
 SG_ BigEndian m0 : 8|16@0+ (1,0) [0|65535] "" GW
 SG_ SignedMux m1 : 8|8@0- (1,-40) [-40|215] "degC" GW
`
	db := Parse([]byte(src))
	sigs := db.Messages[0].Signals
	if len(sigs) != 3 {
		t.Fatalf("signals = %d, want 3", len(sigs))
	}
	if sigs[0].Multiplex != "M" {
		t.Errorf("mux = %q, want M", sigs[0].Multiplex)
	}
	if sigs[1].ByteOrder != "motorola" || sigs[1].Multiplex != "m0" {
		t.Errorf("unexpected mux signal: %+v", sigs[1])
	}
	if !sigs[2].Signed || sigs[2].Offset != -40 {
		t.Errorf("unexpected signed mux signal: %+v", sigs[2])
	}
}

func TestParseUnusualNamesAndCANFD(t *testing.T) {
	src := `BO_ 300 Weird Name: 64 ECU
 SG_ Signal_Name : 0|8@1+ (1,0) [0|255] "degrees C" ECU
BO_ 301 EmptySignals: 8 ECU
`
	db := Parse([]byte(src))
	if len(db.Messages) != 2 {
		t.Fatalf("messages = %d, want 2", len(db.Messages))
	}
	if db.Messages[0].Name != "Weird Name" {
		t.Errorf("name = %q, want %q", db.Messages[0].Name, "Weird Name")
	}
	if db.Messages[0].DLC != 64 {
		t.Errorf("dlc = %d, want 64", db.Messages[0].DLC)
	}
	sig := db.Messages[0].Signals[0]
	if sig.Name != "Signal_Name" {
		t.Errorf("signal name = %q", sig.Name)
	}
	if sig.Unit != "degrees C" {
		t.Errorf("unit = %q, want %q", sig.Unit, "degrees C")
	}
}

func TestParseWarnings(t *testing.T) {
	src := `SG_ Orphan : 0|8@1+ (1,0) [0|255] "" GW
BO_ 100 MissingColon 8 ECU
BO_ 101 BadDLC: nope ECU
 SG_ NoLayout
BO_ 102 Good: 8 ECU
 SG_ Fine : 0|8@1+ (1,0) [0|255] "" ECU
BO_ 102 Duplicate: 8 ECU
`
	db := Parse([]byte(src))

	if len(db.Messages) != 3 {
		t.Fatalf("messages = %d, want 3: %+v", len(db.Messages), db.Messages)
	}
	if got := len(db.Messages[0].Signals); got != 0 {
		t.Errorf("malformed signal should be skipped, got %d signals", got)
	}
	if len(db.Messages[1].Signals) != 1 {
		t.Errorf("valid signal after malformed one was lost")
	}
	if db.Warnings == nil || len(db.Warnings) < 4 {
		t.Fatalf("warnings = %d, want at least 4: %+v", len(db.Warnings), db.Warnings)
	}
	if db.Stats.Warnings != len(db.Warnings) {
		t.Errorf("stats warnings = %d, len = %d", db.Stats.Warnings, len(db.Warnings))
	}

	foundDuplicate := false
	for _, w := range db.Warnings {
		if strings.Contains(w.Message, "duplicate message ID") {
			foundDuplicate = true
		}
	}
	if !foundDuplicate {
		t.Errorf("no duplicate ID warning: %+v", db.Warnings)
	}
}

func TestParseSkipsCommentBlocks(t *testing.T) {
	src := `CM_ BO_ 1 "Engine data.
BO_ 999 NotARealMessage: 8 X
End of comment";
BO_ 1 Real: 8 ECU
 SG_ One : 0|8@1+ (1,0) [0|255] "" ECU
CM_ SG_ 1 One "single line comment";
`
	db := Parse([]byte(src))

	if len(db.Messages) != 1 {
		t.Fatalf("messages = %d, want 1: %+v", len(db.Messages), db.Messages)
	}
	if db.Messages[0].Name != "Real" {
		t.Errorf("name = %q, want Real", db.Messages[0].Name)
	}
}

func TestParseWindows1252(t *testing.T) {
	src := []byte("VERSION \"M\xE4rklin\"\nBO_ 1 M: 8 ECU\n")
	db := Parse(src)
	if db.Encoding != "windows-1252" {
		t.Errorf("encoding = %q, want windows-1252", db.Encoding)
	}
	if db.Version != "Märklin" {
		t.Errorf("version = %q, want Märklin", db.Version)
	}
}

func TestParseUTF8BOM(t *testing.T) {
	src := append([]byte{0xEF, 0xBB, 0xBF}, []byte("BO_ 1 Test: 8 ECU\n")...)
	db := Parse(src)
	if db.Encoding != "utf-8 (BOM)" {
		t.Errorf("encoding = %q", db.Encoding)
	}
	if len(db.Messages) != 1 || db.Messages[0].Name != "Test" {
		t.Errorf("unexpected messages: %+v", db.Messages)
	}
}

func TestParseHexID(t *testing.T) {
	db := Parse([]byte("BO_ 0x18FEF100 VSS: 8 ABS\n"))
	if len(db.Messages) != 1 {
		t.Fatalf("messages = %d", len(db.Messages))
	}
	if db.Messages[0].ID != 0x18FEF100 || !db.Messages[0].Extended {
		t.Errorf("unexpected id: %+v", db.Messages[0])
	}
}

func TestParseStoresRawLineAndZeroRange(t *testing.T) {
	src := `BO_ 256 TSC1: 8 ECU
 SG_ TSC1_ICC_SpeedControlConditions : 2|2@1+ [0|0] "" ECU
 SG_ Normal : 8|8@1+ (1,-40) [-40|215] "degC" ECU
`
	db := Parse([]byte(src))
	if len(db.Messages) != 1 || len(db.Messages[0].Signals) != 2 {
		t.Fatalf("unexpected parse: %+v", db.Messages)
	}

	zero := db.Messages[0].Signals[0]
	if zero.Raw != `SG_ TSC1_ICC_SpeedControlConditions : 2|2@1+ [0|0] "" ECU` {
		t.Errorf("raw = %q", zero.Raw)
	}
	if !zero.HasRange || zero.Min != 0 || zero.Max != 0 {
		t.Errorf("zero range not captured: %+v", zero)
	}
	if zero.Factor != 1 {
		t.Errorf("factor = %v, want default 1 when the scale section is omitted", zero.Factor)
	}

	normal := db.Messages[0].Signals[1]
	if normal.Raw != `SG_ Normal : 8|8@1+ (1,-40) [-40|215] "degC" ECU` {
		t.Errorf("raw = %q", normal.Raw)
	}
	if !normal.HasRange || normal.Min != -40 || normal.Max != 215 {
		t.Errorf("range = %+v", normal)
	}
}

func TestParseValueTable(t *testing.T) {
	src := `BO_ 256 EngineData: 8 ECM
 SG_ EngineState : 0|3@1+ (1,0) [0|7] "" GW
 SG_ Speed : 8|16@1+ (0.25,0) [0|16383.75] "rpm" GW
VAL_ 256 EngineState 0 "Off" 1 "Running" -1 "Fault \"A\"" ;
VAL_ 256 Speed 0 "Zero";
`
	db := Parse([]byte(src))
	if len(db.Messages) != 1 || len(db.Messages[0].Signals) != 2 {
		t.Fatalf("unexpected parse: %+v", db.Messages)
	}

	state := db.Messages[0].Signals[0]
	if len(state.Values) != 3 {
		t.Fatalf("values = %+v, want 3 entries", state.Values)
	}
	if state.Values[0].Value != 0 || state.Values[0].Text != "Off" {
		t.Errorf("first value = %+v", state.Values[0])
	}
	if state.Values[2].Value != -1 || state.Values[2].Text != `Fault "A"` {
		t.Errorf("escaped value = %+v", state.Values[2])
	}
	if state.SuggestedUnit != "" {
		t.Errorf("enum signal got a suggested unit %q", state.SuggestedUnit)
	}

	speed := db.Messages[0].Signals[1]
	if len(speed.Values) != 1 || speed.Values[0].Text != "Zero" {
		t.Errorf("values on signal with a unit = %+v", speed.Values)
	}
	if speed.SuggestedUnit != "" {
		t.Errorf("signal with an existing unit got suggestion %q", speed.SuggestedUnit)
	}
	if db.Stats.Warnings != 0 {
		t.Errorf("warnings = %+v", db.Warnings)
	}
}

func TestParseValueTableCaseInsensitive(t *testing.T) {
	src := `BO_ 170 THRTL: 8 ECU
 SG_ KickDownPressed : 0|1@1+ (1,0) [0|1] "" ECU
VAL_ 170 KickdownPressed 1 "Pressed" 0 "Released";
`
	db := Parse([]byte(src))
	if len(db.Warnings) != 0 {
		t.Fatalf("warnings = %+v", db.Warnings)
	}
	sig := db.Messages[0].Signals[0]
	if len(sig.Values) != 2 || sig.Values[0].Text != "Pressed" {
		t.Errorf("values = %+v", sig.Values)
	}
}

func TestDuplicateMessageNameDifferentIDs(t *testing.T) {
	src := `BO_ 769 Parameter: 8 PLC
BO_ 385 Parameter: 8 Valve
`
	db := Parse([]byte(src))
	if len(db.Warnings) != 0 {
		t.Errorf("different-ID names should not warn: %+v", db.Warnings)
	}

	src = `BO_ 769 Parameter: 8 PLC
BO_ 769 Parameter: 8 Valve
`
	db = Parse([]byte(src))
	found := false
	for _, w := range db.Warnings {
		if strings.Contains(w.Message, "duplicate message name") {
			found = true
		}
	}
	if !found {
		t.Errorf("same-ID name should warn: %+v", db.Warnings)
	}
}

func TestParseNamedValueTable(t *testing.T) {
	src := `BO_ 1 Real: 8 ECU
 SG_ Mode : 0|8@1+ (1,0) [0|255] "" ECU
 SG_ Other : 8|8@1+ (1,0) [0|255] "" ECU
VAL_TABLE_ MODE 0 "Off" 1 "On" ;
VAL_TABLE_ Other 0 "Z" ;
VAL_TABLE_ Unused 0 "x" ;
VAL_ 1 Other 0 "A" ;
`
	db := Parse([]byte(src))
	if len(db.Warnings) != 0 {
		t.Fatalf("warnings = %+v", db.Warnings)
	}
	mode := db.Messages[0].Signals[0]
	if len(mode.Values) != 2 || mode.Values[1].Text != "On" {
		t.Errorf("Mode values = %+v", mode.Values)
	}
	other := db.Messages[0].Signals[1]
	if len(other.Values) != 1 || other.Values[0].Text != "A" {
		t.Errorf("VAL_ should win over VAL_TABLE_: %+v", other.Values)
	}
}

func TestParseValueTableWarnings(t *testing.T) {
	src := `BO_ 1 Real: 8 ECU
 SG_ Sig : 0|8@1+ (1,0) [0|255] "" ECU
VAL_ 2 Sig 0 "x";
VAL_ 1 Missing 0 "x";
VAL_ 1 Sig nope "x";
`
	db := Parse([]byte(src))
	if got := len(db.Warnings); got != 3 {
		t.Fatalf("warnings = %d, want 3: %+v", got, db.Warnings)
	}
}

func TestSuggestUnit(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"EngineSpeedRpm", "RPM"},
		{"EngineSpeedRPM", "RPM"},
		{"CoolantTempDegC", "DEG_C"},
		{"CoolantTemp_deg_C", "DEG_C"},
		{"Pressure_kPa", "KPA"},
		{"VehicleSpeed_kmh", "KM/HR"},
		{"VehicleSpeedKph", "KM/HR"},
		{"DistanceKm", "KM"},
		{"EngineSpeedKm", "KM"},
		{"Flow_l_min", "L/MIN"},
		{"FuelRate_l_h", "L/H"},
		{"MassFlow_g_s", "G/S"},
		{"BatteryVoltageVolts", "V"},
		{"Torque_Nm", "N-M"},
		{"AreaCm2", "CM2"},

		// No unit in the name, or a word that merely looks like a unit.
		{"EngineSpeed", ""},
		{"AmbientTemp", ""},
		{"Gear", ""},
		{"DigitalIn", ""},
		{"SpeedMin", ""},
		{"TempC", ""},
		{"Temp_F", ""},
		{"BatteryVoltage_V", ""},
		{"Speed_m_s", ""},
		{"Time_ms", ""},
		{"J2012DTC", ""},
		{"SerialNumber", ""},
		{"TextDisplayCharacter", ""},
		{"TSC1_ICC_SpeedControlConditions", ""},

		// Common signal-name words that are also unit symbols.
		{"FwdVsnObjTypTr12Rev", ""},
		{"LONG_ACCEL_RAW", ""},
		{"ESP_Eingr_HR", ""},
		{"BrkTotTqRqArb_No_Cs", ""},
		{"SWI_CC", ""},
		{"CF_Tcu_TarGr", ""},
		{"TCS_PAS", ""},
		{"SWA_Kolonne_mi", ""},
		{"AutHgBmAsSnCsCrStVa", ""},
		{"Destination_AMP", ""},
		{"slider_rain_bar", ""},
		{"CF_Gway_TurnSigLh", ""},
		{"DATC_FrontBlwDisp_Ps", ""},
		{"TSG_FT", ""},
		{"SWI_GS", ""},
		{"CF_Ods_EolCal", ""},
		{"RKS_Ton", ""},
		{"HU_date_day", ""},
		{"GPS_Week", ""},
		{"Lenkhilfe_Spannung_Ks_nach_Mass", ""},
		{"FobNm", ""},
		{"S_Status_ADR_1__S_", ""},
		{"Trip_PTO_Governor_Moving_Fuel_Us", ""},

		// Rate annotations, parameter/abbreviation suffixes.
		{"APP_sw302_AP_vehicleState10Hz", ""},
		{"Engine_Ignition_Controller_RawPa", ""},
		{"Engine_Torque_Limit_Request___Ma", ""},
		{"VCLEFT_a129_VDS_LB", ""},
		{"VCFRONT_a171_CP", ""},
		{"PM_a096_ITPMSConvergedGNSSAbsRad", ""},
		{"DAS_gnssMaxInstantaneousCnorGal", ""},
		{"UI_a114_drivingVisualizationDegr", ""},

		// The same symbols are accepted when they are a separate chunk.
		{"UI_lumbarAPressureHpa", "HPA"},
		{"Pressure_Pa", "PA"},
		{"Length_cm", "CM"},
		{"Frequency_Hz", "HZ"},
		{"Noise_dB", "DB"},
		{"Weight_lbs", "LB"},
		{"Fuel_gal", "GAL"},
		{"Angle_rad", "RAD"},
		{"Temp_DegR", "DEG_R"},
		{"Current_milliamps", "MA"},
	}
	for _, c := range cases {
		got, _ := suggestUnit(c.name)
		if got != c.want {
			t.Errorf("suggestUnit(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestSuggestedUnitSkipsSmallStatusSignals(t *testing.T) {
	src := `BO_ 1 Real: 8 ECU
 SG_ StatusRpm : 0|2@1+ (1,0) [0|3] "" ECU
 SG_ EngineSpeedRpm : 8|8@1+ (1,0) [0|255] "" ECU
`
	db := Parse([]byte(src))
	status := db.Messages[0].Signals[0]
	if status.SuggestedUnit != "" {
		t.Errorf("2-bit status signal got suggestion %q", status.SuggestedUnit)
	}
	speed := db.Messages[0].Signals[1]
	if speed.SuggestedUnit != "RPM" {
		t.Errorf("8-bit speed suggestion = %q, want RPM", speed.SuggestedUnit)
	}
}

func TestParseSuggestedUnitIsSeparateFromUnit(t *testing.T) {
	src := `BO_ 1 Real: 8 ECU
 SG_ CoolantTempDegC : 0|8@1+ (1,-40) [-40|215] "" ECU
 SG_ PlainTemp : 8|8@1+ (1,-40) [-40|215] "" ECU
`
	db := Parse([]byte(src))
	temp := db.Messages[0].Signals[0]
	if temp.Unit != "" {
		t.Errorf("unit was changed: %q", temp.Unit)
	}
	if temp.SuggestedUnit != "DEG_C" || temp.SuggestedUnitQuantity != "Temperature" {
		t.Errorf("suggestion = %q (%q)", temp.SuggestedUnit, temp.SuggestedUnitQuantity)
	}
	if db.Messages[0].Signals[1].SuggestedUnit != "" {
		t.Errorf("PlainTemp got a suggestion")
	}
}

func TestParseNSBlockDoesNotStartComment(t *testing.T) {
	// The NS_ keyword listing contains a bare "CM_", which must not be treated
	// as the start of a comment block.
	src := `NS_ :
	NS_DESC_
	CM_
	BA_DEF_
	BA_
	VAL_

BO_ 1 Real: 8 ECU
 SG_ Sig : 0|8@1+ (1,0) [0|255] "" ECU
`
	db := Parse([]byte(src))
	if len(db.Messages) != 1 {
		t.Fatalf("messages = %d, want 1: %+v", len(db.Messages), db.Messages)
	}
	if len(db.Messages[0].Signals) != 1 {
		t.Fatalf("signals = %d, want 1", len(db.Messages[0].Signals))
	}
}

func TestEmptyDatabaseJSONArrays(t *testing.T) {
	encoded, err := json.Marshal(Parse([]byte("VERSION \"\"\n")))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"nodes":[]`, `"messages":[]`, `"warnings":[]`} {
		if !strings.Contains(string(encoded), want) {
			t.Errorf("json %s missing %s", encoded, want)
		}
	}
}

func TestParseNeverPanicsOnGarbage(t *testing.T) {
	inputs := []string{
		"",
		"\x00\x01\x02",
		"BO_",
		"BO_ :",
		"SG_ :",
		"BO_ 1",
		"BO_ 1 :",
		strings.Repeat("BO_ 1 X: 8 Y\n", 3),
	}
	for _, in := range inputs {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("panic on %q: %v", in, r)
				}
			}()
			Parse([]byte(in))
		}()
	}
}
