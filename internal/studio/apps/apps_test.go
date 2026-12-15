package apps

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/googleapis/mcp-toolbox/internal/studio/store"
)

func TestComposeTemplateHTMLSafeInjection(t *testing.T) {
	cfg := `{"title":"Sales </script><script>alert(1)</script>","components":[{"id":"c1","type":"table"}]}`
	html, err := ComposeTemplateHTML(cfg)
	if err != nil {
		t.Fatalf("ComposeTemplateHTML: %v", err)
	}
	if !strings.Contains(html, `<script id="toolbox-app-config" type="application/json">`) {
		t.Fatalf("missing embedded app config script tag")
	}
	if strings.Contains(html, `</script><script>alert(1)</script>`) {
		t.Fatalf("unescaped closing script tag allows XSS breakout")
	}
	if !strings.Contains(html, `<\/script>`) {
		t.Fatalf("expected escaped script closing sequence")
	}
}

func TestRemoteUIValidationSSRFAndHashCheck(t *testing.T) {
	blocked := []string{
		"http://example.com/app.html",
		"https://localhost/app.html",
		"https://127.0.0.1/app.html",
		"https://169.254.169.254/latest/meta-data",
		"https://10.0.0.5/app.html",
		"https://user:pass@example.com/app.html",
	}
	for _, u := range blocked {
		if _, err := ValidateRemoteURL(u, false); err == nil {
			t.Fatalf("expected URL %q to be blocked", u)
		}
	}

	if _, err := ValidateRemoteURL("https://cdn.example.com/app.html", false); err != nil {
		t.Fatalf("expected valid https public URL to pass: %v", err)
	}

	payload := "<!doctype html><html><body>Remote App</body></html>"
	sum := sha256.Sum256([]byte(payload))
	goodHash := hex.EncodeToString(sum[:])

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte(payload))
		case "/huge":
			_, _ = w.Write([]byte(strings.Repeat("A", defaultRemoteMaxBytes+64)))
		}
	}))
	defer ts.Close()

	// Matching hash succeeds
	got, err := FetchRemoteUI(context.Background(), RemoteSpec{
		URL:            ts.URL + "/ok",
		ExpectedSHA256: goodHash,
		AllowPrivate:   true,
	})
	if err != nil || got != payload {
		t.Fatalf("expected remote payload, got err=%v", err)
	}

	// Mismatched hash fails closed
	if _, err := FetchRemoteUI(context.Background(), RemoteSpec{
		URL:            ts.URL + "/ok",
		ExpectedSHA256: strings.Repeat("0", 64),
		AllowPrivate:   true,
	}); err == nil {
		t.Fatalf("expected hash mismatch error")
	}

	// Oversized payload fails
	if _, err := FetchRemoteUI(context.Background(), RemoteSpec{
		URL:          ts.URL + "/huge",
		AllowPrivate: true,
	}); err == nil {
		t.Fatalf("expected oversized response error")
	}

	// BuildResourceConfig for template app
	rc, err := BuildResourceConfig(store.App{
		Name:       "tpl_app",
		URI:        "ui://tpl_app",
		Type:       "template",
		ConfigJSON: `{"title":"Orders","components":[{"id":"t1","type":"table"}]}`,
		Enabled:    true,
	})
	if err != nil {
		t.Fatalf("BuildResourceConfig template: %v", err)
	}
	res, err := rc.Initialize(context.Background())
	if err != nil {
		t.Fatalf("Initialize template resource: %v", err)
	}
	content, err := res.Read(context.Background(), nil)
	if err != nil || !strings.Contains(content.(string), `"title":"Orders"`) {
		t.Fatalf("expected template config in resource read, err=%v", err)
	}
}
