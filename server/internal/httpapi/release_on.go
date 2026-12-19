//go:build release

package httpapi

// requireComplete: with -tags release (the parity gate and every shipped
// binary) a contract operation without a route stops startup (DESIGN 9.1).
const requireComplete = true
