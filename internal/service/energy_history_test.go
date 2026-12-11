package service

import (
	"testing"
	"time"

	"github.com/gregj77/GoWater/internal/models"
)

func sampleTimes(count int) []time.Time {
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	times := make([]time.Time, count)
	for i := range times {
		times[i] = base.Add(time.Duration(i) * time.Minute)
	}
	return times
}

func assertWatts(t *testing.T, samples []models.EnergySample, want []int32) {
	t.Helper()
	if len(samples) != len(want) {
		t.Fatalf("samples = %d, want %d (%+v)", len(samples), len(want), samples)
	}
	for i := range want {
		if samples[i].Watts != want[i] {
			t.Fatalf("samples[%d].watts = %d, want %d (%+v)", i, samples[i].Watts, want[i], samples)
		}
	}
}

func TestEnergyHistoryKeepsChronologicalOrder(t *testing.T) {
	history := newEnergyHistory(4)
	times := sampleTimes(4)

	for i, at := range times {
		history.add(at, int32(i*100))
	}

	samples := history.snapshot()
	assertWatts(t, samples, []int32{0, 100, 200, 300})
	for i, at := range times {
		if !samples[i].At.Equal(at) {
			t.Fatalf("samples[%d].at = %s, want %s", i, samples[i].At, at)
		}
	}
}

func TestEnergyHistoryOverwritesOldestSample(t *testing.T) {
	history := newEnergyHistory(3)
	times := sampleTimes(5)

	for i, at := range times {
		history.add(at, int32(i))
	}

	samples := history.snapshot()
	assertWatts(t, samples, []int32{2, 3, 4})
	if !samples[0].At.Equal(times[2]) {
		t.Fatalf("oldest sample = %s, want %s", samples[0].At, times[2])
	}
}

func TestEnergyHistoryIsBounded(t *testing.T) {
	history := newEnergyHistory(EnergyHistoryCapacity)
	if got := history.capacity(); got != EnergyHistoryCapacity {
		t.Fatalf("capacity = %d, want %d", got, EnergyHistoryCapacity)
	}

	for i := 0; i < EnergyHistoryCapacity+10; i++ {
		history.add(time.Now(), int32(i))
	}

	samples := history.snapshot()
	if len(samples) != EnergyHistoryCapacity {
		t.Fatalf("samples = %d, want %d", len(samples), EnergyHistoryCapacity)
	}
	if samples[len(samples)-1].Watts != int32(EnergyHistoryCapacity+9) {
		t.Fatalf("newest sample = %d", samples[len(samples)-1].Watts)
	}
}

func TestEnergyHistoryStoresUTCTimestamps(t *testing.T) {
	history := newEnergyHistory(1)
	location := time.FixedZone("CET", 3600)
	at := time.Date(2026, 1, 1, 13, 0, 0, 0, location)

	history.add(at, -700)

	samples := history.snapshot()
	if samples[0].At.Location() != time.UTC {
		t.Fatalf("location = %s, want UTC", samples[0].At.Location())
	}
	if !samples[0].At.Equal(at) {
		t.Fatalf("at = %s, want %s", samples[0].At, at)
	}
}

func TestEnergyHistorySnapshotIsCopy(t *testing.T) {
	history := newEnergyHistory(2)
	history.add(time.Now(), 480)

	snapshot := history.snapshot()
	snapshot[0].Watts = 9999

	if got := history.snapshot()[0].Watts; got != 480 {
		t.Fatalf("buffer was mutated through the snapshot: watts = %d", got)
	}
}

func TestEnergyHistoryDefaultCapacity(t *testing.T) {
	if got := newEnergyHistory(0).capacity(); got != EnergyHistoryCapacity {
		t.Fatalf("capacity = %d, want %d", got, EnergyHistoryCapacity)
	}
	if got := newEnergyHistory(-1).capacity(); got != EnergyHistoryCapacity {
		t.Fatalf("capacity = %d, want %d", got, EnergyHistoryCapacity)
	}
}

func TestEnergyHistoryEmptySnapshot(t *testing.T) {
	if got := newEnergyHistory(EnergyHistoryCapacity).snapshot(); len(got) != 0 {
		t.Fatalf("snapshot = %+v, want empty", got)
	}
}
