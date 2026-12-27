// Package staticfiles serves the frontend's scripts and stylesheets from
// memory, so a page change doesn't download them again. Each file is built
// once, at startup, with a gzip copy and a version taken from its content.
// Pages link to the versioned URL, which browsers may keep for good: a changed
// file gets a new URL.
//
// Only files that are the same for every visitor belong here. API answers
// must not be compressed this way: they can hold secrets next to text someone
// else chose, whose compressed size gives the secrets away.
package staticfiles

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The content types of the files served.
const (
	JavaScript = "application/javascript; charset=utf-8"
	CSS        = "text/css; charset=utf-8"
)

const (
	cacheForever    = "public, max-age=31536000, immutable"
	cacheRevalidate = "no-cache"
)

// File is one file ready to be served.
type File struct {
	contentType string
	version     string
	content     []byte
	compressed  []byte
}

// New prepares content for serving.
func New(content []byte, contentType string) *File {
	sum := sha256.Sum256(content)

	// Writing to a buffer can't fail, and neither can a known level.
	var compressed bytes.Buffer
	writer, _ := gzip.NewWriterLevel(&compressed, gzip.BestCompression)
	_, _ = writer.Write(content)
	_ = writer.Close()

	return &File{
		contentType: contentType,
		version:     hex.EncodeToString(sum[:8]),
		content:     content,
		compressed:  compressed.Bytes(),
	}
}

// URL is path with the file's version, for a page to link to.
func (f *File) URL(path string) string {
	return path + "?v=" + f.version
}

// ServeHTTP answers with the file. Only a request naming the current version
// may be cached for good. Any other, such as one from a page that was open
// across an upgrade, gets today's content and has to ask again next time.
func (f *File) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	header.Set("Content-Type", f.contentType)
	header.Add("Vary", "Accept-Encoding")
	if r.URL.Query().Get("v") == f.version {
		header.Set("Cache-Control", cacheForever)
	} else {
		header.Set("Cache-Control", cacheRevalidate)
	}

	// The two encodings are different bytes, so each needs its own ETag.
	content, etag := f.content, f.version
	if acceptsGzip(r.Header.Values("Accept-Encoding")) {
		content, etag = f.compressed, f.version+"-gzip"
		header.Set("Content-Encoding", "gzip")
	}
	header.Set("ETag", `"`+etag+`"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(content))
}

// acceptsGzip reports whether an Accept-Encoding header names gzip without
// refusing it (q=0).
func acceptsGzip(values []string) bool {
	for _, encoding := range strings.Split(strings.Join(values, ","), ",") {
		name, parameters, _ := strings.Cut(encoding, ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		quality, found := strings.CutPrefix(strings.ToLower(strings.TrimSpace(parameters)), "q=")
		if !found {
			return true
		}
		weight, err := strconv.ParseFloat(quality, 64)
		return err == nil && weight > 0
	}
	return false
}
