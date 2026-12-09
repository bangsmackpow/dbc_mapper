package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"dbcmapper/internal/dbc"
)

//go:embed web/index.html
var indexHTML []byte

const maxUploadBytes = 32 << 20

var logFilePath string

func main() {
	addr := flag.String("addr", "0.0.0.0:8080", "address to listen on")
	openUI := flag.Bool("open", true, "open the UI in the default browser on startup")
	flag.Parse()

	setupLogging()
	log.Printf("DBC Mapper starting")

	_, portStr, err := net.SplitHostPort(*addr)
	if err != nil {
		fatal("invalid -addr %q: %v", *addr, err)
	}
	intendedPort, err := strconv.Atoi(portStr)
	if err != nil {
		fatal("invalid port in -addr %q", *addr)
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		// Double-clicking an already running copy should bring up the UI
		// instead of showing an "address in use" error.
		if intendedPort > 0 && runningInstance(uiURL(*addr, intendedPort)) {
			url := uiURL(*addr, intendedPort)
			log.Printf("DBC Mapper is already running at %s", url)
			if *openUI {
				if err := openURL(url); err != nil {
					log.Printf("could not open browser: %v", err)
				}
			}
			return
		}
		fatal("could not listen on %s: %v", *addr, err)
	}

	actualPort := intendedPort
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		actualPort = tcpAddr.Port
	}
	url := uiURL(*addr, actualPort)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", handleIndex)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /api/parse", handleParse)

	srv := &http.Server{
		Addr:              *addr,
		Handler:           logRequests(secure(mux)),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Printf("shutdown: %v", err)
		}
	}()

	printBanner(*addr, actualPort)
	if *openUI {
		log.Printf("opening %s", url)
		go func() {
			if err := openURL(url); err != nil {
				log.Printf("could not open browser: %v (open %s manually)", err, url)
			}
		}()
	}

	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fatal("server error: %v", err)
	}
	log.Printf("stopped")
}

func setupLogging() {
	dir, err := os.UserCacheDir()
	if err != nil {
		return
	}
	dir = filepath.Join(dir, "DBC Mapper")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	path := filepath.Join(dir, "dbc-mapper.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	logFilePath = path
	// File first: a GUI-subsystem Windows build may have no valid stderr.
	log.SetOutput(io.MultiWriter(f, os.Stderr))
}

func fatal(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	log.Printf("fatal: %s", msg)
	messageBox("DBC Mapper", msg)
	os.Exit(1)
}

// runningInstance reports whether this app is already answering on baseURL.
func runningInstance(baseURL string) bool {
	client := &http.Client{Timeout: 700 * time.Millisecond}
	resp, err := client.Get(baseURL + "/api/health")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var payload struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return false
	}
	return payload.Status == "ok"
}

// uiURL picks an address the local browser can actually reach.
func uiURL(addr string, port int) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		host = "localhost"
	} else if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		// The default 0.0.0.0 bind is IPv4-only; using localhost can make the
		// browser try ::1 first on some systems.
		if ip.To4() != nil {
			host = "127.0.0.1"
		} else {
			host = "::1"
		}
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port))
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(indexHTML)
}

type parseResponse struct {
	FileName string `json:"fileName"`
	Size     int    `json:"size"`
	*dbc.Database
}

func handleParse(w http.ResponseWriter, r *http.Request) {
	// Stream the multipart body straight into memory. ParseMultipartForm would
	// spool large parts to temporary files, which this tool promises not to do.
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "expected a multipart/form-data upload")
		return
	}

	var (
		data     []byte
		filename string
		found    bool
	)
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			handleBodyError(w, err)
			return
		}
		if part.FormName() != "file" || found {
			_ = part.Close()
			continue
		}
		filename = part.FileName()
		data, err = io.ReadAll(io.LimitReader(part, maxUploadBytes+1))
		_ = part.Close()
		if err != nil {
			handleBodyError(w, err)
			return
		}
		found = true
		break // one file per request; no need to consume the rest
	}

	if !found {
		writeError(w, http.StatusBadRequest, "missing 'file' form field")
		return
	}
	if len(data) == 0 {
		writeError(w, http.StatusBadRequest, "file is empty")
		return
	}
	if len(data) > maxUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("file is larger than %d MB", maxUploadBytes>>20))
		return
	}

	result := dbc.Parse(data)
	log.Printf("parsed %s (%d bytes): %d messages, %d signals, %d warnings",
		sanitizeName(filename), len(data), result.Stats.Messages, result.Stats.Signals, result.Stats.Warnings)

	writeJSON(w, http.StatusOK, parseResponse{
		FileName: sanitizeName(filename),
		Size:     len(data),
		Database: result,
	})
}

func handleBodyError(w http.ResponseWriter, err error) {
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("upload is larger than %d MB", maxUploadBytes>>20))
		return
	}
	writeError(w, http.StatusBadRequest, "could not read upload: "+err.Error())
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		log.Printf("write json: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func sanitizeName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == "/" {
		return "upload.dbc"
	}
	if utf8.RuneCountInString(name) > 200 {
		name = string([]rune(name)[:200])
	}
	return name
}

func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		status := sw.status
		if status == 0 {
			status = http.StatusOK
		}
		log.Printf("%s %s %d %s", r.Method, r.URL.Path, status, time.Since(start).Round(time.Millisecond))
	})
}

func printBanner(addr string, port int) {
	host, _, _ := net.SplitHostPort(addr)
	unspecified := host == ""
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		unspecified = true
	}

	var b strings.Builder
	b.WriteString("DBC Mapper\n")
	if unspecified {
		fmt.Fprintf(&b, "  Local:   http://localhost:%d\n", port)
		for _, ip := range lanIPs() {
			fmt.Fprintf(&b, "  Network: http://%s\n", net.JoinHostPort(ip, strconv.Itoa(port)))
		}
	} else {
		fmt.Fprintf(&b, "  Listening on http://%s\n", net.JoinHostPort(host, strconv.Itoa(port)))
	}
	if logFilePath != "" {
		fmt.Fprintf(&b, "  Log:     %s\n", logFilePath)
	}
	b.WriteString("  Uploads are parsed in memory and never written to disk.")
	log.Print(b.String())
}

func lanIPs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []string
	seen := make(map[string]bool)
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipnet.IP.To4()
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || seen[ip.String()] {
				continue
			}
			seen[ip.String()] = true
			out = append(out, ip.String())
		}
	}
	return out
}
