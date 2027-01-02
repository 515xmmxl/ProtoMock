import { reactive } from 'vue'

// 页面会话内 MQTT 各分区折叠状态，按项目隔离；切换页签后保持，刷新页面恢复默认收起
const mqttUiState = reactive<Record<string, Record<string, boolean>>>({})

export function getMqttCollapseMap(projectId: string): Record<string, boolean> {
  if (!mqttUiState[projectId]) {
    mqttUiState[projectId] = {}
  }
  return mqttUiState[projectId]
}
