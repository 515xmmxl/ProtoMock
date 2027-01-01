package engine

import (
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/515xmmxl/ProtoMock/internal/config"
)

// startConfigWatcher 轮询配置文件变更，手工编辑 YAML 后自动热重载；管理台保存时会更新监听状态，不会重复触发。
func (e *Engine) startConfigWatcher() {
	if e.cfgPath == "" {
		return
	}
	e.rememberConfigStat()
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-e.ctx.Done():
				return
			case <-ticker.C:
				e.checkConfigChange()
			}
		}
	}()
}

func (e *Engine) rememberConfigStat() {
	info, err := os.Stat(e.cfgPath)
	if err != nil {
		return
	}
	e.watchMu.Lock()
	e.watchedAt = info.ModTime()
	e.watchedSize = info.Size()
	e.watchMu.Unlock()
}

func (e *Engine) checkConfigChange() {
	info, err := os.Stat(e.cfgPath)
	if err != nil {
		return
	}
	e.watchMu.Lock()
	changed := !info.ModTime().Equal(e.watchedAt) || info.Size() != e.watchedSize
	if changed {
		e.watchedAt = info.ModTime()
		e.watchedSize = info.Size()
	}
	e.watchMu.Unlock()
	if !changed {
		return
	}
	if _, err := e.ReloadFromFile(); err != nil {
		slog.Warn("配置文件变更自动重载失败", "path", e.cfgPath, "err", err)
		return
	}
	slog.Info("检测到配置文件变更，已自动热重载", "path", e.cfgPath)
}

// PublishMQTT 通过项目的内嵌 MQTT Broker 发布一条调试消息。
func (e *Engine) PublishMQTT(projectID, topic, payload string, qos int, retain bool) error {
	if !config.ValidMQTTTopicName(topic) {
		return errors.New("MQTT 主题非法（不能为空且不能包含通配符 + 或 #）")
	}
	if qos < 0 || qos > 2 {
		return errors.New("QoS 仅支持 0、1、2")
	}
	e.serverMu.Lock()
	ps := e.projectServers[projectID]
	e.serverMu.Unlock()
	if ps == nil {
		return errors.New("项目不存在或尚未就绪")
	}
	if ps.mqtt == nil {
		return errors.New("当前项目未启用 MQTT 服务")
	}
	return ps.mqtt.publishDebug(topic, payload, qos, retain)
}
