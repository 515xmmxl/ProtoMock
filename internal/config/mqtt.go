package config

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const defaultMQTTPort = 1883

// MQTTConfig 描述项目级 MQTT Broker 监听与触发规则，独立于 HTTP/SSE/WebSocket 路由。
// Username 为空时保持匿名连接；配置用户名后客户端必须使用相同用户名与密码连接。
type MQTTConfig struct {
	Enabled     bool                `json:"enabled" yaml:"enabled"`
	Port        int                 `json:"port" yaml:"port"`
	Username    string              `json:"username,omitempty" yaml:"username,omitempty"`
	Password    string              `json:"password,omitempty" yaml:"password,omitempty"`
	ACL         *MQTTACL            `json:"acl,omitempty" yaml:"acl,omitempty"`
	OnConnect   []MQTTPushRule      `json:"on_connect,omitempty" yaml:"on_connect,omitempty"`
	OnSubscribe []MQTTSubscribeRule `json:"on_subscribe,omitempty" yaml:"on_subscribe,omitempty"`
	OnPublish   []MQTTPublishRule   `json:"on_publish,omitempty" yaml:"on_publish,omitempty"`
}

// MQTTACL 描述认证用户允许访问的主题范围；对应列表为空表示该方向不限制。
type MQTTACL struct {
	Publish   []string `json:"publish,omitempty" yaml:"publish,omitempty"`
	Subscribe []string `json:"subscribe,omitempty" yaml:"subscribe,omitempty"`
}

// MQTTPushRule 描述客户端连接后向目标主题发送一次或周期推送。
// IntervalMs 为 0 时按 DelayMs 延迟发送一次；大于 0 时按周期推送，Count 为 0 表示持续到连接断开。
type MQTTPushRule struct {
	Topic      string `json:"topic" yaml:"topic"`
	QoS        int    `json:"qos,omitempty" yaml:"qos,omitempty"`
	Retain     bool   `json:"retain,omitempty" yaml:"retain,omitempty"`
	DelayMs    int    `json:"delay_ms,omitempty" yaml:"delay_ms,omitempty"`
	IntervalMs int    `json:"interval_ms,omitempty" yaml:"interval_ms,omitempty"`
	Count      int    `json:"count,omitempty" yaml:"count,omitempty"`
	Payload    string `json:"payload" yaml:"payload"`
}

// MQTTSubscribeRule 描述客户端订阅命中 Match 后向 Topic 发送一次或周期推送；退订或断开即停。
type MQTTSubscribeRule struct {
	Match      string `json:"match" yaml:"match"`
	Topic      string `json:"topic" yaml:"topic"`
	QoS        int    `json:"qos,omitempty" yaml:"qos,omitempty"`
	Retain     bool   `json:"retain,omitempty" yaml:"retain,omitempty"`
	DelayMs    int    `json:"delay_ms,omitempty" yaml:"delay_ms,omitempty"`
	IntervalMs int    `json:"interval_ms,omitempty" yaml:"interval_ms,omitempty"`
	Count      int    `json:"count,omitempty" yaml:"count,omitempty"`
	Payload    string `json:"payload" yaml:"payload"`
}

// MQTTPublishRule 描述收到客户端发布消息后按主题过滤与载荷包含匹配并自动回复；所有命中规则依次执行。
type MQTTPublishRule struct {
	Match           string `json:"match" yaml:"match"`
	PayloadContains string `json:"payload_contains,omitempty" yaml:"payload_contains,omitempty"`
	Topic           string `json:"topic" yaml:"topic"`
	QoS             int    `json:"qos,omitempty" yaml:"qos,omitempty"`
	Retain          bool   `json:"retain,omitempty" yaml:"retain,omitempty"`
	Payload         string `json:"payload" yaml:"payload"`
}

func normalizeMQTT(project *Project) {
	m := project.MQTT
	if m == nil {
		return
	}
	if m.Port == 0 {
		m.Port = defaultMQTTPort
	}
	m.Username = strings.TrimSpace(m.Username)
	if m.ACL != nil {
		m.ACL.Publish = trimMQTTFilters(m.ACL.Publish)
		m.ACL.Subscribe = trimMQTTFilters(m.ACL.Subscribe)
	}
	for i := range m.OnConnect {
		m.OnConnect[i].Topic = strings.TrimSpace(m.OnConnect[i].Topic)
	}
	for i := range m.OnSubscribe {
		m.OnSubscribe[i].Match = strings.TrimSpace(m.OnSubscribe[i].Match)
		m.OnSubscribe[i].Topic = strings.TrimSpace(m.OnSubscribe[i].Topic)
	}
	for i := range m.OnPublish {
		m.OnPublish[i].Match = strings.TrimSpace(m.OnPublish[i].Match)
		m.OnPublish[i].PayloadContains = strings.TrimSpace(m.OnPublish[i].PayloadContains)
		m.OnPublish[i].Topic = strings.TrimSpace(m.OnPublish[i].Topic)
	}
}

