package v1

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"alphahunter/core/wshub"
	"alphahunter/global"
)

// MakeJobWSHandler returns a gin.HandlerFunc that upgrades the
// HTTP request to WebSocket, registers the new client with the
// job hub, and runs ReadPump + WritePump until the connection
// dies. Mirrors MakeMarketWSHandler (Phase G13.2) but for the
// job-progress channel.
//
// The handler is intentionally thin: protocol parsing lives in
// handleJobClientMessage so the upgrade path can stay a copy of
// the market handler with no business logic.
func MakeJobWSHandler(hub *wshub.JobHub) gin.HandlerFunc {
	if hub == nil {
		// Same nil-hub pattern as MakeMarketWSHandler: return a
		// handler that always 503s so a misconfigured boot
		// doesn't panic.
		return func(c *gin.Context) {
			c.JSON(http.StatusServiceUnavailable,
				gin.H{"error": "job ws hub not initialized"})
		}
	}
	return func(c *gin.Context) {
		conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			if global.AH_LOG != nil {
				global.AH_LOG.Warn("job ws upgrade failed", zap.Error(err))
			}
			return
		}
		client := wshub.NewClient(nil, conn) // hub field unused by JobHub's runloop
		// G22.7: ReadPump's defer calls this closure to unregister
		// from the JobHub. The Client's default closure targets
		// the market hub (nil here → would no-op), so we MUST
		// override or the disconnect path would silently leak.
		client.SetUnregisterFn(func(cl *wshub.Client) { hub.Unregister(cl) })
		client.SetMeta("remote", c.Request.RemoteAddr)
		hub.Register(client)

		// WritePump first so an immediately-broken client still
		// has a chance to clean up before ReadPump's defer runs.
		go client.WritePump()
		client.ReadPump(func(cl *wshub.Client, msg wshub.ClientMessage) {
			handleJobClientMessage(cl, hub, msg)
		})
	}
}

// MakeJobWSStatsHandler returns a tiny diagnostics endpoint for
// the in-memory job hub. Read-only; operational control stays in
// config + process lifecycle.
func MakeJobWSStatsHandler(hub *wshub.JobHub) gin.HandlerFunc {
	return func(c *gin.Context) {
		if hub == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "job ws hub not initialized"})
			return
		}
		c.JSON(http.StatusOK, hub.Stats())
	}
}

// handleJobClientMessage routes a parsed ClientMessage to the
// right JobHub operation. The shape is the same as the market
// handler (action: subscribe / unsubscribe / ping) but the field
// is job_ids (uint64) instead of codes (string).
//
// Unknown actions get an {"type":"error"} frame back so the
// browser console shows a useful message.
func handleJobClientMessage(c *wshub.Client, hub *wshub.JobHub, msg wshub.ClientMessage) {
	switch msg.Action {
	case "subscribe":
		ids := filterJobIDs(msg.JobIDs)
		if bad := len(msg.JobIDs) - len(ids); bad > 0 {
			c.SendError(fmt.Sprintf("ignored %d invalid job_ids (zero)", bad))
		}
		if len(ids) > 0 {
			hub.Subscribe(c, ids)
			c.SendServerMessage(wshub.ServerMessage{
				Type: "subscribed",
				Data: jobIDsToStrings(ids),
			})
		}
	case "unsubscribe":
		ids := filterJobIDs(msg.JobIDs)
		if len(ids) > 0 {
			hub.Unsubscribe(c, ids)
			c.SendServerMessage(wshub.ServerMessage{
				Type: "unsubscribed",
				Data: jobIDsToStrings(ids),
			})
		}
	case "ping":
		c.SendServerMessage(wshub.ServerMessage{Type: "pong"})
	default:
		c.SendError("unknown action: " + msg.Action)
	}
}

// filterJobIDs drops job_id=0 entries (which would otherwise
// collide with the "no routing key" case in the hub). Mirrors
// the hub's own filter — duplicated here so a malformed
// subscribe never even reaches the hub's runloop.
func filterJobIDs(ids []uint64) []uint64 {
	out := make([]uint64, 0, len(ids))
	for _, id := range ids {
		if id == 0 {
			continue
		}
		out = append(out, id)
	}
	return out
}

// jobIDsToStrings converts a slice of uint64 ids to the []string
// form the ServerMessage.Data field expects for the
// "subscribed" / "unsubscribed" responses. The job_id-as-string
// format mirrors the ServerMessage.Code routing key so the
// browser sees the same string everywhere.
func jobIDsToStrings(ids []uint64) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = fmt.Sprintf("%d", id)
	}
	return out
}
