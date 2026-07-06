package v1

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"go.uber.org/zap"

	"alphahunter/core/wshub"
	"alphahunter/global"
)

// upgrader is the shared gorilla upgrader for /api/v1/ws/market.
//
// CheckOrigin always returns true. This is a single-user personal
// app; the dashboard calls into the same origin so the browser's
// same-origin check is sufficient. If we ever ship a multi-tenant
// deployment we'd plug an Origin allowlist here.
var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

// MakeMarketWSHandler returns a gin.HandlerFunc that upgrades the
// HTTP request to WebSocket, registers the new client with hub, and
// runs ReadPump + WritePump until the connection dies.
//
// Why a factory and not a free function: tests need to inject a
// non-global hub; the router also benefits from being able to fail
// fast at boot if the hub is nil. Production router registration is
// `apiV1.GET("/ws/market", v1.MakeMarketWSHandler(global.AH_WS_HUB))`
// — wired up in commit 2 of Phase G13.2.
func MakeMarketWSHandler(hub *wshub.Hub) gin.HandlerFunc {
	if hub == nil {
		// Return a handler that always 503s. This way a nil hub
		// at boot doesn't panic; the route is just useless until
		// someone fixes the wiring.
		return func(c *gin.Context) {
			c.JSON(http.StatusServiceUnavailable,
				gin.H{"error": "ws hub not initialized"})
		}
	}
	return func(c *gin.Context) {
		conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			// Upgrade already writes an HTTP error response on
			// failure, so we don't need to do anything else. Just
			// log and let the request finish.
			if global.AH_LOG != nil {
				global.AH_LOG.Warn("ws upgrade failed", zap.Error(err))
			}
			return
		}
		client := wshub.NewClient(hub, conn)
		client.SetMeta("remote", c.Request.RemoteAddr)
		hub.Register(client)

		// WritePump runs in its own goroutine; ReadPump blocks until
		// the connection dies, after which its defer unregisters +
		// closes the client. We start WritePump first so an
		// immediately-broken client still has a chance to clean up
		// before ReadPump's defer runs.
		go client.WritePump()
		client.ReadPump(func(cl *wshub.Client, msg wshub.ClientMessage) {
			handleClientMessage(cl, msg)
		})
	}
}

// MakeWSStatsHandler returns a tiny diagnostics endpoint for the
// in-memory hub. It is intentionally read-only; operational control
// stays in config + process lifecycle.
func MakeWSStatsHandler(hub *wshub.Hub) gin.HandlerFunc {
	return func(c *gin.Context) {
		if hub == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "ws hub not initialized"})
			return
		}
		c.JSON(http.StatusOK, hub.Stats())
	}
}

// handleClientMessage routes a parsed ClientMessage to the right hub
// operation. Unknown actions get an {"type":"error"} frame back so
// the browser console shows a useful message.
//
// Codes are normalized via ValidateTsCode so we don't let garbage
// into the subs map (and so the upstream fetcher sees valid codes
// only — see jobs/quote_push.go).
func handleClientMessage(c *wshub.Client, msg wshub.ClientMessage) {
	switch msg.Action {
	case "subscribe":
		codes, bad := filterCodes(msg.Codes)
		if len(bad) > 0 {
			c.SendError("invalid codes: " + joinCodes(bad))
		}
		if len(codes) > 0 {
			c.Hub().Subscribe(c, codes)
			c.SendServerMessage(wshub.ServerMessage{Type: "subscribed", Data: codes})
		}
	case "unsubscribe":
		codes, _ := filterCodes(msg.Codes)
		if len(codes) > 0 {
			c.Hub().Unsubscribe(c, codes)
			c.SendServerMessage(wshub.ServerMessage{Type: "unsubscribed", Data: codes})
		}
	case "ping":
		c.SendServerMessage(wshub.ServerMessage{Type: "pong"})
	default:
		c.SendError("unknown action: " + msg.Action)
	}
}