func validateMQTT(m *MQTTConfig, projectLabel string) error {
	if m == nil {
		return nil
	}
	prefix := fmt.Sprintf("项目 %q 的 mqtt", projectLabel)
	if m.Port < 1 || m.Port > 65535 {
		return fmt.Errorf("%s.port 必须在 1-65535 之间: %d", prefix, m.Port)
	}
	if m.Username != "" && m.Password == "" {
		return fmt.Errorf("%s.username 已配置时必须同时配置 password", prefix)
	}
	if m.Username == "" && m.Password != "" {
		return fmt.Errorf("%s.password 已配置时必须同时配置 username", prefix)
	}
	if m.ACL != nil {
		for i, filter := range m.ACL.Publish {
			if !ValidMQTTTopicFilter(filter) {
				return fmt.Errorf("%s.acl.publish[%d] 主题过滤器非法: %q", prefix, i, filter)
			}
		}
		for i, filter := range m.ACL.Subscribe {
			if !ValidMQTTTopicFilter(filter) {
				return fmt.Errorf("%s.acl.subscribe[%d] 主题过滤器非法: %q", prefix, i, filter)
			}
		}
	}
	for i := range m.OnConnect {
		rule := &m.OnConnect[i]
		ruleLabel := fmt.Sprintf("%s.on_connect[%d]", prefix, i)
		if err := validateMQTTTarget(ruleLabel, rule.Topic, rule.Payload, rule.QoS); err != nil {
			return err
		}
		if err := validateMQTTPushTiming(ruleLabel, rule.DelayMs, rule.IntervalMs, rule.Count); err != nil {
			return err
		}
	}
	for i := range m.OnSubscribe {
		rule := &m.OnSubscribe[i]
		ruleLabel := fmt.Sprintf("%s.on_subscribe[%d]", prefix, i)
		if !ValidMQTTTopicFilter(rule.Match) {
			return fmt.Errorf("%s.match 主题过滤器非法: %q（支持 + 与末尾 # 通配）", ruleLabel, rule.Match)
		}
		if err := validateMQTTTarget(ruleLabel, rule.Topic, rule.Payload, rule.QoS); err != nil {
			return err
		}
		if err := validateMQTTPushTiming(ruleLabel, rule.DelayMs, rule.IntervalMs, rule.Count); err != nil {
			return err
		}
	}
	for i := range m.OnPublish {
		rule := &m.OnPublish[i]
		ruleLabel := fmt.Sprintf("%s.on_publish[%d]", prefix, i)
		if !ValidMQTTTopicFilter(rule.Match) {
			return fmt.Errorf("%s.match 主题过滤器非法: %q（支持 + 与末尾 # 通配）", ruleLabel, rule.Match)
		}
		if err := validateMQTTTarget(ruleLabel, rule.Topic, rule.Payload, rule.QoS); err != nil {
			return err
		}
	}
	return nil
}

func trimMQTTFilters(filters []string) []string {
	if len(filters) == 0 {
		return nil
	}
	out := make([]string, 0, len(filters))
	for _, item := range filters {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func validateMQTTTarget(ruleLabel, topic, payload string, qos int) error {
	if topic == "" {
		return fmt.Errorf("%s.topic 不能为空", ruleLabel)
	}
	// 含模板的目标主题在运行时渲染后再校验；静态目标主题在保存时直接拒绝通配符
	if !strings.Contains(topic, "{{") && !ValidMQTTTopicName(topic) {
		return fmt.Errorf("%s.topic 目标主题非法: %q（不能包含通配符 + 或 #）", ruleLabel, topic)
	}
	if payload == "" {
		return fmt.Errorf("%s.payload 不能为空", ruleLabel)
	}
	if qos < 0 || qos > 2 {
		return fmt.Errorf("%s.qos 仅支持 0、1、2: %d", ruleLabel, qos)
	}
	return nil
}

func validateMQTTPushTiming(ruleLabel string, delayMs, intervalMs, count int) error {
	if delayMs < 0 {
		return fmt.Errorf("%s.delay_ms 不能为负数", ruleLabel)
	}
	if intervalMs < 0 {
		return fmt.Errorf("%s.interval_ms 不能为负数", ruleLabel)
	}
	if count < 0 {
		return fmt.Errorf("%s.count 不能为负数", ruleLabel)
	}
	return nil
}

// ValidMQTTTopicFilter 校验 MQTT 主题过滤器语法：+ 必须独占一层，# 必须单独位于最后一层。
func ValidMQTTTopicFilter(filter string) bool {
	if filter == "" || len(filter) > 65535 || !utf8.ValidString(filter) || strings.ContainsRune(filter, 0) {
		return false
	}
	levels := strings.Split(filter, "/")
	for i, level := range levels {
		switch {
		case level == "#":
			if i != len(levels)-1 {
				return false
			}
		case strings.Contains(level, "#"):
			return false
		case level == "+":
			continue
		case strings.Contains(level, "+"):
			return false
		}
	}
	return true
}

// ValidMQTTTopicName 校验 MQTT 发布主题名称：不能为空、不能包含 + 或 # 通配符。
func ValidMQTTTopicName(topic string) bool {
	if topic == "" || len(topic) > 65535 || !utf8.ValidString(topic) || strings.ContainsRune(topic, 0) {
		return false
	}
	return !strings.ContainsAny(topic, "+#")
}
