import { get, post } from './http'

// Strategy describes one entry in the agent's strategy registry.
export interface Strategy {
  name: string
  description: string
}

// AgentMessage mirrors llm.ChatMessage — role + content.
export interface AgentMessage {
  role: 'system' | 'user' | 'assistant' | string
  content: string
}

// AgentConversation mirrors model.AgentConversation.
export interface AgentConversation {
  id: number
  ts_code: string
  strategy: string
  messages: string  // JSON-encoded AgentMessage[]
  created_at: string
  updated_at: string
}

export interface ChatRequest {
  strategy: string
  ts_code: string
  message: string
  conversation_id?: number
  provider?: string
}

export interface ChatResponse {
  conversation_id: number
  reply: string
  messages: AgentMessage[]
}

/** GET /api/v1/agent/strategies — list registered strategies. */
export function listStrategies(): Promise<{ items: Strategy[] }> {
  return get<{ items: Strategy[] }>('/v1/agent/strategies')
}

/** POST /api/v1/agent/chat — send a message. */
export function chat(req: ChatRequest): Promise<ChatResponse> {
  return post<ChatResponse>('/v1/agent/chat', req)
}

/** GET /api/v1/agent?ts_code=... — list recent conversations. */
export function listConversations(params: { ts_code?: string; limit?: number } = {}): Promise<{ items: AgentConversation[] }> {
  const q: Record<string, string | number> = {}
  if (params.ts_code) q.ts_code = params.ts_code
  if (params.limit) q.limit = params.limit
  return get<{ items: AgentConversation[] }>('/v1/agent', { params: q })
}

/** GET /api/v1/agent/:id — fetch one conversation. */
export function getConversation(id: number): Promise<AgentConversation> {
  return get<AgentConversation>(`/v1/agent/${id}`)
}

/** Parse the messages JSON column into a usable array. */
export function parseMessages(raw: string | undefined): AgentMessage[] {
  if (!raw) return []
  try {
    const arr = JSON.parse(raw)
    // Filter out system messages — they bloat the UI and add no value.
    return Array.isArray(arr) ? arr.filter((m: AgentMessage) => m.role !== 'system') : []
  } catch {
    return []
  }
}