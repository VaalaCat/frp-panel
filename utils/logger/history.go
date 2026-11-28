package logger

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	MaxLogPageBytes   = 1 << 20
	MaxLogPageEntries = 200
	logReadBlock      = 64 << 10
	logScanBudget     = 4 << 20
	logSegmentBytes   = 8 << 20
)

type LogRecord struct {
	ID        string `json:"id"`
	Timestamp int64  `json:"timestamp"`
	Package   string `json:"package"`
	Level     string `json:"level"`
	Raw       string `json:"raw"`
}

type LogQuery struct {
	Before      string
	Limit       int
	Packages    []string
	HistoryOnly bool
}

type LogFrame struct {
	Type      string      `json:"type"`
	Entries   []LogRecord `json:"entries"`
	Before    string      `json:"before,omitempty"`
	HasMore   bool        `json:"hasMore"`
	Truncated bool        `json:"truncated,omitempty"`
}

type logSegment struct {
	number uint64
	size   int64
}

// LogHistory 仅追加轮转文件；查询持有文件大小快照，在写锁之外反向读取有限块。
type LogHistory struct {
	mu       sync.Mutex
	dir      string
	maxBytes int64
	segments []logSegment
	file     *os.File
	closed   bool
}

func logCursor(number uint64, offset int64) string { return fmt.Sprintf("%020d:%020d", number, offset) }

func parseLogCursor(cursor string) (uint64, int64, error) {
	parts := strings.Split(cursor, ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid log cursor")
	}
	number, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil || number == 0 {
		return 0, 0, fmt.Errorf("invalid log cursor")
	}
	offset, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || offset < 0 {
		return 0, 0, fmt.Errorf("invalid log cursor")
	}
	return number, offset, nil
}

func (h *LogHistory) path(number uint64) string {
	return filepath.Join(h.dir, fmt.Sprintf("%020d.jsonl", number))
}

func OpenLogHistory(dir string, maxBytes int64) (*LogHistory, error) {
	if maxBytes <= 0 {
		return nil, fmt.Errorf("log retention capacity must be positive")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	names, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	h := &LogHistory{dir: dir, maxBytes: maxBytes}
	for _, name := range names {
		if name.IsDir() || !strings.HasSuffix(name.Name(), ".jsonl") {
			continue
		}
		number, err := strconv.ParseUint(strings.TrimSuffix(name.Name(), ".jsonl"), 10, 64)
		if err != nil || number == 0 || name.Name() != fmt.Sprintf("%020d.jsonl", number) {
			continue
		}
		info, err := name.Info()
		if err != nil {
			return nil, err
		}
		h.segments = append(h.segments, logSegment{number, info.Size()})
	}
	slices.SortFunc(h.segments, func(a, b logSegment) int {
		if a.number < b.number {
			return -1
		}
		if a.number > b.number {
			return 1
		}
		return 0
	})
	if len(h.segments) == 0 {
		h.segments = append(h.segments, logSegment{number: 1})
	}
	last := &h.segments[len(h.segments)-1]
	h.file, err = os.OpenFile(h.path(last.number), os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return nil, err
	}
	// 异常退出只可能留下末尾半条记录；读取有限尾块，恢复到最后一个完整换行。
	if last.size > 0 {
		start := max(int64(0), last.size-MaxLogPageBytes-1)
		tail := make([]byte, last.size-start)
		if _, err := h.file.ReadAt(tail, start); err != nil {
			h.file.Close()
			return nil, err
		}
		end := bytes.LastIndexByte(tail, '\n')
		if end < 0 && start > 0 {
			h.file.Close()
			return nil, fmt.Errorf("log tail exceeds record limit")
		}
		last.size = start + int64(end+1)
		if err := h.file.Truncate(last.size); err != nil {
			h.file.Close()
			return nil, err
		}
	}
	return h, nil
}

func (h *LogHistory) End() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	last := h.segments[len(h.segments)-1]
	return logCursor(last.number, last.size)
}

func (h *LogHistory) Append(record LogRecord) (LogRecord, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return LogRecord{}, fmt.Errorf("log history is closed")
	}
	last := &h.segments[len(h.segments)-1]
	record.ID = logCursor(last.number, last.size)
	encoded, err := json.Marshal(record)
	if err != nil {
		return LogRecord{}, err
	}
	if len(encoded)+1 > MaxLogPageBytes || int64(len(encoded)+1) > h.maxBytes {
		return LogRecord{}, fmt.Errorf("log record exceeds size limit")
	}
	segmentBytes := min(h.maxBytes, int64(logSegmentBytes), max(h.maxBytes/4, int64(MaxLogPageBytes)))
	if last.size > 0 && last.size+int64(len(encoded)+1) > segmentBytes {
		if err := h.file.Sync(); err != nil {
			return LogRecord{}, err
		}
		if err := h.file.Close(); err != nil {
			return LogRecord{}, err
		}
		number := last.number + 1
		h.file, err = os.OpenFile(h.path(number), os.O_CREATE|os.O_EXCL|os.O_RDWR|os.O_APPEND, 0600)
		if err != nil {
			h.closed = true
			return LogRecord{}, err
		}
		h.segments = append(h.segments, logSegment{number: number})
		last = &h.segments[len(h.segments)-1]
		record.ID = logCursor(last.number, 0)
		encoded, _ = json.Marshal(record)
	}
	var total int64
	for _, segment := range h.segments {
		total += segment.size
	}
	for len(h.segments) > 1 && total+int64(len(encoded)+1) > h.maxBytes {
		oldest := h.segments[0]
		if err := os.Remove(h.path(oldest.number)); err != nil {
			return LogRecord{}, err
		}
		total -= oldest.size
		h.segments = h.segments[1:]
	}
	last = &h.segments[len(h.segments)-1]
	n, err := h.file.Write(append(encoded, '\n'))
	if err != nil {
		_ = h.file.Truncate(last.size)
		return LogRecord{}, err
	}
	last.size += int64(n)
	return record, nil
}

