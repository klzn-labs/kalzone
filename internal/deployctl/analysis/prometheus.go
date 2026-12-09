package analysis

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

type Prometheus struct {
	URL    string
	Client *http.Client
}

type queryResponse struct {
	Status string `json:"status"`
	Error  string `json:"error"`
	Data   struct {
		Result []struct {
			Value [2]any `json:"value"`
		} `json:"result"`
	} `json:"data"`
}

func (p Prometheus) Scalar(ctx context.Context, query string) (float64, error) {
	endpoint := p.URL + "/api/v1/query?" + url.Values{"query": {query}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	resp, err := p.Client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("query prometheus: %w", err)
	}
	defer resp.Body.Close()
	var body queryResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return 0, fmt.Errorf("decode prometheus response: %w", err)
	}
	return firstValue(body)
}

func firstValue(body queryResponse) (float64, error) {
	if body.Status != "success" {
		return 0, fmt.Errorf("prometheus query failed: %s", body.Error)
	}
	if len(body.Data.Result) == 0 {
		return 0, nil
	}
	raw, _ := body.Data.Result[0].Value[1].(string)
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, nil
	}
	return value, nil
}

type Querier interface {
	Scalar(ctx context.Context, query string) (float64, error)
}

type Meter struct {
	Prom Querier
}

func (m Meter) Measure(ctx context.Context, target string, window time.Duration) (Sample, error) {
	queries := trafficQueries(target, window)
	values := make([]float64, len(queries))
	for i, query := range queries {
		value, err := m.Prom.Scalar(ctx, query)
		if err != nil {
			return Sample{}, err
		}
		values[i] = value
	}
	return Sample{
		Requests:   values[0],
		ErrorRatio: values[1],
		P95:        time.Duration(values[2] * float64(time.Second)),
	}, nil
}

func trafficQueries(target string, window time.Duration) []string {
	selector := fmt.Sprintf(`service=%q`, target)
	span := fmt.Sprintf("%ds", int(window.Seconds()))
	return []string{
		fmt.Sprintf(`sum(increase(traefik_service_requests_total{%s}[%s]))`, selector, span),
		fmt.Sprintf(`sum(rate(traefik_service_requests_total{%s,code=~"5.."}[%s])) / sum(rate(traefik_service_requests_total{%s}[%s]))`, selector, span, selector, span),
		fmt.Sprintf(`histogram_quantile(0.95, sum by (le) (rate(traefik_service_request_duration_seconds_bucket{%s}[%s])))`, selector, span),
	}
}
