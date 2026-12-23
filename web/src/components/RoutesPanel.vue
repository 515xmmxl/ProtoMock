<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { Config, Project, Route } from '../types'
import ProjectEditor from './ProjectEditor.vue'
import RouteEditor from './RouteEditor.vue'

const props = defineProps<{
  config: Config
  configPath: string
  saving: boolean
  projectId: string
}>()

const emit = defineEmits<{
  save: []
  'update:projectId': [value: string]
}>()

const selectedRouteId = ref('')
const view = ref<'route' | 'project'>('route')

const currentProject = computed<Project | undefined>(
  () => props.config.projects.find((project) => project.id === props.projectId) ?? props.config.projects[0],
)

const projectRoutes = computed<Route[]>(() => currentProject.value?.routes ?? [])

const selectedRoute = computed<Route | undefined>(() =>
  projectRoutes.value.find((route) => route.id === selectedRouteId.value),
)

watch(
  () => currentProject.value?.id,
  () => {
    selectedRouteId.value = currentProject.value?.routes[0]?.id ?? ''
  },
  { immediate: true },
)

watch(
  () => projectRoutes.value.map((route) => route.id).join(','),
  () => {
    const routes = projectRoutes.value
    if (routes.length === 0) {
      selectedRouteId.value = ''
      return
    }
    if (!routes.some((route) => route.id === selectedRouteId.value)) {
      selectedRouteId.value = routes[0].id
    }
  },
)

function selectProject(event: Event) {
  emit('update:projectId', (event.target as HTMLSelectElement).value)
  view.value = 'route'
}

function openProjectSettings() {
  view.value = 'project'
}

function nextMockPort(): number {
  const used = new Set<number>([props.config.admin.admin_port, ...props.config.projects.map((p) => p.mock_port)])
  let port = 3000
  while (used.has(port)) port++
  return port
}

function addProject() {
  let id = ''
  do {
    id = 'project-' + Math.random().toString(16).slice(2, 10)
  } while (props.config.projects.some((project) => project.id === id))
  const project: Project = {
    id,
    name: `新项目 ${props.config.projects.length + 1}`,
    host: '127.0.0.1',
    mock_port: nextMockPort(),
    cors: true,
    tls: { enabled: false },
    routes: [],
  }
  props.config.projects.push(project)
  emit('update:projectId', project.id)
  selectedRouteId.value = ''
  view.value = 'project'
}

function removeProject() {
  const projects = props.config.projects
  const index = projects.findIndex((project) => project.id === currentProject.value?.id)
  if (index < 0 || projects.length <= 1) return
  projects.splice(index, 1)
  const next = projects[Math.min(index, projects.length - 1)]
  emit('update:projectId', next.id)
  view.value = 'route'
}

function selectRoute(id: string) {
  selectedRouteId.value = id
  view.value = 'route'
}

function addRoute() {
  const project = currentProject.value
  if (!project) return
  let id = ''
  do {
    id = 'route-' + Math.random().toString(16).slice(2, 10)
  } while (project.routes.some((route) => route.id === id))
  const route: Route = {
    id,
    name: '新路由',
    protocol: 'http',
    method: 'GET',
    path: '/api/new',
    match: {},
    response: {
      status: 200,
      headers: { 'Content-Type': 'application/json; charset=utf-8' },
      delay_ms: 0,
      body: '{\n  "ok": true\n}\n',
    },
  }
  project.routes.push(route)
  selectedRouteId.value = route.id
  view.value = 'route'
}

function removeRoute() {
  const project = currentProject.value
  if (!project) return
  const index = project.routes.findIndex((route) => route.id === selectedRouteId.value)
  if (index < 0) return
  project.routes.splice(index, 1)
  selectedRouteId.value = project.routes[Math.min(index, project.routes.length - 1)]?.id ?? ''
  view.value = 'route'
}

function toggleRoute(route: Route) {
  route.disabled = !route.disabled
}

function displayProtocol(protocol: string): string {
  if (protocol === 'websocket') return 'WS'
  return protocol.toUpperCase()
}

function methodLabel(route: Route): string {
  if (route.protocol === 'websocket') return 'WS'
  if (route.protocol === 'sse') return 'GET'
  return route.method === '*' ? 'ANY' : route.method || 'GET'
}
</script>

<template>
  <section class="panel">
    <div class="panel-header">
      <div>
        <h2>模拟路由</h2>
        <p class="muted">
          按项目管理模拟接口：每个项目可配置独立的监听地址与端口，路由启停与项目设置保存后立即生效。
        </p>
      </div>
      <div class="panel-actions">
        <button
          class="btn ghost danger"
          type="button"
          :disabled="!selectedRoute || view === 'project'"
          @click="removeRoute"
        >
          删除路由
        </button>
        <button class="btn primary" type="button" :disabled="saving" @click="emit('save')">
          {{ saving ? '保存中...' : '保存并应用' }}
        </button>
      </div>
    </div>

    <div class="routes-layout">
      <aside class="route-list card">
        <div class="project-bar">
          <label class="project-select-field">
            <span class="sub-label">项目</span>
            <select :value="currentProject?.id ?? ''" @change="selectProject">
              <option v-for="project in config.projects" :key="project.id" :value="project.id">
                {{ project.name || '未命名项目' }}（:{{ project.mock_port }}）
              </option>
            </select>
          </label>
          <div class="project-actions">
            <button
              :class="['btn', 'ghost', 'small', { active: view === 'project' }]"
              type="button"
              @click="openProjectSettings"
            >
              项目设置
            </button>
            <button class="btn ghost small" type="button" @click="addProject">+ 新建项目</button>
          </div>
        </div>

        <div class="route-list-head">
          <span>路由列表（{{ projectRoutes.length }}）</span>
          <button class="btn primary small" type="button" :disabled="!currentProject" @click="addRoute">+ 新增</button>
        </div>
        <div v-if="projectRoutes.length === 0" class="empty">当前项目还没有路由，点击“新增”创建第一条。</div>
        <div
          v-for="route in projectRoutes"
          :key="route.id"
          :class="['route-item', { active: view === 'route' && selectedRoute?.id === route.id, disabled: route.disabled }]"
        >
          <button class="route-item-select" type="button" @click="selectRoute(route.id)">
            <span :class="['badge', 'protocol-' + route.protocol]">{{ displayProtocol(route.protocol) }}</span>
            <span class="route-item-main">
              <span class="route-item-name">{{ route.name || route.path }}</span>
              <span class="route-item-path"><b>{{ methodLabel(route) }}</b> {{ route.path }}</span>
            </span>
          </button>
          <button
            :class="['route-toggle', { on: !route.disabled }]"
            type="button"
            :title="route.disabled ? '点击启用路由' : '点击停用路由'"
            :aria-pressed="!route.disabled"
            @click.stop="toggleRoute(route)"
          >
            <span class="route-toggle-dot"></span>
          </button>
        </div>
        <div v-if="projectRoutes.length > 0" class="hint route-list-hint">
          按列表顺序匹配，第一条命中生效；关闭开关的停用路由保留配置但不参与匹配。
        </div>
      </aside>

      <ProjectEditor
        v-if="view === 'project' && currentProject"
        :project="currentProject"
        :project-count="config.projects.length"
        @delete="removeProject"
      />
      <RouteEditor
        v-else-if="selectedRoute && currentProject"
        :project="currentProject"
        :route="selectedRoute"
        :config-path="configPath"
      />
      <div v-else class="route-editor card empty">请选择或新增一条路由。</div>
    </div>
  </section>
</template>
