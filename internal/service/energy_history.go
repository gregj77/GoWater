package service

import (
	"time"

	"github.com/gregj77/GoWater/internal/models"
)

// EnergyHistoryCapacity is the number of meter readings kept in memory. One
// sample is stored per adapter read (GOWATER_ENERGY_READ_INTERVAL, 45 s by
// default), so 512 points cover roughly 6.5 hours of history.
const EnergyHistoryCapacity = 512

// energyHistory is a fixed-size ring buffer of meter readings. It is not
// goroutine-safe on its own; TankService guards it with its mutex.
type energyHistory struct {
	samples []models.EnergySample
	next    int
	full    bool
}

func newEnergyHistory(capacity int) *energyHistory {
	if capacity <= 0 {
		capacity = EnergyHistoryCapacity
	}
	return &energyHistory{samples: make([]models.EnergySample, capacity)}
}

// add stores one reading, overwriting the oldest sample once the buffer is full.
func (h *energyHistory) add(at time.Time, watts int32) {
	h.samples[h.next] = models.EnergySample{At: at.UTC(), Watts: watts}
	h.next++
	if h.next >= len(h.samples) {
		h.next = 0
		h.full = true
	}
}

// snapshot returns the buffered samples oldest first. The result is a copy, so
// callers can hand it to an HTTP handler without holding the cache lock.
func (h *energyHistory) snapshot() []models.EnergySample {
	size := h.next
	if h.full {
		size = len(h.samples)
	}
	out := make([]models.EnergySample, 0, size)
	if h.full {
		out = append(out, h.samples[h.next:]...)
	}
	return append(out, h.samples[:h.next]...)
}

// capacity returns the number of samples the buffer holds.
func (h *energyHistory) capacity() int { return len(h.samples) }
