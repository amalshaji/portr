package tunneltransport

import (
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/klauspost/compress/gzip"
	"github.com/klauspost/compress/zstd"
)

// minCompressedBytes is the smallest body worth compressing. A smaller one fits
// in a network packet or two either way.
const minCompressedBytes = 1024

type bodyEncoder interface {
	io.WriteCloser
	Flush() error
	Reset(io.Writer)
}

var bodyEncoders = map[string]*sync.Pool{
	"zstd": {New: func() any {
		// Browsers refuse windows over 8 MB. A small one also saves memory.
		encoder, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1), zstd.WithWindowSize(1<<20))
		if err != nil {
			panic(err) // the options are constant
		}
		return encoder
	}},
	"gzip": {New: func() any {
		encoder, err := gzip.NewWriterLevel(nil, 5)
		if err != nil {
			panic(err) // the level is constant
		}
		return encoder
	}},
}

// compressingWriter compresses text responses that the local server sent
// uncompressed, because the upload from this machine is usually the slowest
// part of a tunnel.
type compressingWriter struct {
	http.ResponseWriter
	accepted    string
	encoding    string
	encoder     bodyEncoder
	wroteHeader bool
}

func newCompressingWriter(writer http.ResponseWriter, request *http.Request) *compressingWriter {
	w := &compressingWriter{ResponseWriter: writer}
	if request.Method != http.MethodHead {
		w.accepted = acceptedEncoding(request.Header)
	}
	return w
}

// Unwrap lets http.ResponseController reach the connection.
func (w *compressingWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *compressingWriter) WriteHeader(status int) {
	if status >= 200 && !w.wroteHeader {
		w.wroteHeader = true
		if isCompressible(status, w.Header()) {
			w.startEncoding()
		}
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *compressingWriter) startEncoding() {
	header := w.Header()
	if !headerHasToken(header, "Vary", "Accept-Encoding") && !headerHasToken(header, "Vary", "*") {
		header.Add("Vary", "Accept-Encoding")
	}
	if w.accepted == "" {
		return
	}
	header.Set("Content-Encoding", w.accepted)
	header.Del("Content-Length")
	// Byte ranges and strong tags describe the uncompressed bytes.
	header.Del("Accept-Ranges")
	if tag := header.Get("Etag"); tag != "" && !strings.HasPrefix(tag, "W/") {
		header.Set("Etag", "W/"+tag)
	}
	w.encoding = w.accepted
	w.encoder = bodyEncoders[w.encoding].Get().(bodyEncoder)
	w.encoder.Reset(w.ResponseWriter)
}

func (w *compressingWriter) Write(payload []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if w.encoder != nil {
		return w.encoder.Write(payload)
	}
	return w.ResponseWriter.Write(payload)
}

// FlushError sends everything written so far, so streamed responses keep
// arriving piece by piece.
func (w *compressingWriter) FlushError() error {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if w.encoder != nil {
		if err := w.encoder.Flush(); err != nil {
			return err
		}
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *compressingWriter) Flush() { _ = w.FlushError() }

// finish ends the compressed body. Call it only when the whole response was
// copied.
func (w *compressingWriter) finish() {
	if w.encoder == nil {
		return
	}
	encoder := w.encoder
	w.encoder = nil
	if encoder.Close() == nil {
		encoder.Reset(nil)
		bodyEncoders[w.encoding].Put(encoder)
	}
}

func isCompressible(status int, header http.Header) bool {
	switch status {
	case http.StatusNoContent, http.StatusResetContent, http.StatusPartialContent, http.StatusNotModified:
		return false
	}
	// Digests cover the bytes as the local server sent them.
	for _, name := range []string{"Content-Encoding", "Content-Range", "Content-Digest", "Repr-Digest", "Digest", "Content-Md5"} {
		if header.Get(name) != "" {
			return false
		}
	}
	if headerHasToken(header, "Cache-Control", "no-transform") {
		return false
	}
	if length, err := strconv.ParseInt(header.Get("Content-Length"), 10, 64); err == nil && length < minCompressedBytes {
		return false
	}
	contentType := header.Get("Content-Type")
	// Compressing weakens a strong tag, and API clients may send the tag back
	// in If-Match, which a weak tag never satisfies.
	if tag := header.Get("Etag"); tag != "" && !strings.HasPrefix(tag, "W/") && isDataType(contentType) {
		return false
	}
	return isTextType(contentType)
}

func isDataType(contentType string) bool {
	contentType = strings.ToLower(contentType)
	return strings.Contains(contentType, "json") || strings.Contains(contentType, "xml")
}

func isTextType(contentType string) bool {
	mediaType, _, _ := strings.Cut(contentType, ";")
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	if mediaType == "text/event-stream" {
		// Events are small, and some clients expect them as plain text.
		return false
	}
	if strings.HasPrefix(mediaType, "text/") || strings.HasSuffix(mediaType, "+json") || strings.HasSuffix(mediaType, "+xml") {
		return true
	}
	switch mediaType {
	case "application/javascript", "application/x-javascript", "application/json", "application/x-ndjson",
		"application/xml", "application/wasm":
		return true
	}
	return false
}

// acceptedEncoding picks the best encoding that the visitor names and Portr
// can produce, or returns "".
func acceptedEncoding(header http.Header) string {
	quality := map[string]float64{}
	for _, value := range header.Values("Accept-Encoding") {
		for _, part := range strings.Split(value, ",") {
			name, params, _ := strings.Cut(part, ";")
			q := 1.0
			key, raw, _ := strings.Cut(params, "=")
			if strings.EqualFold(strings.TrimSpace(key), "q") {
				parsed, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
				if err != nil {
					continue
				}
				q = parsed
			}
			quality[strings.ToLower(strings.TrimSpace(name))] = q
		}
	}
	if quality["zstd"] > 0 && quality["zstd"] >= quality["gzip"] {
		return "zstd"
	}
	if quality["gzip"] > 0 {
		return "gzip"
	}
	return ""
}

func headerHasToken(header http.Header, name, token string) bool {
	return slices.ContainsFunc(header.Values(name), func(value string) bool {
		return slices.ContainsFunc(strings.Split(value, ","), func(part string) bool {
			return strings.EqualFold(strings.TrimSpace(part), token)
		})
	})
}
