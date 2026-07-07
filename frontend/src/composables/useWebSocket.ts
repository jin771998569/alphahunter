import { onBeforeUnmount, ref } from 'vue'

/** 通用 WebSocket 封装。Phase G13.2 起 `/ws/market` 实时行情用。 */
export function useWebSocket(url: () => string) {
  const connected = ref(false)
  const lastMessage = ref<unknown>(null)
  const lastError = ref<Event | null>(null)
  let ws: WebSocket | null = null

  function connect() {
    close()
    ws = new WebSocket(url())
    ws.onopen = () => {
      connected.value = true
      lastError.value = null
    }
    ws.onclose = () => {
      connected.value = false
    }
    ws.onerror = (ev) => {
      connected.value = false
      lastError.value = ev
    }
    ws.onmessage = (ev) => {
      try {
        lastMessage.value = JSON.parse(ev.data)
      } catch {
        lastMessage.value = ev.data
      }
    }
  }

  function send(payload: string | Record<string, unknown>) {
    if (!ws || ws.readyState !== WebSocket.OPEN) return false
    ws.send(typeof payload === 'string' ? payload : JSON.stringify(payload))
    return true
  }

  function close() {
    if (ws && ws.readyState !== WebSocket.CLOSED) {
      ws.close()
    }
    ws = null
    connected.value = false
  }

  onBeforeUnmount(close)

  return { connected, lastMessage, lastError, connect, send, close }
}
