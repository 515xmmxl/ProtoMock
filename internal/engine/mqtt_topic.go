package engine

import (
	"strings"

	"github.com/515xmmxl/ProtoMock/internal/config"
)

// applyPublishRules 按顺序应用所有命中的 on_publish 自动回复规则；nextSeq 为每条规则提供回复序号。
func (r *mqttRuntime) applyPublishRules(cp *compiledProject, rules []config.MQTTPublishRule, topic, payload string, nextSeq func() int) {
	if cp == nil || len(rules) == 0 {
		return
	}
	for _, rule := range rules {
		if !mqttTopicMatches(rule.Match, topic) {
			continue
		}
		if rule.PayloadContains != "" && !strings.Contains(payload, rule.PayloadContains) {
			continue
		}
		spec := mqttPushSpec{topic: rule.Topic, payload: rule.Payload, qos: rule.QoS, retain: rule.Retain}
		r.publishOnce(r.ctx, cp, "MQTT 自动回复", spec, topic, payload, nextSeq())
	}
}

// nextDebugReplySeq 返回调试发布触发的自动回复序号（从 1 递增）。
func (r *mqttRuntime) nextDebugReplySeq() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.debugReplySeq++
	return r.debugReplySeq
}

// mqttTopicMatches 按 MQTT 规则匹配主题过滤器与具体主题：+ 匹配单层，# 匹配剩余层级（含零层）。
func mqttTopicMatches(filter, topic string) bool {
	if filter == "" || topic == "" {
		return false
	}
	// 以 $ 开头的系统主题不会被首层通配符匹配
	if strings.HasPrefix(topic, "$") && (strings.HasPrefix(filter, "+") || strings.HasPrefix(filter, "#")) {
		return false
	}
	filterLevels := strings.Split(filter, "/")
	topicLevels := strings.Split(topic, "/")
	for i, level := range filterLevels {
		if level == "#" {
			return true
		}
		if i >= len(topicLevels) {
			return false
		}
		if level != "+" && level != topicLevels[i] {
			return false
		}
	}
	return len(filterLevels) == len(topicLevels)
}

// mqttFiltersOverlap 判断规则过滤器与客户端订阅过滤器是否存在交集，用于订阅触发匹配。
// 逐层比较层级：+ 与任意单层兼容，# 与剩余所有层级兼容，避免仅靠具体主题近似匹配漏判。
func mqttFiltersOverlap(ruleFilter, subFilter string) bool {
	if ruleFilter == "" || subFilter == "" {
		return false
	}
	ruleLevels := strings.Split(ruleFilter, "/")
	subLevels := strings.Split(subFilter, "/")
	// 以 $ 开头的系统主题不会被首层通配符匹配
	if (ruleLevels[0] == "+" || ruleLevels[0] == "#") && strings.HasPrefix(subFilter, "$") {
		return false
	}
	if (subLevels[0] == "+" || subLevels[0] == "#") && strings.HasPrefix(ruleFilter, "$") {
		return false
	}
	return mqttLevelsOverlap(ruleLevels, subLevels)
}

func mqttLevelsOverlap(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		// 一方已无层级：另一方为空或以 # 结尾（# 可匹配零层）时存在交集
		if len(a) == 0 && len(b) == 0 {
			return true
		}
		if len(a) == 0 {
			return b[0] == "#"
		}
		return a[0] == "#"
	}
	if a[0] == "#" || b[0] == "#" {
		return true
	}
	if a[0] != "+" && b[0] != "+" && a[0] != b[0] {
		return false
	}
	return mqttLevelsOverlap(a[1:], b[1:])
}
