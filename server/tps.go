package server

import (
	"math"
	"time"
)

// tpsMeter keeps 1, 5 and 15 minute moving averages of ticks per second, the way Paper does:
// every 100 ticks the measured rate is blended into each average.
type tpsMeter struct {
	avg   [3]float64
	start time.Time
	n     int
}

var tpsDecay = [3]float64{math.Exp(-5.0 / 60), math.Exp(-5.0 / 300), math.Exp(-5.0 / 900)}

func (t *tpsMeter) reset(now time.Time) {
	t.avg = [3]float64{20, 20, 20}
	t.start = now
	t.n = 0
}

func (t *tpsMeter) tick(now time.Time) {
	t.n++
	if t.n < 100 {
		return
	}
	el := now.Sub(t.start).Seconds()
	t.start, t.n = now, 0
	if el <= 0 {
		return
	}
	cur := min(100/el, 20)
	for i := range t.avg {
		t.avg[i] = t.avg[i]*tpsDecay[i] + cur*(1-tpsDecay[i])
	}
}
