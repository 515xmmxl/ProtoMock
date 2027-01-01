package engine

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"

	"github.com/515xmmxl/ProtoMock/internal/config"
	"github.com/515xmmxl/ProtoMock/internal/tmpl"
)

type mqttPushSpec struct {
	topic      string
	payload    string
	qos        int
	retain     bool
	delayMs    int
	intervalMs int
	count      int
}

type mqttTask struct {
	client *mqtt.Client
	subKey string
	cancel context.CancelFunc
}

// mqttRuntime 是单个项目的内嵌 MQTT Broker 运行时，持有监听、任务与连接级状态。
type mqttRuntime struct {
	engine    *Engine
	projectID string
	broker    *mqtt.Server
	ctx       context.Context
	cancel    context.CancelFunc
	closeOnce sync.Once

	mu       sync.Mutex
	closed   bool
	tasks    map[*mqtt.Client]map[*mqttTask]struct{}
	subTasks map[*mqtt.Client]map[string]*mqttTask
	// sessions 保存每个连接建立时的 MQTT 规则快照，确保已连接客户端重连后才使用新规则
	sessions map[*mqtt.Client]*config.MQTTConfig
	replySeq map[*mqtt.Client]int
	// debugReplySeq 为调试发布触发的自动回复序号，受 mu 保护
	debugReplySeq int
	wg            sync.WaitGroup
}

func newMQTTRuntime(e *Engine, projectID, host string, port int, tlsConfig *tls.Config) (*mqttRuntime, error) {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	// 抑制 mochi 的内部日志，交互日志统一通过 ProtoMock 日志中心与 slog 输出
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	broker := mqtt.New(&mqtt.Options{InlineClient: true, Logger: logger})
	runtime := &mqttRuntime{
		engine:    e,
		projectID: projectID,
		broker:    broker,
		tasks:     make(map[*mqtt.Client]map[*mqttTask]struct{}),
		subTasks:  make(map[*mqtt.Client]map[string]*mqttTask),
		sessions:  make(map[*mqtt.Client]*config.MQTTConfig),
		replySeq:  make(map[*mqtt.Client]int),
	}
	runtime.ctx, runtime.cancel = context.WithCancel(e.ctx)

	if err := broker.AddHook(&mqttHook{runtime: runtime}, nil); err != nil {
		runtime.cancel()
		return nil, err
	}
	listener := listeners.NewTCP(listeners.Config{ID: "mqtt", Address: addr, TLSConfig: tlsConfig})
	if err := broker.AddListener(listener); err != nil {
		runtime.cancel()
		return nil, err
	}
	return runtime, nil
}

func (r *mqttRuntime) start() error {
	return r.broker.Serve()
}

// publishDebug 供管理台调试面板发布一条消息，通过内联客户端下发到已连接的订阅者；
// 同时按当前配置依次应用命中的 on_publish 自动回复规则，便于在管理台直接验证回复链路。
func (r *mqttRuntime) publishDebug(topic, payload string, qos int, retain bool) error {
	if err := r.broker.Publish(topic, []byte(payload), retain, byte(qos)); err != nil {
		return err
	}
	cp := r.currentProject()
	r.recordLog(cp, "send", topic, payload, "MQTT 调试发布")
	if cp == nil || cp.mqtt == nil || !cp.mqtt.Enabled {
		return nil
	}
	for _, rule := range cp.mqtt.OnPublish {
		if !mqttTopicMatches(rule.Match, topic) {
			continue
		}
		if rule.PayloadContains != "" && !strings.Contains(payload, rule.PayloadContains) {
			continue
		}
		spec := mqttPushSpec{topic: rule.Topic, payload: rule.Payload, qos: rule.QoS, retain: rule.Retain}
		r.mu.Lock()
		r.debugReplySeq++
		seq := r.debugReplySeq
		r.mu.Unlock()
		r.publishOnce(r.ctx, cp, "MQTT 自动回复", spec, topic, payload, seq)
	}
	return nil
}

