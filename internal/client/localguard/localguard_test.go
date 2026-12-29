package localguard

import (
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func TestGuard(t *testing.T) {
	app := fiber.New()
	app.Use(New("inspector.example.com"))
	app.All("/*", func(c *fiber.Ctx) error { return c.SendString("ok") })

	page := map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}
	frame := map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "iframe"}
	for _, test := range []struct {
		name, method, host, path string
		headers                  map[string]string
		want                     int
	}{
		{"program", "POST", "127.0.0.1:7777", "/api/x", nil, 200},
		{"localhost", "GET", "localhost:7777", "/api/x", nil, 200},
		{"IPv6", "GET", "[::1]:7777", "/api/x", nil, 200},
		{"network address", "GET", "192.168.1.5:7777", "/api/x", nil, 200},
		{"no port", "GET", "localhost", "/api/x", nil, 200},
		{"name under localhost", "GET", "portr.localhost:7777", "/api/x", nil, 200},
		{"container", "GET", "portr:7777", "/api/x", nil, 200},
		{"from a container", "GET", "host.docker.internal:7778", "/api/x", nil, 200},
		{"configured name", "GET", "Inspector.example.com:7777", "/api/x", nil, 200},
		{"other name", "GET", "example.com:7777", "/api/x", nil, 403},
		{"other name, page", "GET", "example.com:7777", "/", nil, 403},
		{"name that starts with an address", "GET", "127.0.0.1.example.com:7777", "/api/x", nil, 403},
		{"name that ends with localhost", "GET", "example.com.notlocalhost.com", "/api/x", nil, 403},
		{"own page", "POST", "localhost:7777", "/api/x", map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "http://localhost:7777"}, 200},
		{"own page without fetch metadata", "POST", "192.168.1.5:7777", "/api/x", map[string]string{"Origin": "http://192.168.1.5:7777"}, 200},
		{"address bar", "GET", "localhost:7777", "/api/x", map[string]string{"Sec-Fetch-Site": "none"}, 200},
		{"other website", "GET", "localhost:7777", "/api/x", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors"}, 403},
		{"other local port", "GET", "localhost:7777", "/api/x", map[string]string{"Sec-Fetch-Site": "same-site"}, 403},
		{"other website without fetch metadata", "POST", "192.168.1.5:7777", "/api/x", map[string]string{"Origin": "https://example.com"}, 403},
		{"sandboxed page", "POST", "192.168.1.5:7777", "/api/x", map[string]string{"Origin": "null"}, 403},
		{"link to a page", "GET", "localhost:7777", "/", page, 200},
		{"link to the API", "GET", "localhost:7777", "/api/x", page, 403},
		{"link to the API in capitals", "GET", "localhost:7777", "/API/x", page, 403},
		{"form of another website", "POST", "localhost:7777", "/", page, 403},
		{"frame of another website", "GET", "localhost:7777", "/", frame, 403},
	} {
		request := httptest.NewRequest(test.method, test.path, nil)
		request.Host = test.host
		for name, value := range test.headers {
			request.Header.Set(name, value)
		}
		response, err := app.Test(request)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != test.want {
			t.Errorf("%s: got %d, want %d", test.name, response.StatusCode, test.want)
		}
	}
}
