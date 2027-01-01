package engine

import (
	"sync"
	"time"
)

const maxLogEntries = 500

// LogEntry 描述一次模拟服务交互，供管理台实时日志与历史查询使用。
type LogEntry struct {
	ID              int64             `json:"id"`
	Time            time.Time         `json:"time"`
	Protocol        string            `json:"protocol"`
	ProjectID       string            `json:"project_id,omitempty"`
	ProjectName     string            `json:"project_name,omitempty"`
	Method          string            `json:"method,omitempty"`
	Path            string            `json:"path"`
	Query           string            `json:"query,omitempty"`
	RequestHeaders  map[string]string `json:"request_headers,omitempty"`
	RequestBody     string            `json:"request_body,omitempty"`
	Status          int               `json:"status,omitempty"`
	DurationMs      int64             `json:"duration_ms"`
	Matched         bool              `json:"matched"`
	RouteID         string            `json:"route_id,omitempty"`
	RouteName       string            `json:"route_name,omitempty"`
	ResponseHeaders map[string]string `json:"response_headers,omitempty"`
	ResponseBody    string            `json:"response_body,omitempty"`
	Event           string            `json:"event,omitempty"`
	Message         string            `json:"message,omitempty"`
}

// LogHub 是带容量上限的内存日志仓库，支持管理台 SSE 实时订阅。
type LogHub struct {
	mu      sync.Mutex
	entries []LogEntry
	nextID  int64
	limit   int
	subs    map[chan LogEntry]struct{}
}

func NewLogHub() *LogHub {
	return &LogHub{limit: maxLogEntries, subs: make(map[chan LogEntry]struct{})}
}

// SetLimit 调整日志保留条数上限并立即裁剪已有记录。
func (h *LogHub) SetLimit(limit int) {
	if limit <= 0 {
		limit = maxLogEntries
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.limit = limit
	if len(h.entries) > limit {
		trimmed := make([]LogEntry, limit)
		copy(trimmed, h.entries[len(h.entries)-limit:])
		h.entries = trimmed
	}
}

func (h *LogHub) Add(entry LogEntry) LogEntry {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.nextID++
	entry.ID = h.nextID
	if entry.Time.IsZero() {
		entry.Time = time.Now()
	}
	h.entries = append(h.entries, entry)
	if len(h.entries) > h.limit {
		// 复制剩余部分，避免底层数组无限增长
		trimmed := make([]LogEntry, h.limit)
		copy(trimmed, h.entries[len(h.entries)-h.limit:])
		h.entries = trimmed
	}
	for ch := range h.subs {
		// 订阅者消费过慢时丢弃日志，不能阻塞模拟服务
		select {
		case ch <- entry:
		default:
		}
	}
	return entry
}

// List 返回最近的日志（新的在前）。
func (h *LogHub) List() []LogEntry {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]LogEntry, 0, len(h.entries))
	for i := len(h.entries) - 1; i >= 0; i-- {
		out = append(out, h.entries[i])
	}
	return out
}

func (h *LogHub) Clear() {
	h.mu.Lock()
	h.entries = nil
	h.mu.Unlock()
}

// Subscribe 订阅实时日志，返回只读通道与取消函数。
func (h *LogHub) Subscribe() (<-chan LogEntry, func()) {
	ch := make(chan LogEntry, 64)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	cancel := func() {
		h.mu.Lock()
		if _, ok := h.subs[ch]; ok {
			delete(h.subs, ch)
			close(ch)
		}
		h.mu.Unlock()
	}
	return ch, cancel
}
