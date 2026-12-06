package models

import "time"

// EnergySample is one reading of the energy-balance history. Watts is the power
// balance at At: negative means production (energy exported to the grid),
// positive means import from the grid. The history lives in memory only and is
// lost when GoWater restarts.
type EnergySample struct {
	At    time.Time `json:"at"`
	Watts int32     `json:"watts"`
}
