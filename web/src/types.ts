export type RouteProtocol = 'http' | 'sse' | 'websocket'
export type Protocol = RouteProtocol | 'mqtt'

export interface TLSConfig {
  enabled: boolean
  cert_file?: string
  key_file?: string
}

export interface AdminConfig {
  host: string
  admin_port: number
}

export interface MatchRule {
  query?: Record<string, string>
  headers?: Record<string, string>
  json?: Record<string, string>
  body_contains?: string
  path_regex?: string
}

export interface HTTPResponse {
  status: number
  headers?: Record<string, string>
  delay_ms?: number
  body: string
  body_file?: string
  drop?: boolean
  count?: number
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
  interval_ms?: number
  count?: number
  send: string
}

export interface WSMatcher {
  match: string
  match_regex?: string
  match_json?: Record<string, string>
  delay_ms?: number
  send?: string
  echo?: boolean
}

export interface WebSocketRule {
  on_connect?: WSOutbound[]
  on_message?: WSMatcher[]
}

export interface MQTTPushRule {
  topic: string
  qos?: number
  retain?: boolean
  delay_ms?: number
  interval_ms?: number
  count?: number
  payload: string
}

export interface MQTTSubscribeRule {
  match: string
  topic: string
  qos?: number
  retain?: boolean
  delay_ms?: number
  interval_ms?: number
  count?: number
  payload: string
}

export interface MQTTPublishRule {
  match: string
  payload_contains?: string
  topic: string
  qos?: number
  retain?: boolean
  payload: string
}

export interface MQTTACL {
  publish?: string[]
  subscribe?: string[]
}

export interface MQTTConfig {
  enabled: boolean
  port: number
  username?: string
  password?: string
  acl?: MQTTACL
  on_connect?: MQTTPushRule[]
  on_subscribe?: MQTTSubscribeRule[]
  on_publish?: MQTTPublishRule[]
}

export interface Route {
  id: string
  name: string
  protocol: RouteProtocol
  method?: string
  path: string
  disabled?: boolean
  match: MatchRule
  proxy?: string
  response?: HTTPResponse
  responses?: HTTPResponse[]
  sse?: SSERule
  websocket?: WebSocketRule
}

export interface Project {
  id: string
  name: string
  host: string
  mock_port: number
  cors: boolean
  tls: TLSConfig
  mqtt?: MQTTConfig
  routes: Route[]
}

export interface Config {
  version: number
  admin: AdminConfig
  log_limit?: number
  projects: Project[]
}

export interface HealthProject {
  id: string
  name: string
  mock_url: string
  mqtt_url?: string
}

export interface Health {
  status: string
  version: string
  mock_url: string
  admin_url: string
  config_path: string
  started_at: string
  config_revision?: number
  projects?: HealthProject[]
}

export interface UpdateInfo {
  current: string
  latest?: string
  has_update: boolean
  release_url?: string
  release_name?: string
  published_at?: string
  notes?: string
  download_url?: string
  source?: string
  error?: string
  checked_at?: string
}

export interface LogEntry {
  id: number
  time: string
  protocol: Protocol
  project_id?: string
  project_name?: string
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
