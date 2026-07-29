import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest'
import { defineComponent, h, nextTick } from 'vue'
import { mount } from '@vue/test-utils'
import { useJobProgress } from '@/composables/useJobProgress'
import type { JobProgressEvent } from '@/api/backtest'

/**
 * useJobProgress — Phase G22.7.b unit tests.
 *
 * The composable wraps a raw WebSocket; we mock the global
 * WebSocket constructor with a controllable fake so tests can
 * simulate connect / message / close / reconnect sequences
 * without a real server.
 */

class FakeWebSocket {
  static instances: FakeWebSocket[] = []
  static OPEN = 1
  static CONNECTING = 0
  static CLOSING = 2
  static CLOSED = 3

  url: string
  readyState = FakeWebSocket.CONNECTING
  onopen: ((ev: Event) => void) | null = null
  onclose: ((ev: Event) => void) | null = null
  onerror: ((ev: Event) => void) | null = null
  onmessage: ((ev: MessageEvent) => void) | null = null
  sentFrames: string[] = []

  constructor(url: string) {
    this.url = url
    FakeWebSocket.instances.push(this)
  }
  send(payload: string) {
    this.sentFrames.push(payload)
  }
  close() {
    this.readyState = FakeWebSocket.CLOSED
    this.onclose?.(new Event('close'))
  }
  // Test helpers (not on the real interface):
  _open() {
    this.readyState = FakeWebSocket.OPEN
    this.onopen?.(new Event('open'))
  }
  _message(payload: unknown) {
    this.onmessage?.(new MessageEvent('message', { data: JSON.stringify(payload) }))
  }
  _drop() {
    // Simulate abnormal close.
    this.readyState = FakeWebSocket.CLOSED
    this.onclose?.(new Event('close'))
  }
}

let originalWS: typeof WebSocket

beforeEach(() => {
  originalWS = globalThis.WebSocket
  globalThis.WebSocket = FakeWebSocket as unknown as typeof WebSocket
  FakeWebSocket.instances = []
  vi.useFakeTimers()
})

afterEach(() => {
  globalThis.WebSocket = originalWS
  vi.useRealTimers()
  vi.restoreAllMocks()
})

function mountWithUrl<T>(_url: string, factory: () => T) {
  return mount(
    defineComponent({
      setup() {
        return { result: factory() }
      },
      render() {
        return h('div')
      },
    }),
  )
}

