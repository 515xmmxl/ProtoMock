package engine

import (
	"github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/packets"
)

// OnConnectAuthenticate 校验客户端用户名密码；未配置 username 时保持匿名允许。
func (h *mqttHook) OnConnectAuthenticate(_ *mqtt.Client, pk packets.Packet) bool {
	cp := h.runtime.currentProject()
	if cp == nil || cp.mqtt == nil || cp.mqtt.Username == "" {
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
		if mqttFiltersOverlap(filter, topic) {
			return true
		}
	}
	return false
}