func (r *mqttRuntime) close() error {
	var err error
	r.closeOnce.Do(func() {
		r.mu.Lock()
		r.closed = true
		r.mu.Unlock()
		r.cancel()
		r.wg.Wait()
		if r.broker != nil {
			err = r.broker.Close()
		}
	})
	return err
}

func (r *mqttRuntime) currentProject() *compiledProject {
	return r.engine.state.Load().projects[r.projectID]
}

func (r *mqttRuntime) recordLog(cp *compiledProject, event, topic, message, routeName string) {
	entry := LogEntry{
		Protocol:  config.ProtocolMQTT,
		Method:    "MQTT",
		Path:      topic,
		Matched:   true,
		RouteName: routeName,
		Event:     event,
		Message:   truncateText(message, maxLogBodyBytes),
	}
	if cp != nil {
		entry.ProjectID = cp.id
		entry.ProjectName = cp.name
	}
	r.engine.logs.Add(entry)
}

func (r *mqttRuntime) isSessionActive(cl *mqtt.Client) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.sessions[cl]
	return ok
}

func (r *mqttRuntime) sessionConfig(cl *mqtt.Client) *config.MQTTConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sessions[cl]
}

func (r *mqttRuntime) startTask(cl *mqtt.Client, subKey string, fn func(context.Context)) {
	taskCtx, cancel := context.WithCancel(r.ctx)
	task := &mqttTask{client: cl, subKey: subKey, cancel: cancel}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		cancel()
		return
	}
	if subKey != "" {
		// 同一订阅过滤器重复订阅时先停掉旧任务，避免重复推送
		if old := r.subTasks[cl][subKey]; old != nil {
			old.cancel()
		}
		if r.subTasks[cl] == nil {
			r.subTasks[cl] = make(map[string]*mqttTask)
		}
		r.subTasks[cl][subKey] = task
	}
	if r.tasks[cl] == nil {
		r.tasks[cl] = make(map[*mqttTask]struct{})
	}
	r.tasks[cl][task] = struct{}{}
	r.wg.Add(1)
	r.mu.Unlock()

	go func() {
		defer r.wg.Done()
		defer cancel()
		defer r.finishTask(task)
		fn(taskCtx)
	}()
}

func (r *mqttRuntime) finishTask(task *mqttTask) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if set := r.tasks[task.client]; set != nil {
		delete(set, task)
		if len(set) == 0 {
			delete(r.tasks, task.client)
		}
	}
	if task.subKey != "" {
		if subMap := r.subTasks[task.client]; subMap != nil {
			if subMap[task.subKey] == task {
				delete(subMap, task.subKey)
				if len(subMap) == 0 {
					delete(r.subTasks, task.client)
				}
			}
		}
	}
}

func (r *mqttRuntime) cancelClient(cl *mqtt.Client) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for task := range r.tasks[cl] {
		task.cancel()
	}
	delete(r.tasks, cl)
	delete(r.subTasks, cl)
	delete(r.replySeq, cl)
}

func (r *mqttRuntime) cancelSubscription(cl *mqtt.Client, filter string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	subMap := r.subTasks[cl]
	if len(subMap) == 0 {
		return
	}
	prefix := filter + "\x00"
	for key, task := range subMap {
		if strings.HasPrefix(key, prefix) {
			task.cancel()
			delete(subMap, key)
		}
	}
	if len(subMap) == 0 {
		delete(r.subTasks, cl)
	}
}

func (r *mqttRuntime) nextReplySeq(cl *mqtt.Client) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.replySeq[cl]++
	return r.replySeq[cl]
}

