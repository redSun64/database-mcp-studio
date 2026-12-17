package apps

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/googleapis/mcp-toolbox/internal/resources"
)

const (
	defaultRemoteTimeout  = 10 * time.Second
	defaultRemoteMaxBytes = 2 * 1024 * 1024 // 2 MB
	defaultRemoteCacheTTL = 5 * time.Minute
	maxRemoteRedirects    = 3
	maxRemoteCacheEntries = 64
)

// RemoteSpec configures a remote trusted MCP App HTML resource.
type RemoteSpec struct {
	URL            string `json:"url"`
	ExpectedSHA256 string `json:"expectedSha256,omitempty"`
	AllowPrivate   bool   `json:"-"` // Only for controlled tests; never exposed via JSON
}

type cachedRemoteEntry struct {
	body      string
	expiresAt time.Time
}

var (
	remoteCacheMu sync.RWMutex
	remoteCache   = make(map[string]cachedRemoteEntry)
)

// ValidateRemoteURL enforces strict scheme and host safety before fetching a remote UI resource.
func ValidateRemoteURL(rawURL string, allowPrivate bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid remote URL %q", rawURL)
	}
	if u.User != nil {
		return nil, errors.New("remote URL must not contain userinfo")
	}
	scheme := strings.ToLower(u.Scheme)
	if allowPrivate {
		if scheme != "http" && scheme != "https" {
			return nil, fmt.Errorf("unsupported remote scheme %q", scheme)
		}
		return u, nil
	}
	if scheme != "https" {
		return nil, fmt.Errorf("remote UI resource must use https (got %q)", scheme)
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, fmt.Errorf("remote host %q is not permitted", host)
	}
	if ip := net.ParseIP(host); ip != nil && isBlockedIP(ip) {
		return nil, fmt.Errorf("remote IP %q is not permitted", ip.String())
	}
	return u, nil
}

func isBlockedIP(ip net.IP) bool {
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified()
}

// FetchRemoteUI downloads a remote HTML UI resource enforcing SSRF, redirect, size, and hash checks.
func FetchRemoteUI(ctx context.Context, spec RemoteSpec) (string, error) {
	parsedURL, err := ValidateRemoteURL(spec.URL, spec.AllowPrivate)
	if err != nil {
		return "", err
	}
	expectedHash := strings.ToLower(strings.TrimSpace(spec.ExpectedSHA256))
	cacheKey := parsedURL.String() + "|" + expectedHash

	remoteCacheMu.RLock()
	if entry, ok := remoteCache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
		remoteCacheMu.RUnlock()
		return entry.body, nil
	}
	remoteCacheMu.RUnlock()

	dialer := &net.Dialer{
		Timeout: 5 * time.Second,
	}
	if !spec.AllowPrivate {
		dialer.Control = func(network, address string, c syscall.RawConn) error {
			host, _, splitErr := net.SplitHostPort(address)
			if splitErr != nil {
				return splitErr
			}
			ip := net.ParseIP(host)
			if ip == nil || isBlockedIP(ip) {
				return fmt.Errorf("blocked connection to non-public IP %q", host)
			}
			return nil
		}
	}

	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 5 * time.Second,
		DisableKeepAlives:     true,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Timeout:   defaultRemoteTimeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRemoteRedirects {
				return fmt.Errorf("too many redirects (%d)", len(via))
			}
			if _, err := ValidateRemoteURL(req.URL.String(), spec.AllowPrivate); err != nil {
				return fmt.Errorf("redirect blocked: %w", err)
			}
			return nil
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch remote UI resource: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("remote UI resource returned HTTP %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, defaultRemoteMaxBytes+1))
	if err != nil {
		return "", fmt.Errorf("read remote UI resource: %w", err)
	}
	if len(raw) > defaultRemoteMaxBytes {
		return "", fmt.Errorf("remote UI resource exceeds maximum size of %d bytes", defaultRemoteMaxBytes)
	}

	sum := sha256.Sum256(raw)
	actualHash := hex.EncodeToString(sum[:])
	if expectedHash != "" && actualHash != expectedHash {
		return "", fmt.Errorf("remote UI resource sha256 mismatch: got %s, want %s", actualHash, expectedHash)
	}

	body := string(raw)
	now := time.Now()
	remoteCacheMu.Lock()
	for k, entry := range remoteCache {
		if !now.Before(entry.expiresAt) {
			delete(remoteCache, k)
		}
	}
	for len(remoteCache) >= maxRemoteCacheEntries {
		var oldestKey string
		var oldestExp time.Time
		first := true
		for k, entry := range remoteCache {
			if first || entry.expiresAt.Before(oldestExp) {
				first = false
				oldestKey = k
				oldestExp = entry.expiresAt
			}
		}
		if oldestKey == "" {
			break
		}
		delete(remoteCache, oldestKey)
	}
	remoteCache[cacheKey] = cachedRemoteEntry{
		body:      body,
		expiresAt: now.Add(defaultRemoteCacheTTL),
	}
	remoteCacheMu.Unlock()

	return body, nil
}

// RemoteResourceConfig implements upstream resources.ResourceConfig for remote MCP Apps.
type RemoteResourceConfig struct {
	resources.ResourceConfigBase
	Spec RemoteSpec
}

var _ resources.ResourceConfig = &RemoteResourceConfig{}

func (c *RemoteResourceConfig) ResourceConfigType() string { return "remote_ui" }

func (c *RemoteResourceConfig) SetDefaults() {
	c.UI = true
	if c.MimeType == "" {
		c.MimeType = resources.UIMimeType
	}
	c.ResourceConfigBase.SetDefaults()
}

func (c *RemoteResourceConfig) Validate() error {
	c.UI = true
	if err := c.ResourceConfigBase.Validate(); err != nil {
		return err
	}
	_, err := ValidateRemoteURL(c.Spec.URL, c.Spec.AllowPrivate)
	return err
}

func (c *RemoteResourceConfig) Initialize(_ context.Context) (resources.Resource, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	spec := c.Spec
	res := resources.NewDynamicUIResource(
		c.Name,
		c.URI,
		c.Description,
		c.CSP,
		c.PrefersBorder,
		func(ctx context.Context) (string, error) {
			return FetchRemoteUI(ctx, spec)
		},
	)
	return res, nil
}
