package engine

import (
	"strings"

	"github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/packets"
)

// OnConnectAuthenticate 校验客户端用户名密码；未配置 username 时保持匿名允许。
func (h *mqttHook) OnConnectAuthenticate(_ *mqtt.Client, pk packets.Packet) bool {
	cp := h.runtime.currentProject()
	if cp == nil || cp.mqtt == nil {
		return false
	}
	if cp.mqtt.Username == "" {
		return true
	}
	return string(pk.Connect.Username) == cp.mqtt.Username && string(pk.Connect.Password) == cp.mqtt.Password
}

// OnACLCheck 按 ACL 配置校验主题读写权限；对应方向的列表为空表示不限制。
func (h *mqttHook) OnACLCheck(cl *mqtt.Client, topic string, write bool) bool {
	cfg := h.runtime.sessionConfig(cl)
	if cfg == nil {
		if cp := h.runtime.currentProject(); cp != nil {
			cfg = cp.mqtt
		}
	}
	if cfg == nil || cfg.ACL == nil {
		return true
	}
	if write {
		if len(cfg.ACL.Publish) == 0 {
			return true
		}
		for _, filter := range cfg.ACL.Publish {
			if mqttTopicMatches(filter, topic) {
				return true
			}
		}
		return false
	}
	if len(cfg.ACL.Subscribe) == 0 {
		return true
	}
	for _, filter := range cfg.ACL.Subscribe {
		if mqttFilterAllowed(topic, filter) {
			return true
		}
	}
	return false
}

// mqttFilterAllowed 判断客户端订阅过滤器 subFilter 是否完全落在允许的过滤器 allowFilter 范围内，
// 避免客户端通过订阅 # 等更宽泛的通配符绕过主题白名单。
func mqttFilterAllowed(subFilter, allowFilter string) bool {
	if subFilter == "" || allowFilter == "" {
		return false
	}
	if allowFilter == "#" || subFilter == allowFilter {
		return true
	}
	subLevels := strings.Split(subFilter, "/")
	allowLevels := strings.Split(allowFilter, "/")
	for i := 0; i < len(subLevels); i++ {
		if i >= len(allowLevels) {
			return false
		}
		sub := subLevels[i]
		allow := allowLevels[i]
		if sub == "#" {
			return allow == "#"
		}
		if allow == "#" {
			return true
		}
		if sub == "+" {
			if allow != "+" {
				return false
			}
			continue
		}
		if allow != "+" && allow != sub {
			return false
		}
	}
	// 客户端订阅层级已用完，允许范围更宽（含更多层级或末尾 #）时仍属于其子集
	return true
}
