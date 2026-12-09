package pushgw

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	URL  string
	HTTP *http.Client
}

type Release struct {
	Service  string
	Version  string
	Colour   string
	Strategy string
}

func (c Client) Deployed(ctx context.Context, r Release) error {
	body := fmt.Sprintf("kalzone_deploy_info{version=%s,colour=%s,strategy=%s} 1\n",
		strconv.Quote(r.Version), strconv.Quote(r.Colour), strconv.Quote(r.Strategy))
	return c.put(ctx, "kalzone_deploy", r.Service, body)
}

type Rollback struct {
	Service  string
	Version  string
	Previous string
	Step     string
	Reason   string
	Strategy string
	RunURL   string
	At       time.Time
}

func (c Client) RolledBack(ctx context.Context, r Rollback) error {
	labels := fmt.Sprintf("version=%s,previous=%s,step=%s,reason=%s,strategy=%s,run_url=%s,at_ms=%s",
		strconv.Quote(r.Version), strconv.Quote(r.Previous), strconv.Quote(r.Step), strconv.Quote(r.Reason),
		strconv.Quote(r.Strategy), strconv.Quote(r.RunURL), strconv.Quote(strconv.FormatInt(r.At.UnixMilli(), 10)))
	body := fmt.Sprintf("kalzone_deploy_last_rollback_timestamp_seconds{%s} %d\n", labels, r.At.Unix())
	return c.put(ctx, "kalzone_rollback", r.Service, body)
}

type Share struct {
	Colour  string
	Percent int
}

func (c Client) Traffic(ctx context.Context, service string, shares []Share) error {
	var body strings.Builder
	for _, s := range shares {
		fmt.Fprintf(&body, "kalzone_traffic_weight_percent{colour=%s} %d\n", strconv.Quote(s.Colour), s.Percent)
	}
	return c.put(ctx, "kalzone_traffic", service, body.String())
}

var Jobs = []string{"kalzone_deploy", "kalzone_rollback", "kalzone_traffic"}

func (c Client) Forget(ctx context.Context, service string) error {
	for _, job := range Jobs {
		if err := c.send(ctx, http.MethodDelete, job, service, ""); err != nil {
			return err
		}
	}
	return nil
}

func (c Client) put(ctx context.Context, job, service, body string) error {
	return c.send(ctx, http.MethodPut, job, service, body)
}

func (c Client) send(ctx context.Context, method, job, service, body string) error {
	endpoint := fmt.Sprintf("%s/metrics/job/%s/service/%s", c.URL, job, service)
	req, err := http.NewRequestWithContext(ctx, method, endpoint, strings.NewReader(body))
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", verb(method), job, err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: status %d", verb(method), job, resp.StatusCode)
	}
	return nil
}

func verb(method string) string {
	if method == http.MethodDelete {
		return "forget"
	}
	return "push"
}
