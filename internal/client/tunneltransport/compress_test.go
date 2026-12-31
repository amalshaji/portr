package tunneltransport

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	clientdb "github.com/amalshaji/portr/internal/client/db"
	clientcfg "github.com/amalshaji/portr/internal/clientconfig"
	"github.com/klauspost/compress/gzip"
	"github.com/klauspost/compress/zstd"
)

var longText = strings.Repeat("export const answer = 42;\n", 400)

// visit sends one request through the HTTP tunnel handler and returns the raw
// response, before any decoding.
func visit(t *testing.T, cfg clientcfg.ClientConfig, handler http.HandlerFunc, headers ...string) (*http.Response, *Client) {
	t.Helper()
	backend := httptest.NewServer(handler)
	t.Cleanup(backend.Close)
	cfg.Tunnel = clientcfg.Tunnel{Name: "test", Subdomain: "test", Port: 3000}
	client := &Client{config: cfg}
	if cfg.EnableRequestLogging {
		client.db = newTestRequestStore(t)
	}

	visitor, tunnel := net.Pipe()
	t.Cleanup(func() { _ = visitor.Close() })
	_ = visitor.SetDeadline(time.Now().Add(5 * time.Second))
	go client.httpTunnel(tunnel, strings.TrimPrefix(backend.URL, "http://"))
	go func() {
		_, _ = fmt.Fprintf(visitor, "GET / HTTP/1.1\r\nHost: test.example\r\n%s\r\n", strings.Join(append(headers, ""), "\r\n"))
	}()
	response, err := http.ReadResponse(bufio.NewReader(visitor), nil)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return response, client
}

func decode(t *testing.T, response *http.Response) string {
	t.Helper()
	var reader io.Reader = response.Body
	switch encoding := response.Header.Get("Content-Encoding"); encoding {
	case "zstd":
		decoder, err := zstd.NewReader(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		defer decoder.Close()
		reader = decoder
	case "gzip":
		decoder, err := gzip.NewReader(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		reader = decoder
	}
	body, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("decode body: %v", err)
	}
	return string(body)
}

func respondWith(body string, headers map[string]string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for name, value := range headers {
			w.Header().Set(name, value)
		}
		_, _ = io.WriteString(w, body)
	}
}

func TestCompressesTextForVisitorsThatAcceptIt(t *testing.T) {
	for accept, want := range map[string]string{
		"gzip, deflate, br, zstd": "zstd",
		"gzip, deflate, br":       "gzip",
		"zstd;q=0, gzip;q=0.5":    "gzip",
		"gzip;q=0":                "",
		"br":                      "",
		"identity":                "",
	} {
		t.Run(accept, func(t *testing.T) {
			response, _ := visit(t, clientcfg.ClientConfig{}, respondWith(longText, map[string]string{
				"Content-Type": "text/javascript", "Etag": `"v1"`, "Accept-Ranges": "bytes", "Content-Length": fmt.Sprint(len(longText)),
			}), "Accept-Encoding: "+accept)
			if got := response.Header.Get("Content-Encoding"); got != want {
				t.Fatalf("expected encoding %q, got %q", want, got)
			}
			if got := response.Header.Get("Vary"); got != "Accept-Encoding" {
				t.Fatalf("expected Vary for caches, got %q", got)
			}
			wantTag := `"v1"`
			if want != "" {
				wantTag = `W/"v1"`
				if response.Header.Get("Accept-Ranges") != "" {
					t.Fatal("ranges of a compressed response must not be offered")
				}
			}
			if got := response.Header.Get("Etag"); got != wantTag {
				t.Fatalf("expected tag %s, got %s", wantTag, got)
			}
			if smaller := response.ContentLength < int64(len(longText)); smaller != (want != "") {
				t.Fatalf("unexpected length %d", response.ContentLength)
			}
			if decode(t, response) != longText {
				t.Fatal("body changed on the way")
			}
		})
	}
}

