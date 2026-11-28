package agent

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestHostMetricsRates(t *testing.T) {
	start := time.Now()
	for _, test := range []struct {
		name  string
		prev  uint64
		next  uint64
		time  time.Time
		rate  float64
		valid bool
	}{
		{"rx", 100, 400, start, 10, true},
		{"tx", 100, 700, start, 20, true},
		{"zero", 100, 100, start, 0, true},
		{"reset", 100, 1, start, 0, false},
		{"first", 0, 100, time.Time{}, 0, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			rate := hostMetricsRate(test.prev, test.next, test.time, start.Add(30*time.Second))
			if test.valid {
				require.NotNil(t, rate)
				require.Equal(t, test.rate, *rate)
			} else {
				require.Nil(t, rate)
			}
		})
	}
}
