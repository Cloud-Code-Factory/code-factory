package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// Gzip, for the two answers worth it over the internet: the built JS and CSS (asset) and GET /api/state. Each asks for
// it itself, rather than a handler around every route: an answer that carries a secret beside text someone else writes
// must stay uncompressed (State), and the terminal's WebSocket needs the connection as it is.

// negotiateGzip says whether r's answer goes out gzipped, and sets the headers that say so. Vary is set either way:
// the answer depends on what the client accepts.
func negotiateGzip(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Add("Vary", "Accept-Encoding")
	if !acceptsGzip(r) {
		return false
	}
	w.Header().Set("Content-Encoding", "gzip")
	return true
}

// acceptsGzip says whether r's Accept-Encoding takes gzip: by name, or by * when it isn't named, with a weight (q)
// above 0. A weight that isn't a number doesn't.
func acceptsGzip(r *http.Request) bool {
	others := false
	for _, entry := range strings.Split(strings.Join(r.Header.Values("Accept-Encoding"), ","), ",") {
		coding, params, _ := strings.Cut(entry, ";")
		takes := true
		for _, param := range strings.Split(params, ";") {
			if k, v, ok := strings.Cut(param, "="); ok && strings.EqualFold(strings.TrimSpace(k), "q") {
				q, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
				takes = err == nil && q > 0
			}
		}
		switch strings.ToLower(strings.TrimSpace(coding)) {
		case "gzip":
			return takes
		case "*":
			others = takes
		}
	}
	return others
}

// zippedFiles keeps the built assets gzipped, by name, each compressed the first time it is asked for: they never
// change while the server runs. Its zero value is ready to use.
type zippedFiles struct {
	mu    sync.Mutex
	files map[string][]byte
}

// get is the asset name, whose content is body, gzipped.
func (z *zippedFiles) get(name string, body []byte) []byte {
	z.mu.Lock()
	defer z.mu.Unlock()
	b, ok := z.files[name]
	if !ok {
		var out bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&out, gzip.BestCompression) // its only error is for a level that doesn't exist
		_, _ = zw.Write(body)                                    // a bytes.Buffer takes every write
		_ = zw.Close()
		b = out.Bytes()
		if z.files == nil {
			z.files = map[string][]byte{}
		}
		z.files[name] = b
	}
	return b
}

// writeJSONGzip answers 200 with v as JSON, as writeJSON does, gzipped where r accepts it. v must carry no secret
// (State).
func writeJSONGzip(w http.ResponseWriter, r *http.Request, v any) {
	if !negotiateGzip(w, r) {
		writeJSON(w, http.StatusOK, v)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	zw := gzip.NewWriter(w)
	_ = json.NewEncoder(zw).Encode(v)
	_ = zw.Close()
}
