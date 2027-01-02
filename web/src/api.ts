import type { Config, Health, LogEntry, Route, S7Block, S7MemoryResponse, UpdateInfo } from './types'

export interface SaveConfigResult {
  config: Config
  warnings: string[]
  admin_url?: string
  admin_changed?: boolean
  config_revision?: number
}

export interface ImportRoutesResult {
  routes: Route[]
  warnings: string[]
}

export interface MQTTPublishPayload {
  project_id: string
  topic: string
  payload: string
  qos: number
  retain: boolean
}

export interface S7ExportPayload {
  project_id: string
  format: 'yaml' | 'json'
  blocks?: S7Block[]
  memory_file?: string
}

function errorMessage(data: unknown, status: number): string {
  return data && typeof data === 'object' && 'error' in data
    ? String((data as { error: unknown }).error)
    : `请求失败（HTTP ${status}）`
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const response = await fetch(url, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
  })
  const text = await response.text()
  let data: unknown = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = null
    }
  }
  if (!response.ok) {
    throw new Error(errorMessage(data, response.status))
  }
  return data as T
}

async function requestText(url: string, init?: RequestInit): Promise<string> {
  const response = await fetch(url, init)
  const text = await response.text()
  if (!response.ok) {
    let data: unknown = null
    try {
      data = text ? JSON.parse(text) : null
    } catch {
      data = null
    }
    throw new Error(errorMessage(data, response.status))
  }
  return text
}

export const api = {
  health: () => request<Health>('/api/health'),
  getConfig: () => request<Config>('/api/config'),
  saveConfig: (config: Config) =>
    request<SaveConfigResult>('/api/config', {
      method: 'PUT',
      body: JSON.stringify(config),
    }),
  reload: () =>
    request<SaveConfigResult>('/api/reload', {
      method: 'POST',
    }),
  importConfig: (text: string) =>
    request<SaveConfigResult>('/api/config/import', {
      method: 'POST',
      headers: { 'Content-Type': 'text/yaml; charset=utf-8' },
      body: text,
    }),
  exportConfig: (config: Config) =>
    requestText('/api/config/export', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(config),
    }),
  importRoutes: (format: 'openapi' | 'har', text: string) =>
    request<ImportRoutesResult>(`/api/import/routes?format=${format}`, {
      method: 'POST',
      headers: { 'Content-Type': 'text/plain; charset=utf-8' },
      body: text,
    }),
  publishMQTT: (payload: MQTTPublishPayload) =>
    request<{ ok: boolean }>('/api/mqtt/publish', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getS7Memory: (projectId: string) =>
    request<S7MemoryResponse>(`/api/s7/memory?project_id=${encodeURIComponent(projectId)}`),
  writeS7Memory: (payload: { project_id: string; block: number; field: number; value: unknown }) =>
    request<{ ok: boolean; value: unknown }>('/api/s7/write', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  exportS7Config: (payload: S7ExportPayload) =>
    requestText('/api/s7/export', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    }),
  parseS7Memory: (text: string) =>
    request<{ blocks: S7Block[] }>('/api/s7/parse-memory', {
      method: 'POST',
      headers: { 'Content-Type': 'text/yaml; charset=utf-8' },
      body: text,
    }),
  getLogs: () => request<{ items: LogEntry[] }>('/api/logs'),
  clearLogs: () =>
    request<{ ok: boolean }>('/api/logs', {
      method: 'DELETE',
    }),
  checkUpdate: (force = false) =>
    request<UpdateInfo>(force ? '/api/update-check?force=1' : '/api/update-check'),
}
