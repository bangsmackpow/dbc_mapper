package dbc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestParseRealFixtures runs the parser over a directory of real DBC files.
// It is opt-in so the repository does not need to ship vendor fixtures:
//
//	DBC_FIXTURES=/path/to/dbc/files go test ./internal/dbc -run TestParseRealFixtures -v
func TestParseRealFixtures(t *testing.T) {
	dir := os.Getenv("DBC_FIXTURES")
	if dir == "" {
		t.Skip("DBC_FIXTURES not set")
	}

	var files []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.EqualFold(filepath.Ext(path), ".dbc") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("no .dbc files under %s", dir)
	}

	for _, file := range files {
		file := file
		t.Run(filepath.Base(file), func(t *testing.T) {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			db := Parse(data)
			t.Logf("%s: %d messages, %d signals, %d warnings, encoding=%s, version=%q",
				filepath.Base(file), len(db.Messages), db.Stats.Signals, len(db.Warnings), db.Encoding, db.Version)
			for _, w := range db.Warnings {
				t.Logf("  line %d: %s | %s", w.Line, w.Message, w.Raw)
			}
			bo, sg := countDefinitionLines(data)
			if bo > 0 && len(db.Messages) == 0 {
				t.Errorf("no messages parsed, but found %d BO_ lines", bo)
			}
			if db.Stats.Messages != bo {
				t.Errorf("parsed %d messages, but found %d BO_ lines outside comments", db.Stats.Messages, bo)
			}
			if db.Stats.Signals != sg {
				t.Errorf("parsed %d signals, but found %d SG_ lines outside comments", db.Stats.Signals, sg)
			}
			for _, m := range db.Messages {
				if m.Name == "" {
					t.Errorf("message with empty name on line %d", m.Line)
				}
			}
		})
	}
}

// countDefinitionLines counts BO_/SG_ lines the way the parser does, skipping
// multi-line CM_ comment blocks. A mismatch means a line was dropped.
func countDefinitionLines(data []byte) (bo, sg int) {
	inComment := false
	for _, raw := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if trimmed == "" {
			continue
		}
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
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "BO_":
			bo++
		case "SG_":
			sg++
		case "CM_":
			rest := strings.TrimSpace(trimmed[len("CM_"):])
			if rest != "" && !strings.Contains(rest, ";") {
				inComment = true
			}
		}
	}
	return bo, sg
}
