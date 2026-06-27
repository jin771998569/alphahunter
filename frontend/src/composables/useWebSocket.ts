import { onBeforeUnmount, ref } from 'vue'

/** 通用 WebSocket 封装。Phase 2 起 `/ws/market` 等连接用。 */
export function useWebSocket(url: () => string) {
  const connected = ref(false)
  const lastMessage = ref<unknown>(null)
  let ws: WebSocket | null = null

  function connect() {
    ws = new WebSocket(url())
    ws.onopen = () => {
      connected.value = true
    }
    ws.onclose = () => {
      connected.value = false
    }
    ws.onerror = () => {
      connected.value = false
    }
    ws.onmessage = (ev) => {
      try {
        lastMessage.value = JSON.parse(ev.data)
      } catch {
        lastMessage.value = ev.data
      }
    }
  }

  function close() {
    ws?.close()
    ws = null
  }

  onBeforeUnmount(close)

  return { connected, lastMessage, connect, close }
}
