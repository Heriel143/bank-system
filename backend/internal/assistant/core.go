package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
)

// Core reads the customer's own data from core's public API, with the
// customer's own access token: the assistant sees what the app would show,
// and nothing more. It only ever sends GET.
type Core interface {
	Get(ctx context.Context, token, path string, query url.Values) (map[string]any, error)
}

// CoreClient is Core over HTTP.
type CoreClient struct {
	URL    string // like http://core:8086
	Client *http.Client
}

// NewCoreClient returns a client for core's API at url.
func NewCoreClient(url string) *CoreClient {
	return &CoreClient{URL: strings.TrimRight(url, "/"), Client: &http.Client{Timeout: 10 * time.Second}}
}

// errNotGet guards the one rule: the assistant never changes anything.
var errNotGet = errors.New("the assistant only reads")

func (c *CoreClient) Get(ctx context.Context, token, path string, query url.Values) (map[string]any, error) {
	return c.do(ctx, http.MethodGet, token, path, query)
}

func (c *CoreClient) do(ctx context.Context, method, token, path string, query url.Values) (map[string]any, error) {
	if method != http.MethodGet {
		return nil, errNotGet
	}
	if !strings.HasPrefix(path, "/v1/") || strings.Contains(path, "..") || strings.Contains(path, "/staff/") {
		return nil, fmt.Errorf("assistant: path %q is not a customer route", path)
	}
	u := c.URL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("core: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("core: %w", err)
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, apperr.ErrNotFound
	case resp.StatusCode == http.StatusUnauthorized:
		return nil, apperr.ErrUnauthenticated
	case resp.StatusCode >= 300:
		return nil, fmt.Errorf("core: %s answered %d", path, resp.StatusCode)
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("core: %s: %w", path, err)
	}
	return out, nil
}

// StaffClient finds a member of staff's name: auth's /v1/staff/auth/me, with
// their own token.
type StaffClient struct {
	AuthURL string // like http://auth:8082
	Client  *http.Client
}

// NewStaffClient returns a client for auth's API at url.
func NewStaffClient(url string) *StaffClient {
	return &StaffClient{AuthURL: strings.TrimRight(url, "/"), Client: &http.Client{Timeout: 5 * time.Second}}
}

func (c *StaffClient) FullName(ctx context.Context, staffToken string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.AuthURL+"/v1/staff/auth/me", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+staffToken)
	resp, err := c.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("auth answered %d", resp.StatusCode)
	}
	var me struct {
		FullName string `json:"full_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&me); err != nil {
		return "", err
	}
	return me.FullName, nil
}
