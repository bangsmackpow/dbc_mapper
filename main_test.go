package main

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dbcmapper/internal/dbc"
)

func upload(t *testing.T, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/parse", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rr := httptest.NewRecorder()
	handleParse(rr, req)
	return rr
}

func TestUIURL(t *testing.T) {
	cases := []struct {
		addr string
		port int
		want string
	}{
		{"0.0.0.0:8080", 8080, "http://127.0.0.1:8080"},
		{":8080", 8080, "http://localhost:8080"},
		{"[::]:8080", 8080, "http://[::1]:8080"},
		{"127.0.0.1:9000", 9000, "http://127.0.0.1:9000"},
		{"192.168.1.5:8080", 8080, "http://192.168.1.5:8080"},
		{"[::1]:8080", 8080, "http://[::1]:8080"},
	}
	for _, c := range cases {
		if got := uiURL(c.addr, c.port); got != c.want {
			t.Errorf("uiURL(%q, %d) = %q, want %q", c.addr, c.port, got, c.want)
		}
	}
}

func TestRunningInstance(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}))
	if !runningInstance(srv.URL) {
		t.Error("running server not detected")
	}
	srv.Close()
	if runningInstance(srv.URL) {
		t.Error("closed server reported as running")
	}
}

func TestParseHandler(t *testing.T) {
	rr := upload(t, "test.dbc", []byte(`VERSION ""
BO_ 256 Engine: 8 ECM
 SG_ Speed : 0|16@1+ (0.25,0) [0|16383.75] "rpm" GW
`))

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}

	var resp struct {
		FileName string `json:"fileName"`
		Size     int    `json:"size"`
		*dbc.Database
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if resp.FileName != "test.dbc" || resp.Size == 0 {
		t.Errorf("unexpected file metadata: %q %d", resp.FileName, resp.Size)
	}
	if len(resp.Messages) != 1 || resp.Messages[0].Name != "Engine" {
		t.Fatalf("unexpected messages: %+v", resp.Messages)
	}
	if len(resp.Messages[0].Signals) != 1 || resp.Messages[0].Signals[0].Name != "Speed" {
		t.Fatalf("unexpected signals: %+v", resp.Messages[0].Signals)
	}
}

func TestParseHandlerErrors(t *testing.T) {
	t.Run("empty file", func(t *testing.T) {
		rr := upload(t, "empty.dbc", nil)
		if rr.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", rr.Code)
		}
	})

	t.Run("missing file field", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/parse", strings.NewReader(""))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rr := httptest.NewRecorder()
		handleParse(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", rr.Code)
		}
	})

	t.Run("garbage still parses", func(t *testing.T) {
		rr := upload(t, "garbage.dbc", []byte("not a dbc\nBO_ broken"))
		if rr.Code != http.StatusOK {
			t.Errorf("status = %d, want 200", rr.Code)
		}
	})
}
