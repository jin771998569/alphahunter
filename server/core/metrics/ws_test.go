package metrics_test

import (
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"alphahunter/core/metrics"
)

// resetWSMetrics clears all WS counter state so a test starts from
// a known zero. Mirrors resetJobMetrics above; the WS series are
// all CounterVec so Reset() walks the entire label set.
func resetWSMetrics() {
	metrics.WSConnectionsTotal.Reset()
	metrics.WSMessagesTotal.Reset()
	metrics.WSDroppedTotal.Reset()
}

// TestRecordWSConnection_AllOps verifies the three connection
// lifecycle ops all increment the right counter. We don't compare
// against testutil's "all values across label" because the metric
// is a flat counter with one label dimension.
func TestRecordWSConnection_AllOps(t *testing.T) {
	resetWSMetrics()

	metrics.RecordWSConnection("open")
	metrics.RecordWSConnection("open")
	metrics.RecordWSConnection("close")
	metrics.RecordWSConnection("drop")

	if got := testutil.ToFloat64(
		metrics.WSConnectionsTotal.WithLabelValues("open"),
	); got != 2 {
		t.Errorf("ws_connections_total{op=open} = %v, want 2", got)
	}
	if got := testutil.ToFloat64(
		metrics.WSConnectionsTotal.WithLabelValues("close"),
	); got != 1 {
		t.Errorf("ws_connections_total{op=close} = %v, want 1", got)
	}
	if got := testutil.ToFloat64(
		metrics.WSConnectionsTotal.WithLabelValues("drop"),
	); got != 1 {
		t.Errorf("ws_connections_total{op=drop} = %v, want 1", got)
	}
}

// TestRecordWSMessage_DirectionAndKind verifies the message
// counter discriminates by both direction (in/out) and kind
// (quote / error / control / other). The helper collapses
// unknown kinds to "other" so a stray label value can't appear.
func TestRecordWSMessage_DirectionAndKind(t *testing.T) {
	resetWSMetrics()

	metrics.RecordWSMessage("out", "quote")
	metrics.RecordWSMessage("out", "quote")
	metrics.RecordWSMessage("in", "control")
	metrics.RecordWSMessage("in", "other")    // explicit
	metrics.RecordWSMessage("out", "garbage") // → other

	if got := testutil.ToFloat64(
		metrics.WSMessagesTotal.WithLabelValues("out", "quote"),
	); got != 2 {
		t.Errorf("ws_messages_total{direction=out,kind=quote} = %v, want 2", got)
	}
	if got := testutil.ToFloat64(
		metrics.WSMessagesTotal.WithLabelValues("in", "control"),
	); got != 1 {
		t.Errorf("ws_messages_total{direction=in,kind=control} = %v, want 1", got)
	}
	// "garbage" should have been coerced to "other" — both
	// the explicit and the coerced call land in the same
	// series, totaling 2.
	if got := testutil.ToFloat64(
		metrics.WSMessagesTotal.WithLabelValues("in", "other"),
	); got != 1 {
		t.Errorf("ws_messages_total{direction=in,kind=other} (explicit) = %v, want 1", got)
	}
	if got := testutil.ToFloat64(
		metrics.WSMessagesTotal.WithLabelValues("out", "other"),
	); got != 1 {
		t.Errorf("ws_messages_total{direction=out,kind=other} (coerced) = %v, want 1", got)
	}
	// And critically: the stray "garbage" label value must NOT
	// have created its own series.
	if got := testutil.ToFloat64(
		metrics.WSMessagesTotal.WithLabelValues("out", "garbage"),
	); got != 0 {
		t.Errorf("ws_messages_total{direction=out,kind=garbage} = %v, want 0 (unrecognized kinds must collapse)", got)
	}
}

