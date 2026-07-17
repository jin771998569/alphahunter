// Auth API client (Phase G7.1).
//
// Signup / login / me endpoints. Token returned in the response is
// meant to be stored in the auth store (with localStorage persistence)
// and replayed on every subsequent request via the http.ts interceptor.

import { get, post } from './http'

export interface SignupRequest {
  username: string
  email?: string
  password: string
}

export interface LoginRequest {
  username: string
  password: string
}

export interface AuthResponse {
  token: string
  user_id: number
}

export interface UserInfo {
  id: number
  username: string
  email?: string | null
  is_active: number
  created_at: string
}

export async function signup(req: SignupRequest): Promise<AuthResponse> {
  return post<AuthResponse>('/v1/auth/signup', {
    username: req.username,
    email: req.email ?? '',
    password: req.password,
  })
}

export async function login(req: LoginRequest): Promise<AuthResponse> {
  return post<AuthResponse>('/v1/auth/login', {
    username: req.username,
    password: req.password,
  })
}

export async function me(): Promise<UserInfo> {
  return get<UserInfo>('/v1/auth/me')
}
