package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const defaultBaseURL = "https://api.github.com"

// ErrNotFound is returned when GitHub responds with HTTP 404.
var ErrNotFound = errors.New("not found (HTTP 404)")

// Response holds the outcome of a GitHub API request.
type Response struct {
	StatusCode  int
	Body        []byte
	ETag        string
	NotModified bool
}

// HTTPClient queries the GitHub REST API with conditional ETag support and bounded concurrency.
type HTTPClient struct {
	baseURL    string
	token      string
	httpClient *http.Client
	sem        chan struct{}
}

// NewHTTPClient builds a GitHub REST API client using token (if empty, resolves from env or gh CLI).
func NewHTTPClient(token string) (*HTTPClient, error) {
	if token == "" {
		var err error
		token, err = ResolveToken(context.Background())
		if err != nil {
			return nil, err
		}
	}
	client := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			// Drop GitHub Authorization header when redirected to signed log storage hosts.
			if len(via) > 0 && req.URL.Host != via[0].URL.Host {
				req.Header.Del("Authorization")
			}
			return nil
		},
	}
	return &HTTPClient{
		baseURL:    defaultBaseURL,
		token:      token,
		httpClient: client,
		sem:        make(chan struct{}, 4),
	}, nil
}

// NewHTTPClientWithBase builds a client targeting a custom base URL (useful for tests or GHES).
func NewHTTPClientWithBase(baseURL, token string, httpClient *http.Client) *HTTPClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 20 * time.Second}
	}
	return &HTTPClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		token:      token,
		httpClient: httpClient,
		sem:        make(chan struct{}, 4),
	}
}

// ResolveToken reads GH_TOKEN / GITHUB_TOKEN or falls back to `gh auth token`.
func ResolveToken(ctx context.Context) (string, error) {
	for _, env := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if tok := strings.TrimSpace(os.Getenv(env)); tok != "" {
			return tok, nil
		}
	}
	ghBin, err := findGH()
	if err != nil {
		return "", err
	}
	tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(tctx, ghBin, "auth", "token").Output()
	if err != nil {
		return "", fmt.Errorf("failed to read token from `gh auth token` (run `gh auth login`): %w", err)
	}
	tok := strings.TrimSpace(string(out))
	if tok == "" {
		return "", errors.New("`gh auth token` returned an empty token; run `gh auth login`")
	}
	return tok, nil
}

func findGH() (string, error) {
	if p, err := exec.LookPath("gh"); err == nil {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err == nil {
		for _, candidate := range []string{
			filepath.Join(home, ".local/share/mise/shims/gh"),
			filepath.Join(home, ".local/bin/gh"),
			"/opt/homebrew/bin/gh",
			"/usr/local/bin/gh",
		} {
			if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
				return candidate, nil
			}
		}
	}
	return "", errors.New("the GitHub CLI (`gh`) isn't installed or GH_TOKEN isn't set; install `gh` and run `gh auth login`")
}

// Get performs a conditional GET request against a GitHub API path (e.g. "repos/owner/repo/actions/runs").
func (c *HTTPClient) Get(ctx context.Context, path, etag string) (Response, error) {
	return c.doJSON(ctx, http.MethodGet, path, etag, nil)
}

// Post performs an HTTP POST request with a JSON payload against a GitHub REST API path.
func (c *HTTPClient) Post(ctx context.Context, path string, payload any) (Response, error) {
	return c.doJSON(ctx, http.MethodPost, path, "", payload)
}

// Put performs an HTTP PUT request with a JSON payload against a GitHub REST API path.
func (c *HTTPClient) Put(ctx context.Context, path string, payload any) (Response, error) {
	return c.doJSON(ctx, http.MethodPut, path, "", payload)
}

// Delete performs an HTTP DELETE request with an optional JSON payload against a GitHub REST API path.
func (c *HTTPClient) Delete(ctx context.Context, path string, payload any) (Response, error) {
	return c.doJSON(ctx, http.MethodDelete, path, "", payload)
}

// GraphQL executes a GitHub GraphQL query with optional variables.
func (c *HTTPClient) GraphQL(ctx context.Context, query string, variables map[string]any) (Response, error) {
	reqBody := map[string]any{
		"query":     query,
		"variables": variables,
	}
	resp, err := c.doJSON(ctx, http.MethodPost, "graphql", "", reqBody)
	if err != nil {
		return resp, err
	}
	var gqlErr struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if unmarshalErr := json.Unmarshal(resp.Body, &gqlErr); unmarshalErr == nil && len(gqlErr.Errors) > 0 {
		return resp, fmt.Errorf("GitHub GraphQL: %s", gqlErr.Errors[0].Message)
	}
	return resp, nil
}

func (c *HTTPClient) doJSON(ctx context.Context, method, path, etag string, payload any) (Response, error) {
	select {
	case c.sem <- struct{}{}:
		defer func() { <-c.sem }()
	case <-ctx.Done():
		return Response{}, ctx.Err()
	}

	var bodyReader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return Response{}, fmt.Errorf("encode request: %w", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	url := c.baseURL + "/" + strings.TrimLeft(path, "/")
	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return Response{}, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "gh-ship")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if etag != "" && method == http.MethodGet {
		req.Header.Set("If-None-Match", etag)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return Response{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotModified {
		return Response{
			StatusCode:  http.StatusNotModified,
			ETag:        etag,
			NotModified: true,
		}, nil
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return Response{}, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode == http.StatusNotFound {
		return Response{StatusCode: resp.StatusCode, Body: body}, ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := extractGitHubError(body)
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return Response{StatusCode: resp.StatusCode, Body: body}, fmt.Errorf("GitHub HTTP %d: %s", resp.StatusCode, msg)
	}

	return Response{
		StatusCode: resp.StatusCode,
		Body:       body,
		ETag:       resp.Header.Get("ETag"),
	}, nil
}

func extractGitHubError(body []byte) string {
	var payload struct {
		Message string            `json:"message"`
		Errors  []json.RawMessage `json:"errors"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	var details []string
	for _, raw := range payload.Errors {
		var str string
		if json.Unmarshal(raw, &str) == nil && strings.TrimSpace(str) != "" {
			details = append(details, strings.TrimSpace(str))
			continue
		}
		var obj struct {
			Field   string `json:"field"`
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &obj) == nil {
			switch {
			case obj.Message != "":
				details = append(details, obj.Message)
			case obj.Field != "" && obj.Code != "":
				details = append(details, obj.Field+" "+obj.Code)
			}
		}
	}
	if len(details) > 0 {
		if payload.Message != "" {
			return payload.Message + " (" + strings.Join(details, "; ") + ")"
		}
		return strings.Join(details, "; ")
	}
	return payload.Message
}
