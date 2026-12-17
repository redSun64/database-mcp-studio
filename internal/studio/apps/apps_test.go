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
}

func TestTemplateAppTypeIsRemoved(t *testing.T) {
	if _, err := BuildResourceConfig(store.App{
		Name:       "tpl_app",
		URI:        "ui://tpl_app",
		Type:       "template",
		ConfigJSON: `{"title":"Orders","components":[{"id":"t1","type":"table"}]}`,
		Enabled:    true,
	}); err == nil || !strings.Contains(err.Error(), "unsupported app type") {
		t.Fatalf("expected template apps to be rejected, got %v", err)
	}
}

func TestBuildResourceConfigRejectsAllowPrivateJSONFlag(t *testing.T) {
	app := store.App{
		Name:       "ssrf_attempt",
		URI:        "ui://ssrf-attempt",
		Type:       "remote",
		ConfigJSON: `{"url":"http://127.0.0.1:8080/internal","__allowPrivateTest":true}`,
		Enabled:    true,
	}
	if _, err := BuildResourceConfig(app); err == nil {
		t.Fatal("expected __allowPrivateTest flag in ConfigJSON to be rejected")
	}
}

func TestBuildResourceConfigRejectsTrailingRemoteJSON(t *testing.T) {
	app := store.App{
		Name:       "trailing_json",
		URI:        "ui://trailing-json",
		Type:       "remote",
		ConfigJSON: `{"url":"https://cdn.example.com/app.html"}{"extra":true}`,
		Enabled:    true,
	}
	if _, err := BuildResourceConfig(app); err == nil || !strings.Contains(err.Error(), "trailing data") {
		t.Fatalf("expected trailing JSON to be rejected, got %v", err)
	}
}
