package monitoring

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// AlertmanagerClient lists active alerts from the Alertmanager v2 API
// (P-072). Like PrometheusClient, it exposes no arbitrary query surface —
// the only parameter is an optional deployment_id label filter.
type AlertmanagerClient struct {
	baseURL string
	client  *http.Client
}

// NewAlertmanagerClient builds a client against baseURL (e.g.
// http://localhost:9093). An empty baseURL is valid — ListAlerts then
// returns ErrMonitoringUnavailable instead of attempting a request.
func NewAlertmanagerClient(baseURL string) *AlertmanagerClient {
	return &AlertmanagerClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  &http.Client{Timeout: 10 * time.Second},
	}
}

type amAlert struct {
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`
	StartsAt    time.Time         `json:"startsAt"`
	Status      struct {
		State string `json:"state"`
	} `json:"status"`
	Fingerprint string `json:"fingerprint"`
}

// ListAlerts returns currently active, unsilenced, uninhibited alerts.
// deploymentID scopes to one deployment's `deployment_id` label; empty
// returns every active alert (used by the top-level Monitoring page).
func (c *AlertmanagerClient) ListAlerts(ctx context.Context, deploymentID string) ([]Alert, error) {
	if c.baseURL == "" {
		return nil, ErrMonitoringUnavailable
	}
	q := url.Values{}
	q.Set("active", "true")
	q.Set("silenced", "false")
	q.Set("inhibited", "false")
	if deploymentID != "" {
		q.Set("filter", fmt.Sprintf(`deployment_id="%s"`, deploymentID))
	}

	reqURL := c.baseURL + "/api/v2/alerts?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("monitoring: call alertmanager: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("alertmanager returned status %d: %s", resp.StatusCode, string(body))
	}
	var raw []amAlert
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("monitoring: decode alertmanager response: %w", err)
	}

	alerts := make([]Alert, 0, len(raw))
	for _, a := range raw {
		alerts = append(alerts, Alert{
			Fingerprint:  a.Fingerprint,
			Name:         a.Labels["alertname"],
			Severity:     a.Labels["severity"],
			DeploymentID: a.Labels["deployment_id"],
			State:        a.Status.State,
			Summary:      a.Annotations["summary"],
			StartsAt:     a.StartsAt,
		})
	}
	return alerts, nil
}
