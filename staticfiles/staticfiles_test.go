package staticfiles

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func get(file *File, target string, headers map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, target, nil)
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	w := httptest.NewRecorder()
	file.ServeHTTP(w, request)
	return w
}

func TestServeCachesOnlyTheCurrentVersion(t *testing.T) {
	file := New([]byte("var a = 1;"), JavaScript)
	for target, want := range map[string]string{
		file.URL("/js/a.js"): cacheForever,
		"/js/a.js":           cacheRevalidate,
		"/js/a.js?v=old":     cacheRevalidate,
	} {
		w := get(file, target, nil)
		if w.Code != http.StatusOK || w.Body.String() != "var a = 1;" {
			t.Errorf("GET %s = %d %q", target, w.Code, w.Body.String())
		}
		if got := w.Header().Get("Cache-Control"); got != want {
			t.Errorf("GET %s Cache-Control = %q, want %q", target, got, want)
		}
		if got := w.Header().Get("Content-Type"); got != JavaScript {
			t.Errorf("GET %s Content-Type = %q", target, got)
		}
	}
	if changed := New([]byte("var a = 2;"), JavaScript); changed.URL("") == file.URL("") {
		t.Error("changed content kept its URL")
	}
}

func TestServeCompressesAndRevalidates(t *testing.T) {
	text := strings.Repeat("var a = 1;", 100)
	file := New([]byte(text), JavaScript)

	plain := get(file, "/a.js", nil)
	zipped := get(file, "/a.js", map[string]string{"Accept-Encoding": "br, gzip"})
	if zipped.Header().Get("Content-Encoding") != "gzip" || zipped.Body.Len() >= len(text) {
		t.Fatalf("Content-Encoding = %q with %d bytes, want a smaller gzip body", zipped.Header().Get("Content-Encoding"), zipped.Body.Len())
	}
	reader, err := gzip.NewReader(zipped.Body)
	if err != nil {
		t.Fatal(err)
	}
	if unzipped, err := io.ReadAll(reader); err != nil || string(unzipped) != text {
		t.Errorf("the gzip body unpacks to %q, %v", unzipped, err)
	}
	if plain.Header().Get("ETag") == zipped.Header().Get("ETag") {
		t.Error("both encodings have the same ETag")
	}
	for _, w := range []*httptest.ResponseRecorder{plain, zipped} {
		if got := w.Header().Get("Vary"); got != "Accept-Encoding" {
			t.Errorf("Vary = %q, want Accept-Encoding", got)
		}
	}

	again := get(file, "/a.js", map[string]string{"If-None-Match": plain.Header().Get("ETag")})
	if again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Errorf("with a matching ETag = %d and %d bytes, want an empty 304", again.Code, again.Body.Len())
	}
}

func TestAcceptsGzip(t *testing.T) {
	for header, want := range map[string]bool{
		"":                    false,
		"gzip":                true,
		"deflate, GZIP;q=0.5": true,
		"gzip;q=0":            false,
		"gzip; q=0.0, br":     false,
		"gzip;q=x":            false,
		"br":                  false,
	} {
		if got := acceptsGzip([]string{header}); got != want {
			t.Errorf("acceptsGzip(%q) = %v, want %v", header, got, want)
		}
	}
}