// TestRecordWSDrop_ReasonsAndCoercion verifies the drop counter
// discriminates by reason and coerces unknown reasons to "other".
func TestRecordWSDrop_ReasonsAndCoercion(t *testing.T) {
	resetWSMetrics()

	metrics.RecordWSDrop("register")
	metrics.RecordWSDrop("broadcast")
	metrics.RecordWSDrop("slow_client")
	metrics.RecordWSDrop("mystery_reason") // → other

	if got := testutil.ToFloat64(
		metrics.WSDroppedTotal.WithLabelValues("register"),
	); got != 1 {
		t.Errorf("ws_dropped_total{reason=register} = %v, want 1", got)
	}
	if got := testutil.ToFloat64(
		metrics.WSDroppedTotal.WithLabelValues("broadcast"),
	); got != 1 {
		t.Errorf("ws_dropped_total{reason=broadcast} = %v, want 1", got)
	}
	if got := testutil.ToFloat64(
		metrics.WSDroppedTotal.WithLabelValues("slow_client"),
	); got != 1 {
		t.Errorf("ws_dropped_total{reason=slow_client} = %v, want 1", got)
	}
	if got := testutil.ToFloat64(
		metrics.WSDroppedTotal.WithLabelValues("other"),
	); got != 1 {
		t.Errorf("ws_dropped_total{reason=other} (coerced) = %v, want 1", got)
	}
	if got := testutil.ToFloat64(
		metrics.WSDroppedTotal.WithLabelValues("mystery_reason"),
	); got != 0 {
		t.Errorf("unknown reason must not create its own series, got %v", got)
	}
}

// TestWSMetrics_AppearInScrapeOutput is the end-to-end guard:
// after the record helpers run, the three metric names and
// their TYPE preambles must show up in /metrics.
func TestWSMetrics_AppearInScrapeOutput(t *testing.T) {
	resetWSMetrics()
	metrics.RecordWSConnection("open")
	metrics.RecordWSMessage("out", "quote")
	metrics.RecordWSDrop("broadcast")

	body := scrapeBody(t)

	mustContain := []string{
		"ws_connections_total",
		"ws_messages_total",
		"ws_dropped_total",
	}
	for _, name := range mustContain {
		if !strings.Contains(body, name) {
			t.Errorf("/metrics payload missing %q (first 200 chars): %s",
				name, firstLines(body))
		}
	}
	if !strings.Contains(body, "# TYPE ws_connections_total counter") {
		t.Errorf("ws_connections_total should be a counter")
	}
	if !strings.Contains(body, "# TYPE ws_messages_total counter") {
		t.Errorf("ws_messages_total should be a counter")
	}
	if !strings.Contains(body, "# TYPE ws_dropped_total counter") {
		t.Errorf("ws_dropped_total should be a counter")
	}
}

// TestWSMetrics_LabelCardinalityDiscipline guards against
// accidentally introducing high-cardinality labels (e.g.
// ts_code, conn_id, raw msg body) to the WS metrics.
func TestWSMetrics_LabelCardinalityDiscipline(t *testing.T) {
	allowed := map[string][]string{
		"ws_connections_total": {"op"},
		"ws_messages_total":    {"direction", "kind"},
		"ws_dropped_total":     {"reason"},
	}

	resetWSMetrics()
	metrics.RecordWSConnection("open")
	metrics.RecordWSMessage("out", "quote")
	metrics.RecordWSDrop("broadcast")
	body := scrapeBody(t)

	seen := map[string]map[string]bool{}
	for _, line := range strings.Split(body, "\n") {
		if !strings.HasPrefix(line, "ws_") {
			continue
		}
		if strings.HasPrefix(line, "# ") {
			continue
		}
		open := strings.Index(line, "{")
		close := strings.Index(line, "}")
		if open == -1 || close == -1 || close < open {
			continue
		}
		name := line[:open]
		labels := line[open+1 : close]
		want, ok := allowed[name]
		if !ok {
			continue
		}
		present := map[string]bool{}
		for _, kv := range strings.Split(labels, ",") {
			parts := strings.SplitN(kv, "=", 2)
			if len(parts) != 2 {
				continue
			}
			present[parts[0]] = true
		}
		for _, l := range want {
			if !present[l] {
				t.Errorf("metric %q missing required label %q (line: %s)", name, l, line)
			}
		}
		if len(present) != len(want) {
			t.Errorf("metric %q has extra labels: got %v, allowed %v (line: %s)",
				name, present, want, line)
		}
		if seen[name] == nil {
			seen[name] = map[string]bool{}
		}
		seen[name][labels] = true
	}
	for name := range allowed {
		if len(seen[name]) == 0 {
			t.Errorf("metric %q has no series in /metrics output", name)
		}
	}
}

// TestWSMetrics_HubWiring_RegisterAndBroadcast is intentionally
// in a separate file (wshub/hub_metrics_test.go) because it
// needs access to the unexported Client struct fields to
// construct a fake client without a real WebSocket connection.
