package projection

import (
	"time"

	"lumilio.dev/server/internal/event"
)

// Policy is the numbers of one projection algorithm (legacy: policy.go).
type Policy struct {
	Version            string
	StrongGap          time.Duration
	MissingLocationGap time.Duration
	NearbyGap          time.Duration
	HardGap            time.Duration
	MaxEventDuration   time.Duration
	NearbyMeters       float64
	MaxTravelSpeedKPH  float64
	ReconcileThreshold float64
}

// V1 is events-v1, the one algorithm there is.
var V1 = Policy{
	Version:            event.AlgorithmVersion,
	StrongGap:          90 * time.Minute,
	MissingLocationGap: 3 * time.Hour,
	NearbyGap:          6 * time.Hour,
	HardGap:            12 * time.Hour,
	MaxEventDuration:   36 * time.Hour,
	NearbyMeters:       2000,
	MaxTravelSpeedKPH:  300,
	ReconcileThreshold: .40,
}