type logReverseReader struct {
	file      *os.File
	position  int64
	buffer    []byte
	first     bool
	readBytes int
}

func (r *logReverseReader) next(ctx context.Context) ([]byte, int64, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		if r.first && len(r.buffer) > 0 {
			r.first = false
			if r.buffer[len(r.buffer)-1] == '\n' {
				r.buffer = r.buffer[:len(r.buffer)-1]
			}
		}
		if i := bytes.LastIndexByte(r.buffer, '\n'); i >= 0 {
			line, offset := r.buffer[i+1:], r.position+int64(i+1)
			r.buffer = r.buffer[:i]
			return line, offset, nil
		}
		if r.position == 0 {
			if len(r.buffer) == 0 {
				return nil, 0, io.EOF
			}
			line := r.buffer
			r.buffer = nil
			return line, 0, nil
		}
		size := min(int64(logReadBlock), r.position)
		r.position -= size
		block := make([]byte, size, size+int64(len(r.buffer)))
		if _, err := r.file.ReadAt(block, r.position); err != nil {
			return nil, 0, err
		}
		r.readBytes += len(block)
		r.buffer = append(block, r.buffer...)
		if len(r.buffer) > MaxLogPageBytes+logReadBlock {
			return nil, 0, fmt.Errorf("log record exceeds size limit")
		}
	}
}

func (h *LogHistory) Read(ctx context.Context, query LogQuery) (LogFrame, error) {
	if query.Limit == 0 {
		query.Limit = MaxLogPageEntries
	}
	if query.Limit < 1 || query.Limit > MaxLogPageEntries {
		return LogFrame{}, fmt.Errorf("log limit must be between 1 and %d", MaxLogPageEntries)
	}
	h.mu.Lock()
	segments := slices.Clone(h.segments)
	h.mu.Unlock()
	last := segments[len(segments)-1]
	number, offset := last.number, last.size
	if query.Before != "" {
		var err error
		number, offset, err = parseLogCursor(query.Before)
		if err != nil {
			return LogFrame{}, err
		}
	}
	page := LogFrame{Type: "history", Entries: []LogRecord{}, Before: logCursor(number, offset)}
	if number < segments[0].number {
		page.Truncated = true
		return page, nil
	}
	if number > last.number {
		return LogFrame{}, fmt.Errorf("log cursor is beyond saved history")
	}
	used, scanned := 0, 0
	for i := len(segments) - 1; i >= 0; i-- {
		segment := segments[i]
		if segment.number > number {
			continue
		}
		end := segment.size
		if segment.number == number {
			if offset > end {
				return LogFrame{}, fmt.Errorf("log cursor is beyond saved history")
			}
			end = offset
		}
		file, err := os.Open(h.path(segment.number))
		if os.IsNotExist(err) {
			page.Truncated = true
			break
		}
		if err != nil {
			return LogFrame{}, err
		}
		reader := logReverseReader{file: file, position: end, first: true}
		for {
			line, start, err := reader.next(ctx)
			if err == io.EOF {
				break
			}
			if err != nil {
				file.Close()
				return LogFrame{}, err
			}
			var record LogRecord
			if err := json.Unmarshal(line, &record); err != nil {
				file.Close()
				return LogFrame{}, fmt.Errorf("read log record: %w", err)
			}
			// 分页游标以实际文件位置为准，旧记录中的偏移不参与定位。
			record.ID = logCursor(segment.number, start)
			if len(query.Packages) == 0 || slices.Contains(query.Packages, record.Package) {
				if len(page.Entries) == query.Limit || used+len(line)+1 > MaxLogPageBytes {
					page.HasMore = true
					file.Close()
					slices.Reverse(page.Entries)
					return page, nil
				}
				page.Entries = append(page.Entries, record)
				used += len(line) + 1
			}
			page.Before = logCursor(segment.number, start)
			if scanned+reader.readBytes >= logScanBudget {
				page.HasMore = i > 0 || start > 0
				file.Close()
				slices.Reverse(page.Entries)
				return page, nil
			}
		}
		scanned += reader.readBytes
		file.Close()
	}
	slices.Reverse(page.Entries)
	return page, nil
}

func (h *LogHistory) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil
	}
	h.closed = true
	err := h.file.Sync()
	closeErr := h.file.Close()
	if err != nil {
		return err
	}
	return closeErr
}
