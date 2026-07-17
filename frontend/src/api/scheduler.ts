import { del, get, post, put } from './http'

// Phase G14.1: DB-driven scheduler config + admin UI API client.
//
// The /api/v1/system/scheduler/jobs endpoints are the source of
// truth for job (name, spec, enabled, description). The yaml's
// scheduler.jobs[] is only used as the initial seed on first boot
// (see server/initialize/seed.go); after that all changes go
// through these endpoints and the live cron is re-registered
// immediately so the change takes effect without a restart.

export interface SchedulerJobDTO {
  id: number
  name: string
  spec: string
  enabled: boolean
  description?: string
  created_at: string
  updated_at: string
  next_run: string
  prev_run: string
  live: boolean
}

export interface UpdateJobRequest {
  spec?: string
  enabled?: boolean
  description?: string
}

export interface CreateJobRequest {
  name: string
  spec: string
  enabled?: boolean
  description?: string
}

export async function fetchSchedulerJobs(): Promise<SchedulerJobDTO[]> {
  return get<SchedulerJobDTO[]>('/v1/system/scheduler/jobs')
}

export async function updateSchedulerJob(name: string, req: UpdateJobRequest): Promise<SchedulerJobDTO> {
  return put<SchedulerJobDTO>(`/v1/system/scheduler/jobs/${encodeURIComponent(name)}`, req)
}

export async function createSchedulerJob(req: CreateJobRequest): Promise<SchedulerJobDTO> {
  return post<SchedulerJobDTO>('/v1/system/scheduler/jobs', req)
}

export async function deleteSchedulerJob(name: string): Promise<{ deleted: string }> {
  return del<{ deleted: string }>(`/v1/system/scheduler/jobs/${encodeURIComponent(name)}`)
}

export async function runSchedulerJob(name: string): Promise<{ job: string; ran: boolean; ran_at: string; prev_run: string }> {
  return post(`/v1/system/scheduler/run`, { job: name })
}
