package capability

import (
	"context"
	"net/http"
	"time"
)

// Client calls an outside service over HTTP, which a capability may do.
type Client struct{ http *http.Client }

// New builds the client.
func New() *Client { return &Client{http: &http.Client{Timeout: time.Second}} }

// Fetch sends one request.
func (c *Client) Fetch(ctx context.Context, url string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return resp.StatusCode, nil
}
