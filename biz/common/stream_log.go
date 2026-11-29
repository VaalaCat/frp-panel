package common

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/sirupsen/logrus"
)

type HookMgr struct {
	mu              sync.Mutex
	streams         map[string]*logStream
	history         *logger.LogHistory
	historyDir      string
	historyMaxBytes int64
	liveOffset      int64
}

type logStream struct {
	sessionID   string
	hook        *logger.StreamLogHook
	cancel      context.CancelFunc
	done        chan struct{}
	packages    []string
	historyOnly bool
}

func NewHookMgr(log *logrus.Logger) app.StreamLogHookMgr {
	return NewHookMgrWithHistory(log, "", 0)
}

func NewHookMgrWithHistory(log *logrus.Logger, dir string, maxBytes int64) app.StreamLogHookMgr {
	manager := &HookMgr{streams: make(map[string]*logStream), historyDir: dir, historyMaxBytes: maxBytes}
	log.AddHook(manager)
	return manager
}

// OpenHistory 在 Master 接受注册后打开，拒绝的重复实例不接触历史文件。
func (h *HookMgr) OpenHistory() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.history != nil || h.historyDir == "" {
		return nil
	}
	history, err := logger.OpenLogHistory(h.historyDir, h.historyMaxBytes)
	if err != nil {
		return fmt.Errorf("open node log history: %w", err)
	}
	h.history = history
	return nil
}

func (h *HookMgr) Fire(entry *logrus.Entry) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.history == nil && len(h.streams) == 0 {
		return nil
	}
	raw, err := entry.String()
	if err != nil {
		return err
	}
	pkg, _ := entry.Data["pkg"].(string)
	record := logger.LogRecord{Raw: raw, Package: pkg, Level: entry.Level.String(), Timestamp: entry.Time.UnixMilli()}
	if h.history == nil {
		// 磁盘段号从 1 开始，内存记录排在恢复后的磁盘日志之前。
		h.liveOffset = max(time.Now().UnixNano(), h.liveOffset+1)
		record.ID = fmt.Sprintf("%020d:%020d", 0, h.liveOffset)
	} else {
		record, err = h.history.Append(record)
		if err != nil {
			frame, _ := json.Marshal(map[string]string{"type": "error", "message": "Save node log history: " + err.Error()})
			for _, stream := range h.streams {
				stream.hook.Enqueue(string(frame))
			}
			return err
		}
	}
	frame, err := json.Marshal(logger.LogFrame{Type: "log", Entries: []logger.LogRecord{record}})
	if err != nil {
		return err
	}
	for _, stream := range h.streams {
		if !stream.historyOnly && (len(stream.packages) == 0 || slices.Contains(stream.packages, pkg)) {
			stream.hook.Enqueue(string(frame))
		}
	}
	return nil
}

func (h *HookMgr) SetHistory(history *logger.LogHistory) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.history = history
}
func (h *HookMgr) Levels() []logrus.Level { return logrus.AllLevels }

func (h *HookMgr) Start(ctx context.Context, sessionID string, query *logger.LogQuery, send func(string) error, closeStream func()) error {
	if sessionID == "" {
		return fmt.Errorf("log session id is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if query == nil {
		query = &logger.LogQuery{}
	}
	h.mu.Lock()
	if h.streams[sessionID] != nil {
		h.mu.Unlock()
		return fmt.Errorf("log stream is already active")
	}
	streamCtx, cancel := context.WithCancel(ctx)
	stream := &logStream{
		sessionID:   sessionID,
		hook:        logger.NewStreamLogHook(send, closeStream, query.Packages...),
		cancel:      cancel,
		done:        make(chan struct{}),
		packages:    slices.Clone(query.Packages),
		historyOnly: query.HistoryOnly,
	}
	history := h.history
	historyQuery := *query
	if history != nil && historyQuery.Before == "" {
		historyQuery.Before = history.End()
	}
	h.streams[sessionID] = stream
	h.mu.Unlock()
	// 先注册实时队列与历史截止位置，再在锁外读历史；实时记录在队列中等待历史发送。
	var initial string
	if history != nil {
		frame, err := history.Read(streamCtx, historyQuery)
		var encoded []byte
		if err == nil {
			encoded, err = json.Marshal(frame)
		}
		if err != nil {
			h.mu.Lock()
			if h.streams[sessionID] == stream {
				delete(h.streams, sessionID)
			}
			h.mu.Unlock()
			cancel()
			_ = stream.hook.Close()
			close(stream.done)
			return err
		}
		initial = string(encoded)
	} else if historyQuery.HistoryOnly {
		frame, _ := json.Marshal(logger.LogFrame{
			Type: "history", Entries: []logger.LogRecord{}, Before: "00000000000000000001:00000000000000000000",
		})
		initial = string(frame)
	}
	go func() {
		// 取消先中断 RPC Send，随后才能等待发送循环结束。
		stopCancel := context.AfterFunc(streamCtx, func() { _ = stream.hook.Close() })
		if initial == "" || send(initial) == nil {
			_ = stream.hook.Send(streamCtx)
		}
		cancel()
		stopCancel()
		h.mu.Lock()
		if h.streams[sessionID] == stream {
			delete(h.streams, sessionID)
		}
		h.mu.Unlock()
		close(stream.done)
	}()
	return nil
}

func (h *HookMgr) Stop(sessionID string) {
	h.mu.Lock()
	current := h.streams[sessionID]
	h.mu.Unlock()
	if current != nil && current.sessionID == sessionID {
		current.cancel()
		_ = current.hook.Close()
		<-current.done
	}
}

func (h *HookMgr) Close() {
	h.mu.Lock()
	streams := make([]*logStream, 0, len(h.streams))
	for _, stream := range h.streams {
		streams = append(streams, stream)
	}
	history := h.history
	h.history = nil
	h.mu.Unlock()
	for _, stream := range streams {
		stream.cancel()
		_ = stream.hook.Close()
	}
	for _, stream := range streams {
		<-stream.done
	}
	if history != nil {
		_ = history.Close()
	}
}
