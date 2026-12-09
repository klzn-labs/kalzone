package grafana

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type Annotation struct {
	Time    int64    `json:"time"`
	TimeEnd int64    `json:"timeEnd,omitempty"`
	Tags    []string `json:"tags"`
	Text    string   `json:"text"`
}

type Client struct {
	URL      string
	User     string
	Password string
	HTTP     *http.Client
}

func Millis(t time.Time) int64 {
	return t.UnixMilli()
}

func (c Client) Create(ctx context.Context, a Annotation) (int64, error) {
	var created struct {
		ID int64 `json:"id"`
	}
	err := c.send(ctx, http.MethodPost, "/api/annotations", a, &created)
	return created.ID, err
}

func (c Client) Update(ctx context.Context, id int64, a Annotation) error {
	return c.send(ctx, http.MethodPatch, fmt.Sprintf("/api/annotations/%d", id), a, nil)
}

func (c Client) send(ctx context.Context, method, path string, payload, out any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.User, c.Password)
	req.Header.Set("Content-Type", "application/json")
	return c.do(req, out)
}

func (c Client) do(req *http.Request, out any) error {
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("grafana %s %s: %w", req.Method, req.URL.Path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("grafana %s %s: status %d", req.Method, req.URL.Path, resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
