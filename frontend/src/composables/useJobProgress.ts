import { onBeforeUnmount, ref } from 'vue'
import type { JobProgressEvent } from '@/api/backtest'

/**
 * useJobProgress — Phase G22.7.b
 *
 * Vue 3 composable that manages a single WebSocket connection to
 * the G22.7 /ws/job endpoint and exposes a rolling event buffer
 * + per-job latest snapshot. Designed for the /backtest page to
 * show real-time progress after submitting a /backtest/async-run.
 *
 * Wire model (mirrors the server's wshub.JobHub):
 *
 *   client → {"action": "subscribe",   "job_ids": [123, 456]}
 *   client → {"action": "unsubscribe", "job_ids": [123]}
 *   client → {"action": "ping"}
 *   server → {"type": "subscribed",   "data": ["123","456"]}
 *   server → {"type": "unsubscribed", "data": ["123"]}
 *   server → {"type": "pong"}
 *   server → {"type": "error",        "message": "..."}
 *   server → {"type": "job_progress",
 *             "code": "123",
 *             "data": { job_id, kind, status, progress, message, ts }}
 *
 * Connection lifecycle:
 *   - connect() opens the socket; auto-cleans any prior socket
 *   - onclose / onerror trigger reconnectWithBackoff() — 500ms
 *     → 1s → 2s → 5s cap, 8 attempts before giving up
 *   - close() (on unmount) cancels pending reconnect
 *
 * Graceful degradation: if the WS can't connect after all
 * retries, `connected` stays false and the caller is expected
 * to fall back to HTTP polling. The composable never throws
 * on connection failure — it logs once and stays silent.
 *
 * Usage:
 *   const { connected, latestFor, subscribe, close } = useJobProgress({
 *     url: () => `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws/job`,
 *   })
 *   subscribe([runId])  // emits events; latestFor(runId) is the latest
 */

export interface UseJobProgressOptions {
  /** Factory returning the WS URL. Called on every (re)connect so
   *  the URL can be parameterized at runtime if needed. */
  url: () => string
  /** Max events kept in the rolling buffer. Older events are
   *  dropped FIFO once the buffer is full. Default 50 — enough
   *  for a single backtest's 4-emit lifecycle plus headroom for
   *  future cron-job events. */
  bufferSize?: number
  /** Max reconnect attempts before giving up. Default 8
   *  (500ms+1s+2s+2s+5s*4 ≈ 25s total). */
  maxReconnectAttempts?: number
}

interface InternalState {
  ws: WebSocket | null
  reconnectAttempts: number
  reconnectTimeoutId: ReturnType<typeof setTimeout> | null
  closed: boolean
  // jobIds we've asked the server to subscribe to. Re-sent on
  // every (re)connect so a dropped socket doesn't lose state.
  pendingSubs: Set<number>
}

