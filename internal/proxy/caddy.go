package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// caddy updates the reverse_proxy handler the user tagged with "@id" in
// Caddy's JSON config. It reads the handler, replaces its upstreams and
// load balancing, and writes it back in one PATCH, so the rest of the
// handler (headers, health checks) stays as the user wrote it.
type caddy struct {
	admin  string
	id     string
	client *http.Client
}

func (c *caddy) Route(ctx context.Context, backends []Backend) error {
	backends = live(backends)
	if len(backends) == 0 {
		return fmt.Errorf("caddy: no backend gets traffic")
	}
	endpoint := c.admin + "/id/" + url.PathEscape(c.id)

	var handler map[string]any
	if err := c.do(ctx, http.MethodGet, endpoint, nil, &handler); err != nil {
		return err
	}
	upstreams := make([]map[string]any, len(backends))
	weights := make([]int, len(backends))
	for i, b := range backends {
		upstreams[i] = map[string]any{"dial": b.Addr}
		weights[i] = b.Weight
	}
	handler["upstreams"] = upstreams
	lb, _ := handler["load_balancing"].(map[string]any)
	if lb == nil {
		lb = map[string]any{}
	}
	if len(backends) == 1 {
		lb["selection_policy"] = map[string]any{"policy": "first"}
	} else {
		lb["selection_policy"] = map[string]any{"policy": "weighted_round_robin", "weights": weights}
	}
	handler["load_balancing"] = lb
	return c.do(ctx, http.MethodPatch, endpoint, handler, nil)
}

// do calls the admin API with a JSON body and decodes a JSON answer.
func (c *caddy) do(ctx context.Context, method, endpoint string, body, answer any) error {
	var in io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		in = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, in)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("caddy admin API: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("caddy admin API: %s %s answered %s: %s", method, endpoint, resp.Status, bytes.TrimSpace(data))
	}
	if answer == nil {
		return nil
	}
	if err := json.Unmarshal(data, answer); err != nil {
		return fmt.Errorf("caddy admin API: %s %s: %w", method, endpoint, err)
	}
	return nil
}
