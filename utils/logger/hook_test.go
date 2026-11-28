package logger

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

func TestStreamLogHookFullBufferAndCancel(t *testing.T) {
	log := logrus.New()
	log.SetOutput(io.Discard)
	hook := NewStreamLogHook(func(string) error { return nil }, func() {}, "frp")
	log.AddHook(hook)
	done := make(chan struct{})
	go func() {
		for i := 0; i < 4097; i++ {
			log.WithField("pkg", "frp").Info("buffered")
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("full log buffer blocked logger")
	}
	var writers sync.WaitGroup
	for i := 0; i < 4; i++ {
		writers.Add(1)
		go func() {
			defer writers.Done()
			for n := 0; n < 100; n++ {
				log.WithField("pkg", "frp").Info("racing close")
			}
		}()
	}
	require.NoError(t, hook.Close())
	require.NoError(t, hook.Close())
	writers.Wait()
	require.NoError(t, hook.Send(context.Background()))
}