func (r *mqttRuntime) runPush(ctx context.Context, cp *compiledProject, routeName string, spec mqttPushSpec, sourceTopic, sourcePayload string) {
	if spec.delayMs > 0 && !sleepWithContext(ctx, r.engine.ctx, time.Duration(spec.delayMs)*time.Millisecond) {
		return
	}
	if spec.intervalMs <= 0 {
		r.publishOnce(ctx, cp, routeName, spec, sourceTopic, sourcePayload, 1)
		return
	}
	// count <= 0 表示持续推送到连接/订阅结束；intervalMs 已确保大于 0，不会空转
	for sent := 1; spec.count <= 0 || sent <= spec.count; sent++ {
		if sent > 1 && !sleepWithContext(ctx, r.engine.ctx, time.Duration(spec.intervalMs)*time.Millisecond) {
			return
		}
		if !r.publishOnce(ctx, cp, routeName, spec, sourceTopic, sourcePayload, sent) {
			return
		}
	}
}

// publishOnce 渲染目标主题与消息内容并发布；返回 false 表示上下文已结束或发布失败，周期任务应停止。
func (r *mqttRuntime) publishOnce(ctx context.Context, cp *compiledProject, routeName string, spec mqttPushSpec, sourceTopic, sourcePayload string, seq int) bool {
	if ctx.Err() != nil {
		return false
	}
	data := tmpl.Data{
		Method:  config.ProtocolMQTT,
		Path:    sourceTopic,
		Query:   map[string]string{},
		Headers: map[string]string{},
		Body:    sourcePayload,
		Message: sourcePayload,
		Payload: sourcePayload,
		Topic:   sourceTopic,
		Seq:     seq,
		Now:     time.Now(),
		BaseDir: r.engine.configDir(),
	}
	targetTopic, err := tmpl.Render(spec.topic, data)
	if err != nil {
		slog.Warn("MQTT 目标主题模板渲染失败", "project", cp.name, "err", err)
		return true
	}
	if !config.ValidMQTTTopicName(targetTopic) {
		slog.Warn("MQTT 目标主题非法", "project", cp.name, "topic", targetTopic)
		return true
	}
	data.Topic = targetTopic
	payload, err := tmpl.Render(spec.payload, data)
	if err != nil {
		slog.Warn("MQTT 消息模板渲染失败", "project", cp.name, "err", err)
		return true
	}
	if err := r.broker.Publish(targetTopic, []byte(payload), spec.retain, byte(spec.qos)); err != nil {
		if ctx.Err() != nil {
			return false
		}
		slog.Warn("MQTT 发布失败", "project", cp.name, "topic", targetTopic, "err", err)
		return false
	}
	r.recordLog(cp, "send", targetTopic, payload, routeName)
	return true
}

type mqttHook struct {
	mqtt.HookBase
	runtime *mqttRuntime
}

func (h *mqttHook) ID() string {
	return "protomock-mqtt"
}

func (h *mqttHook) Provides(b byte) bool {
	switch b {
	case mqtt.OnConnectAuthenticate, mqtt.OnACLCheck, mqtt.OnSessionEstablished, mqtt.OnDisconnect, mqtt.OnSubscribed, mqtt.OnUnsubscribed, mqtt.OnPublish:
		return true
	default:
		return false
	}
}

func (h *mqttHook) OnSessionEstablished(cl *mqtt.Client, _ packets.Packet) {
	r := h.runtime
	cp := r.currentProject()
	var mqttCfg *config.MQTTConfig
	if cp != nil {
		mqttCfg = cp.mqtt
	}
	r.mu.Lock()
	r.sessions[cl] = mqttCfg
	r.replySeq[cl] = 0
	r.mu.Unlock()

	if cp == nil {
		return
	}
	r.recordLog(cp, "connect", "", fmt.Sprintf("客户端 %s 已连接", cl.ID), "")
	if mqttCfg == nil || !mqttCfg.Enabled {
		return
	}
	for i := range mqttCfg.OnConnect {
		rule := mqttCfg.OnConnect[i]
		spec := mqttPushSpec{
			topic:      rule.Topic,
			payload:    rule.Payload,
			qos:        rule.QoS,
			retain:     rule.Retain,
			delayMs:    rule.DelayMs,
			intervalMs: rule.IntervalMs,
			count:      rule.Count,
		}
		r.startTask(cl, "", func(taskCtx context.Context) {
			r.runPush(taskCtx, cp, "MQTT 连接推送", spec, "", "")
		})
	}
}

