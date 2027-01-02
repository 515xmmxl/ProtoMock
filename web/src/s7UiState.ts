import { reactive } from 'vue'

type CollapseKind = 'editor' | 'memory'

interface S7UiState {
  editor: Record<string, Record<number, boolean>>
  memory: Record<string, Record<number, boolean>>
  identity: Record<string, boolean>
}

// 页面会话内的 S7 折叠状态，按项目隔离；切换页签或重建组件后仍保持收起/展开状态
const s7UiState = reactive<S7UiState>({ editor: {}, memory: {}, identity: {} })

export function getS7CollapseMap(kind: CollapseKind, projectId: string): Record<number, boolean> {
  const bucket = s7UiState[kind]
  if (!bucket[projectId]) {
    bucket[projectId] = {}
  }
  return bucket[projectId]
}

export function replaceS7CollapseMap(target: Record<number, boolean>, next: Record<number, boolean>) {
  for (const key of Object.keys(target)) {
    delete target[Number(key)]
  }
  Object.assign(target, next)
}

export function pruneS7CollapseMap(target: Record<number, boolean>, validIndexes: number[]) {
  const valid = new Set(validIndexes)
  for (const key of Object.keys(target)) {
    const index = Number(key)
    if (!valid.has(index)) delete target[index]
  }
}

// CPU 标识默认收起，用户展开后在该项目内保持展开状态
export function isS7IdentityCollapsed(projectId: string): boolean {
  return s7UiState.identity[projectId] ?? true
}

export function setS7IdentityCollapsed(projectId: string, collapsed: boolean) {
  s7UiState.identity[projectId] = collapsed
}
