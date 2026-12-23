package models

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// EnergySample is one reading of the energy-balance history. Watts is the power
// balance at At: negative means production (energy exported to the grid),
// positive means import from the grid. The history lives in memory only and is
// lost when GoWater restarts.
type EnergySample struct {
	At    time.Time `json:"at"`
	Watts int32     `json:"watts"`
}

// ParseWatts converts a raw CURRENT_POWER payload into whole watts.
//
// The adapter carries every value as a string and serialises CURRENT_POWER like
// the Java Float behind it, so the plain "150" and the float formatting "956.0"
// (and "-700.5") are all valid inputs. Fractional watts are rounded to the
// nearest integer, and values that do not fit an int32 are rejected instead of
// silently wrapping around.
func ParseWatts(raw string) (int32, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, fmt.Errorf("parse watts %q: empty value", raw)
	}

	// Integers keep their exact value (and the cheap fast path).
	if watts, err := strconv.ParseInt(trimmed, 10, 32); err == nil {
		return int32(watts), nil
	}

	watts, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return 0, fmt.Errorf("parse watts %q: %w", raw, err)
	}

	rounded := math.Round(watts)
	if rounded > math.MaxInt32 || rounded < math.MinInt32 {
		return 0, fmt.Errorf("parse watts %q: out of int32 range", raw)
	}
	return int32(rounded), nil
}