func (h *mqttHook) OnDisconnect(cl *mqtt.Client, _ error, _ bool) {
	if cl.Net.Inline {
		return
	}
	r := h.runtime
	r.mu.Lock()
	_, connected := r.sessions[cl]
	delete(r.sessions, cl)
	r.mu.Unlock()
	r.cancelClient(cl)
	if !connected {
		return
	}
	if cp := r.currentProject(); cp != nil {
		r.recordLog(cp, "close", "", fmt.Sprintf("客户端 %s 已断开", cl.ID), "")
	}
}

func (h *mqttHook) OnSubscribed(cl *mqtt.Client, pk packets.Packet, reasonCodes []byte) {
	r := h.runtime
	cp := r.currentProject()
	if cp == nil {
		return
	}
	mqttCfg := r.sessionConfig(cl)
	for i, sub := range pk.Filters {
		if i < len(reasonCodes) && reasonCodes[i] >= packets.ErrUnspecifiedError.Code {
			continue
		}
		grantedQoS := byte(0)
		if i < len(reasonCodes) {
			grantedQoS = reasonCodes[i]
		}
		r.recordLog(cp, "subscribe", sub.Filter, fmt.Sprintf("QoS %d", grantedQoS), "")
		if mqttCfg == nil || !mqttCfg.Enabled {
			continue
		}
		for ruleIdx := range mqttCfg.OnSubscribe {
			rule := mqttCfg.OnSubscribe[ruleIdx]
			if !mqttFiltersOverlap(rule.Match, sub.Filter) {
				continue
			}
			spec := mqttPushSpec{
				topic:      rule.Topic,
				payload:    rule.Payload,
				qos:        rule.QoS,
				retain:     rule.Retain,
				delayMs:    rule.DelayMs,
				intervalMs: rule.IntervalMs,
				count:      rule.Count,
			}
			filter := sub.Filter
			subKey := filter + "\x00" + strconv.Itoa(ruleIdx)
			r.startTask(cl, subKey, func(taskCtx context.Context) {
				r.runPush(taskCtx, cp, "MQTT 订阅推送", spec, filter, "")
			})
		}
	}
}

func (h *mqttHook) OnUnsubscribed(cl *mqtt.Client, pk packets.Packet) {
	if cl.Net.Inline {
		return
	}
	r := h.runtime
	active := r.isSessionActive(cl)
	cp := r.currentProject()
	for _, sub := range pk.Filters {
		r.cancelSubscription(cl, sub.Filter)
		if active && cp != nil {
			r.recordLog(cp, "unsubscribe", sub.Filter, "", "")
		}
	}
}

func (h *mqttHook) OnPublish(cl *mqtt.Client, pk packets.Packet) (packets.Packet, error) {
	// 规则注入的回复同样走内联客户端，跳过以避免日志重复与规则递归触发
	if cl.Net.Inline || cl.ID == mqtt.InlineClientId {
		return pk, nil
	}
	r := h.runtime
	cp := r.currentProject()
	if cp == nil {
		return pk, nil
	}
	payload := string(pk.Payload)
	r.recordLog(cp, "receive", pk.TopicName, payload, "")
	mqttCfg := r.sessionConfig(cl)
	if mqttCfg == nil || !mqttCfg.Enabled {
		return pk, nil
	}
	for _, rule := range mqttCfg.OnPublish {
		if !mqttTopicMatches(rule.Match, pk.TopicName) {
			continue
		}
		if rule.PayloadContains != "" && !strings.Contains(payload, rule.PayloadContains) {
			continue
		}
		spec := mqttPushSpec{topic: rule.Topic, payload: rule.Payload, qos: rule.QoS, retain: rule.Retain}
		r.publishOnce(r.ctx, cp, "MQTT 自动回复", spec, pk.TopicName, payload, r.nextReplySeq(cl))
	}
	return pk, nil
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
