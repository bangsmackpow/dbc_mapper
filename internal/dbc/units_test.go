package dbc

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The embedded catalog is a copy of testdata/units.dat. Keep them in sync.
func TestEmbeddedUnitsMatchesTestdata(t *testing.T) {
	want, err := os.ReadFile(filepath.Join("..", "..", "testdata", "units.dat"))
	if err != nil {
		t.Skipf("testdata/units.dat not available: %v", err)
	}
	if !bytes.Equal(unitCatalogData, want) {
		t.Error("internal/dbc/units.dat is out of sync with testdata/units.dat")
	}
}

func TestUnitCatalogResolution(t *testing.T) {
	catalog := unitCatalog()

	degc := catalog["degc"]
	if degc.ambiguous || degc.def.Keyword != "DEG_C" || degc.def.Quantity != "Temperature" {
		t.Errorf("degc = %+v", degc)
	}

	if c := catalog["ms"]; !c.ambiguous {
		t.Errorf("ms should be ambiguous (milliseconds vs metres per second): %+v", c)
	}

	if c := catalog["kph"]; c.ambiguous || c.def.Keyword != "KM/HR" {
		t.Errorf("manual kph alias = %+v", c)
	}
}