describe('useJobProgress', () => {
  it('connects to the provided URL on first use', () => {
    mountWithUrl('ws://test/ws/job', () =>
      useJobProgress({ url: () => 'ws://test/ws/job' }),
    )
    expect(FakeWebSocket.instances).toHaveLength(1)
    expect(FakeWebSocket.instances[0].url).toBe('ws://test/ws/job')
  })

  it('reports connected=true after onopen', async () => {
    const wrapper = mountWithUrl('ws://test/ws/job', () =>
      useJobProgress({ url: () => 'ws://test/ws/job' }),
    )
    const { connected } = (wrapper.vm as any).result
    expect(connected.value).toBe(false)
    FakeWebSocket.instances[0]._open()
    await nextTick()
    expect(connected.value).toBe(true)
  })

  it('buffers a job_progress event into events ref', async () => {
    const wrapper = mountWithUrl('ws://test/ws/job', () =>
      useJobProgress({ url: () => 'ws://test/ws/job' }),
    )
    const { events } = (wrapper.vm as any).result
    FakeWebSocket.instances[0]._open()
    FakeWebSocket.instances[0]._message({
      type: 'job_progress',
      code: '123',
      data: {
        job_id: 123,
        kind: 'backtest',
        status: 'running',
        progress: 0.5,
        message: 'kline fetched',
        ts: '2026-07-29T15:00:00+08:00',
      },
    })
    await nextTick()
    expect(events.value).toHaveLength(1)
    expect(events.value[0]).toMatchObject({
      job_id: 123,
      kind: 'backtest',
      status: 'running',
      progress: 0.5,
      message: 'kline fetched',
    })
  })

  it('latestFor returns the most recent event per job_id', async () => {
    const wrapper = mountWithUrl('ws://test/ws/job', () =>
      useJobProgress({ url: () => 'ws://test/ws/job' }),
    )
    const { latestFor } = (wrapper.vm as any).result
    FakeWebSocket.instances[0]._open()
    FakeWebSocket.instances[0]._message({
      type: 'job_progress',
      data: { job_id: 1, kind: 'backtest', status: 'running', progress: 0.0, message: 'started', ts: 't1' },
    })
    FakeWebSocket.instances[0]._message({
      type: 'job_progress',
      data: { job_id: 1, kind: 'backtest', status: 'success', progress: 1.0, message: 'done', ts: 't2' },
    })
    await nextTick()
    const latest = latestFor(1)
    expect(latest).not.toBeNull()
    expect(latest.status).toBe('success')
    expect(latest.progress).toBe(1.0)
    expect(latestFor(999)).toBeNull()
  })

  it('subscribe sends the right wire frame', async () => {
    const wrapper = mountWithUrl('ws://test/ws/job', () =>
      useJobProgress({ url: () => 'ws://test/ws/job' }),
    )
    const { subscribe } = (wrapper.vm as any).result
    FakeWebSocket.instances[0]._open()
    await nextTick()
    subscribe([42, 43])
    expect(FakeWebSocket.instances[0].sentFrames).toHaveLength(1)
    const sent = JSON.parse(FakeWebSocket.instances[0].sentFrames[0])
    expect(sent).toEqual({ action: 'subscribe', job_ids: [42, 43] })
  })

  it('subscribe skips 0 and negative job_ids', async () => {
    const wrapper = mountWithUrl('ws://test/ws/job', () =>
      useJobProgress({ url: () => 'ws://test/ws/job' }),
    )
    const { subscribe } = (wrapper.vm as any).result
    FakeWebSocket.instances[0]._open()
    await nextTick()
    subscribe([0, 5, -1, 7])
    expect(FakeWebSocket.instances[0].sentFrames).toHaveLength(1)
    const sent = JSON.parse(FakeWebSocket.instances[0].sentFrames[0])
    expect(sent.job_ids).toEqual([5, 7])
  })

  it('unsubscribe sends the right wire frame', async () => {
    const wrapper = mountWithUrl('ws://test/ws/job', () =>
      useJobProgress({ url: () => 'ws://test/ws/job' }),
    )
    const { subscribe, unsubscribe } = (wrapper.vm as any).result
    FakeWebSocket.instances[0]._open()
    await nextTick()
    subscribe([1, 2])
    unsubscribe([1])
    const lastSent = JSON.parse(FakeWebSocket.instances[0].sentFrames.at(-1)!)
    expect(lastSent).toEqual({ action: 'unsubscribe', job_ids: [1] })
  })

  it('re-sends pending subs after reconnect', async () => {
    const wrapper = mountWithUrl('ws://test/ws/job', () =>
      useJobProgress({ url: () => 'ws://test/ws/job' }),
    )
    const { subscribe } = (wrapper.vm as any).result
    FakeWebSocket.instances[0]._open()
    await nextTick()
    subscribe([99])
    expect(FakeWebSocket.instances[0].sentFrames).toHaveLength(1)

    // Drop the connection.
    FakeWebSocket.instances[0]._drop()
    await nextTick()

    // Advance the fake timer past the first reconnect delay (500ms).
    await vi.advanceTimersByTimeAsync(600)
    await nextTick()

    // The reconnect should have created a second instance.
    expect(FakeWebSocket.instances.length).toBeGreaterThanOrEqual(2)
    FakeWebSocket.instances[1]._open()
    await nextTick()
    const sent = FakeWebSocket.instances[1].sentFrames.map((f) => JSON.parse(f))
    // First frame must be the re-subscribe.
    expect(sent[0]).toEqual({ action: 'subscribe', job_ids: [99] })
  })

  it('drops malformed message frames without throwing', async () => {
    const wrapper = mountWithUrl('ws://test/ws/job', () =>
      useJobProgress({ url: () => 'ws://test/ws/job' }),
    )
    const { events, lastError } = (wrapper.vm as any).result
    FakeWebSocket.instances[0]._open()
    await nextTick()
    // Non-JSON — onmessage should swallow.
    FakeWebSocket.instances[0].onmessage?.(
      new MessageEvent('message', { data: 'not-json{' }),
    )
    // JSON but wrong shape.
    FakeWebSocket.instances[0]._message({ type: 'job_progress', data: { foo: 'bar' } })
    await nextTick()
    expect(events.value).toHaveLength(0)
    expect(lastError.value).toBeNull()
  })

  it('buffer caps at bufferSize and drops oldest', async () => {
    const wrapper = mountWithUrl('ws://test/ws/job', () =>
      useJobProgress({ url: () => 'ws://test/ws/job', bufferSize: 3 }),
    )
    const { events } = (wrapper.vm as any).result
    FakeWebSocket.instances[0]._open()
    await nextTick()
    for (let i = 0; i < 5; i++) {
      FakeWebSocket.instances[0]._message({
        type: 'job_progress',
        data: { job_id: i, kind: 'backtest', status: 'running', progress: 0.5, message: '', ts: `t${i}` },
      })
    }
    await nextTick()
    expect(events.value).toHaveLength(3)
    // FIFO drop — first two are gone, last three remain.
    expect(events.value.map((e: JobProgressEvent) => e.job_id)).toEqual([2, 3, 4])
  })

  it('close() stops the socket and prevents reconnect', async () => {
    const wrapper = mountWithUrl('ws://test/ws/job', () =>
      useJobProgress({ url: () => 'ws://test/ws/job' }),
    )
    const { close, connected } = (wrapper.vm as any).result
    FakeWebSocket.instances[0]._open()
    await nextTick()
    close()
    expect(connected.value).toBe(false)
    // Drop the original — close() should have set state.closed=true,
    // so the onclose handler should NOT schedule a reconnect.
    FakeWebSocket.instances[0]._drop()
    await vi.advanceTimersByTimeAsync(2000)
    await nextTick()
    expect(FakeWebSocket.instances).toHaveLength(1)
  })

  it('non-job_progress server messages are absorbed silently', async () => {
    const wrapper = mountWithUrl('ws://test/ws/job', () =>
      useJobProgress({ url: () => 'ws://test/ws/job' }),
    )
    const { events } = (wrapper.vm as any).result
    FakeWebSocket.instances[0]._open()
    await nextTick()
    FakeWebSocket.instances[0]._message({ type: 'pong' })
    FakeWebSocket.instances[0]._message({ type: 'subscribed', data: ['1'] })
    FakeWebSocket.instances[0]._message({ type: 'error', message: 'oops' })
    await nextTick()
    expect(events.value).toHaveLength(0)
  })
})
