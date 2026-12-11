// Package monitoring serves the Monitoring UI (P-108): a thin, read-only
// proxy over Prometheus (operational metrics from P-070) and Alertmanager
// (alerts from P-072). It runs fixed, parameterized queries — the browser
// never talks to Prometheus/Alertmanager directly and cannot submit
// arbitrary PromQL. Metrics themselves are emitted by the prediction module
// (P-070); Grafana dashboards are provisioned separately (P-071, not served
// through this package — the UI just deep-links to them).
package monitoring