func TestLeavesOtherResponsesAlone(t *testing.T) {
	for name, headers := range map[string]map[string]string{
		"already compressed":    {"Content-Type": "text/html", "Content-Encoding": "br"},
		"image":                 {"Content-Type": "image/png"},
		"no type":               {"Content-Type": ""},
		"events":                {"Content-Type": "text/event-stream"},
		"no-transform":          {"Content-Type": "text/html", "Cache-Control": "public, no-transform"},
		"digest":                {"Content-Type": "text/html", "Content-Digest": "sha-256=:x:"},
		"representation digest": {"Content-Type": "text/html", "Repr-Digest": "sha-256=:x:"},
		"range":                 {"Content-Type": "text/html", "Content-Range": "bytes 0-1/2"},
		"api with a tag":        {"Content-Type": "application/json", "Etag": `"v1"`},
		"small":                 {"Content-Type": "text/html", "Content-Length": "2"},
	} {
		t.Run(name, func(t *testing.T) {
			body := longText
			if name == "small" {
				body = "ok"
			}
			response, _ := visit(t, clientcfg.ClientConfig{}, respondWith(body, headers), "Accept-Encoding: gzip, zstd")
			got, err := io.ReadAll(response.Body)
			if err != nil || string(got) != body {
				t.Fatalf("body changed (error %v)", err)
			}
			if response.Header.Get("Content-Encoding") != headers["Content-Encoding"] || response.Header.Get("Etag") != headers["Etag"] {
				t.Fatalf("headers changed: %v", response.Header)
			}
		})
	}
}

func TestDisableCompression(t *testing.T) {
	response, _ := visit(t, clientcfg.ClientConfig{DisableCompression: true},
		respondWith(longText, map[string]string{"Content-Type": "text/html"}), "Accept-Encoding: gzip")
	if response.Header.Get("Content-Encoding") != "" || response.Header.Get("Vary") != "" || decode(t, response) != longText {
		t.Fatalf("response changed: %v", response.Header)
	}
}

func TestStreamedTextArrivesPieceByPiece(t *testing.T) {
	for _, encoding := range []string{"gzip", "zstd"} {
		t.Run(encoding, func(t *testing.T) {
			next := make(chan struct{})
			response, _ := visit(t, clientcfg.ClientConfig{}, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				_, _ = io.WriteString(w, "first\n")
				w.(http.Flusher).Flush()
				<-next // the rest waits until the visitor has the first line
				_, _ = io.WriteString(w, "second\n")
			}, "Accept-Encoding: "+encoding)

			var reader io.Reader
			var err error
			if encoding == "gzip" {
				reader, err = gzip.NewReader(response.Body)
			} else {
				reader, err = zstd.NewReader(response.Body, zstd.WithDecoderConcurrency(1))
			}
			if err != nil {
				t.Fatal(err)
			}
			lines := bufio.NewReader(reader)
			if line, err := lines.ReadString('\n'); err != nil || line != "first\n" {
				t.Fatalf("expected the first line at once, got %q, %v", line, err)
			}
			close(next)
			if rest, err := io.ReadAll(lines); err != nil || string(rest) != "second\n" {
				t.Fatalf("unexpected rest %q, %v", rest, err)
			}
		})
	}
}

func TestCutOffResponseDoesNotLookComplete(t *testing.T) {
	// Random, so that some of it reaches the visitor before the break.
	half := make([]byte, 128<<10)
	_, _ = rand.Read(half)
	response, _ := visit(t, clientcfg.ClientConfig{}, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Length", fmt.Sprint(2*len(half)))
		_, _ = w.Write(half)
		panic(http.ErrAbortHandler)
	}, "Accept-Encoding: gzip")
	if _, err := io.Copy(io.Discard, response.Body); err == nil {
		t.Fatal("the visitor saw a complete response")
	}
}

func TestInspectorKeepsUncompressedBody(t *testing.T) {
	response, client := visit(t, clientcfg.ClientConfig{EnableRequestLogging: true, DisableTerminalLogs: true},
		respondWith(longText, map[string]string{"Content-Type": "text/html"}), "Accept-Encoding: gzip", "Connection: close")
	if response.Header.Get("Content-Encoding") != "gzip" || decode(t, response) != longText {
		t.Fatalf("expected a compressed response, got %v", response.Header)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	var logged clientdb.Request
	if err := client.db.Conn.First(&logged).Error; err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(logged.ResponseBody, []byte(longText)) || strings.Contains(string(logged.ResponseHeaders), "Content-Encoding") {
		t.Fatalf("inspector should show what the local server sent, got headers %s", logged.ResponseHeaders)
	}
}
