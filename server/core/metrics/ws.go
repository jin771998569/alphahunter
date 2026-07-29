package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
)

// WebSocket hub metrics (Phase G13.6.4a).
//
// Exposed series:
//
//	ws_connections_total  counter {op}      op ∈ open | close | drop
//	ws_messages_total     counter {direction, kind}
//	                                          direction ∈ in | out
//	                                          kind ∈ quote | error | control |
//	                                                 job_progress | other
//	ws_dropped_total      counter {reason}  reason ∈ register | unregister |
//	                                          subscribe | unsubscribe |
//	                                          broadcast | slow_client
//
// Why three series and not a derived "current connections" gauge:
// we deliberately do NOT track a `ws_connections` gauge. The current
// open count is derivable in PromQL as
//
//	sum(ws_connections_total{op="open"})
//	  - sum(ws_connections_total{op="close"})
//	  - sum(ws_connections_total{op="drop"})
//
// and avoiding a gauge side-step keeps the metrics package free of
// ticker goroutines and Hub references (we don't have a Hub at init
// time; pulling it in would be a circular dependency from
// core/metrics → core/wshub).
//
// Cardinality: op / direction / kind / reason are all fixed enums
// (3 / 2 / 5 / 6 values respectively), so the worst-case series
// count is ~3 + 10 + 6 = 19 — well within budget. ts_code and
// job_id are intentionally NOT labels (a full A-share watch list
// would be ~5k series per kind; a backtest row id stream would
// grow unbounded across days — killing the TSDB either way).
// G22.7 added "job_progress" kind for the per-job progress hub; it
// reuses the same counter (only the kind value differs).
var (
	// WSConnectionsTotal counts the connection lifecycle events
	// observed by the hub. "open" is incremented on a successful
	// Register, "close" on a successful Unregister (or a ReadPump
	// defer that ends the connection), and "drop" when the hub
	// itself kicked the client off (slow send buffer overflow
	// during fanout — see Hub.fanout).
	WSConnectionsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "ws_connections_total",
			Help: "Cumulative WebSocket connection lifecycle events: open / close / drop.",
		},
		[]string{"op"},
	)

	// WSMessagesTotal counts messages flowing through the hub.
	//
	//   - direction="in"   — frames ReadPump received from the
	//     client (the browser). kind=control is for "ping"/"pong"
	//     framing, kind=other is anything we don't recognize
	//     ("subscribe"/"unsubscribe" arrive as kind=other today;
	//     we don't split them out yet because no dashboard cares).
	//   - direction="out"  — frames the hub sent to the client.
	//     kind=quote is the dominant case (one per QuoteRealtime
	//     snapshot per subscribed client); kind=error covers
	//     {"type":"error",...} replies; kind=control covers pings.
	WSMessagesTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "ws_messages_total",
			Help: "Cumulative WebSocket messages, partitioned by direction (in/out) and kind.",
		},
		[]string{"direction", "kind"},
	)

	// WSDroppedTotal counts events the hub had to discard because
	// of back-pressure. The reason label lets dashboards /
	// alerts distinguish "broadcast runloop was jammed" from
	// "a specific client was too slow" — they're very different
	// failure modes.
	//
	//   - register / unregister / subscribe / unsubscribe / broadcast
	//     come from the matching Hub methods' non-blocking
	//     send path (channel buffer full → drop).
	//   - slow_client comes from Hub.fanout when c.send is full
	//     for a specific subscribed client.
	WSDroppedTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "ws_dropped_total",
			Help: "Cumulative WebSocket events dropped due to back-pressure, partitioned by reason.",
		},
		[]string{"reason"},
	)
)

func init() {
	Registry.MustRegister(
		WSConnectionsTotal,
		WSMessagesTotal,
		WSDroppedTotal,
	)
}

// RecordWSConnection is the entry point for hub connection
// lifecycle events. op must be one of "open" / "close" / "drop" —
// the caller decides which one based on whether the event was
// intentional (close) vs the hub kicking the client off (drop).
//
// The hub's existing Stats().Dropped counter (atomic.Int64) is
// still incremented separately for backward compatibility with
// /api/v1/ws/stats; this metric gives dashboards a per-reason
// breakdown.
func RecordWSConnection(op string) {
	WSConnectionsTotal.WithLabelValues(op).Inc()
}

// RecordWSMessage is the entry point for message flow. direction
// is "in" or "out"; kind is "quote" / "error" / "control" /
// "job_progress" / "other". Unknown kind values fall through to
// "other" so a programming error in the caller doesn't silently
// drop the counter increment.
func RecordWSMessage(direction, kind string) {
	switch kind {
	case "quote", "error", "control", "job_progress":
		// pass
	default:
		kind = "other"
	}
	WSMessagesTotal.WithLabelValues(direction, kind).Inc()
}

// RecordWSDrop is the entry point for back-pressure drops.
// reason must be one of the documented enums; unknown values
// collapse to "other" for the same reason as above.
func RecordWSDrop(reason string) {
	switch reason {
	case "register", "unregister", "subscribe", "unsubscribe",
		"broadcast", "slow_client":
		// pass
	default:
		reason = "other"
	}
	WSDroppedTotal.WithLabelValues(reason).Inc()
}
