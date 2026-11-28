package logger

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/sirupsen/logrus"
)

type StreamLogHook struct {
	logs        chan string
	done        chan struct{}
	closeOnce   sync.Once
	send        func(string) error
	closeStream func()
	pkgs        map[string]bool
	queuedBytes atomic.Int64
}

func NewStreamLogHook(send func(string) error, closeStream func(), pkgs ...string) *StreamLogHook {
	filter := make(map[string]bool, len(pkgs))
	for _, pkg := range pkgs {
		if pkg != "" {
			filter[pkg] = true
		}
	}
	return &StreamLogHook{logs: make(chan string, 4096), done: make(chan struct{}), send: send, closeStream: closeStream, pkgs: filter}
}

func (s *StreamLogHook) Fire(entry *logrus.Entry) error {
	select {
	case <-s.done:
		return nil
	default:
	}
	if len(s.pkgs) > 0 {
		pkg, _ := entry.Data["pkg"].(string)
		if !s.pkgs[pkg] {
			return nil
		}
	}
	line, err := entry.String()
	if err != nil {
		return err
	}
	s.Enqueue(line)
	return nil
}

// Enqueue 只入有界队列；慢订阅关闭自身，由查看者从本地历史补读。
func (s *StreamLogHook) Enqueue(line string) bool {
	if s.queuedBytes.Add(int64(len(line))) > 8<<20 {
		s.queuedBytes.Add(-int64(len(line)))
		_ = s.Close()
		return false
	}
	select {
	case <-s.done:
		s.queuedBytes.Add(-int64(len(line)))
		return false
	case s.logs <- line:
		return true
	default:
		s.queuedBytes.Add(-int64(len(line)))
		_ = s.Close()
		return false
	}
}

func (s *StreamLogHook) Close() error {
	s.closeOnce.Do(func() { close(s.done); s.closeStream() })
	return nil
}

func (s *StreamLogHook) Send(ctx context.Context) error {
	defer s.Close()
	for {
		select {
		case <-s.done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		select {
		case <-s.done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case line := <-s.logs:
			s.queuedBytes.Add(-int64(len(line)))
			if err := s.send(line); err != nil {
				return err
			}
		}
	}
}
func (s *StreamLogHook) Levels() []logrus.Level { return logrus.AllLevels }
