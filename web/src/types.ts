export type Protocol = 'http' | 'sse' | 'websocket'

export interface TLSConfig {
  enabled: boolean
  cert_file?: string
  key_file?: string
}

export interface ServerConfig {
  host: string
  mock_port: number
  admin_port: number
  cors: boolean
  tls: TLSConfig
}

export interface MatchRule {
  query?: Record<string, string>
  headers?: Record<string, string>
  body_contains?: string
}

export interface HTTPResponse {
  status: number
  headers?: Record<string, string>
  delay_ms?: number
  body: string
}

export interface SSEEvent {
  id?: string
  event?: string
  data: string
  interval_ms?: number
  count?: number
}

export interface SSERule {
  events: SSEEvent[]
}

export interface WSOutbound {
  delay_ms?: number
  send: string
}

export interface WSMatcher {
  match: string
  delay_ms?: number
  send?: string
  echo?: boolean
}

export interface WebSocketRule {
  on_connect?: WSOutbound[]
  on_message?: WSMatcher[]
}

export interface Route {
  id: string
  name: string
  protocol: Protocol
  method?: string
  path: string
  match: MatchRule
  response?: HTTPResponse
  sse?: SSERule
  websocket?: WebSocketRule
}

export interface Config {
  version: number
  server: ServerConfig
  routes: Route[]
}

export interface Health {
  status: string
  version: string
  mock_url: string
  admin_url: string
  config_path: string
  started_at: string
}

export interface LogEntry {
  id: number
  time: string
  protocol: Protocol
  method?: string
  path: string
  query?: string
  request_headers?: Record<string, string>
  request_body?: string
  status?: number
  duration_ms: number
  matched: boolean
  route_id?: string
  route_name?: string
  response_headers?: Record<string, string>
  response_body?: string
  event?: string
  message?: string
}
