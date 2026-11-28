package utils

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestKeyedLockerSerializesAndReleasesKeys(t *testing.T) {
	var locker KeyedLocker[string]
	unlockFirst := locker.Lock("one")
	secondEntered := make(chan struct{})
	secondDone := make(chan struct{})
	go func() {
		unlockSecond := locker.Lock("one")
		close(secondEntered)
		unlockSecond()
		close(secondDone)
	}()

	select {
	case <-secondEntered:
		t.Fatal("同一个 key 的第二个调用不应提前进入")
	case <-time.After(20 * time.Millisecond):
	}
	unlockOther := locker.Lock("other")
	unlockOther()
	unlockFirst()
	<-secondDone
	require.Empty(t, locker.locks)
}