export function useJobProgress(opts: UseJobProgressOptions) {
  const bufferSize = opts.bufferSize ?? 50
  const maxReconnectAttempts = opts.maxReconnectAttempts ?? 8

  const connected = ref(false)
  const events = ref<JobProgressEvent[]>([])
  // latestFor is the convenience accessor: latest event per
  // job_id. Reactive — `latestFor(123).value.status` updates
  // when a new event for job 123 arrives.
  const latestFor = (jobId: number) => {
    for (let i = events.value.length - 1; i >= 0; i--) {
      if (events.value[i].job_id === jobId) return events.value[i]
    }
    return null
  }
  const lastError = ref<string | null>(null)

  const state: InternalState = {
    ws: null,
    reconnectAttempts: 0,
    reconnectTimeoutId: null,
    closed: false,
    pendingSubs: new Set(),
  }

  function send(payload: Record<string, unknown>) {
    if (!state.ws || state.ws.readyState !== WebSocket.OPEN) return false
    state.ws.send(JSON.stringify(payload))
    return true
  }

  function bufferEvent(ev: JobProgressEvent) {
    events.value = [...events.value, ev]
    if (events.value.length > bufferSize) {
      events.value = events.value.slice(events.value.length - bufferSize)
    }
  }

  function connect() {
    if (state.closed) return
    if (state.ws && state.ws.readyState !== WebSocket.CLOSED) {
      // Already connected or connecting.
      return
    }
    let url: string
    try {
      url = opts.url()
    } catch (e) {
      lastError.value = `bad url: ${(e as Error).message}`
      return
    }
    let ws: WebSocket
    try {
      ws = new WebSocket(url)
    } catch (e) {
      // Some browsers throw synchronously on a malformed URL.
      lastError.value = `ws construct: ${(e as Error).message}`
      return
    }
    state.ws = ws
    state.reconnectAttempts = 0

    ws.onopen = () => {
      connected.value = true
      lastError.value = null
      // Re-subscribe to any job_ids the caller previously
      // subscribed to — a reconnect shouldn't drop them.
      if (state.pendingSubs.size > 0) {
        send({ action: 'subscribe', job_ids: [...state.pendingSubs] })
      }
    }
    ws.onclose = () => {
      connected.value = false
      state.ws = null
      if (state.closed) return
      scheduleReconnect()
    }
    ws.onerror = () => {
      // Browsers expose very little in onerror — usually just an
      // event with no useful detail. We log the connection
      // failure in onclose instead. Keep onerror a no-op so
      // we don't spam.
    }
    ws.onmessage = (ev) => {
      let parsed: unknown
      try {
        parsed = JSON.parse(ev.data)
      } catch {
        // Malformed frame — drop silently. Server's encoder
        // never emits invalid JSON, so a parse failure means
        // a broken proxy or client corruption.
        return
      }
      if (!parsed || typeof parsed !== 'object') return
      const msg = parsed as Record<string, unknown>
      if (msg.type === 'job_progress' && msg.data && typeof msg.data === 'object') {
        const data = msg.data as Record<string, unknown>
        // Validate the shape. The server enforces this contract
        // but defensive parsing protects against proxy rewrites
        // or version mismatches.
        if (
          typeof data.job_id === 'number' &&
          typeof data.kind === 'string' &&
          typeof data.status === 'string' &&
          typeof data.progress === 'number'
        ) {
          bufferEvent({
            job_id: data.job_id,
            kind: data.kind,
            status: data.status,
            progress: data.progress,
            message: typeof data.message === 'string' ? data.message : '',
            ts: typeof data.ts === 'string' ? data.ts : new Date().toISOString(),
          })
        }
      }
      // Other types (subscribed / unsubscribed / pong / error)
      // are absorbed silently — the composable doesn't surface
      // them. Callers that need the ack can use a future
      // "ack" callback; today the subscribe call is fire-and-
      // forget from the caller's perspective.
    }
  }

  function scheduleReconnect() {
    if (state.closed) return
    if (state.reconnectAttempts >= maxReconnectAttempts) {
      lastError.value = 'ws reconnect exhausted'
      return
    }
    state.reconnectAttempts += 1
    // 500ms, 1s, 2s, 2s, 5s, 5s, 5s, 5s — 8 attempts total
    const delays = [500, 1000, 2000, 2000, 5000, 5000, 5000, 5000]
    const delay = delays[Math.min(state.reconnectAttempts - 1, delays.length - 1)]
    state.reconnectTimeoutId = setTimeout(() => {
      state.reconnectTimeoutId = null
      connect()
    }, delay)
  }

  function subscribe(jobIds: number[]) {
    const cleaned = jobIds.filter((id) => Number.isFinite(id) && id > 0)
    if (cleaned.length === 0) return
    for (const id of cleaned) state.pendingSubs.add(id)
    send({ action: 'subscribe', job_ids: cleaned })
  }

  function unsubscribe(jobIds: number[]) {
    const cleaned = jobIds.filter((id) => Number.isFinite(id) && id > 0)
    if (cleaned.length === 0) return
    for (const id of cleaned) state.pendingSubs.delete(id)
    send({ action: 'unsubscribe', job_ids: cleaned })
  }

  function close() {
    state.closed = true
    if (state.reconnectTimeoutId != null) {
      clearTimeout(state.reconnectTimeoutId)
      state.reconnectTimeoutId = null
    }
    if (state.ws && state.ws.readyState !== WebSocket.CLOSED) {
      try {
        state.ws.close()
      } catch {
        // ignore
      }
    }
    state.ws = null
    connected.value = false
  }

  onBeforeUnmount(close)

  // Auto-connect on first use. The caller doesn't have to call
  // connect() manually — it's the natural lifecycle.
  connect()

  return {
    connected,
    events,
    latestFor,
    lastError,
    subscribe,
    unsubscribe,
    close,
  }
}
