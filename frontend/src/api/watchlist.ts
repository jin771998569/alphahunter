// Watchlist API client (Phase G7.2).
//
// All routes require a valid Bearer token (the http.ts interceptor
// adds it automatically; if missing the backend returns 401 and the
// auth store clears the session).

import { del, get, patch, post } from './http'

export interface WatchlistItem {
  id: number
  user_id: number
  ts_code: string
  group_name: string
  sort_order: number
  note?: string | null
  created_at: string
}

export interface AddWatchlistRequest {
  ts_code: string
  group_name?: string
  note?: string
  sort_order?: number
}

export interface AddManyWatchlistRequest {
  items: AddWatchlistRequest[]
}

export interface AddManyWatchlistResponse {
  added: number
}

export interface PatchWatchlistRequest {
  note?: string | null
  group_name?: string
}

export async function listWatchlist(): Promise<WatchlistItem[]> {
  return get<WatchlistItem[]>('/v1/watchlist')
}

export async function addWatchlist(req: AddWatchlistRequest): Promise<{ id: number }> {
  return post<{ id: number }>('/v1/watchlist', req)
}

export async function addManyWatchlist(
  items: AddWatchlistRequest[]
): Promise<AddManyWatchlistResponse> {
  return post<AddManyWatchlistResponse>('/v1/watchlist/many', { items })
}

export async function removeWatchlist(id: number): Promise<void> {
  await del(`/v1/watchlist/${id}`)
}

export async function patchWatchlist(
  id: number,
  req: PatchWatchlistRequest
): Promise<void> {
  await patch(`/v1/watchlist/${id}`, req)
}
