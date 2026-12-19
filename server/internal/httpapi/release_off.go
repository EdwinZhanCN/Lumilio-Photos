//go:build !release

package httpapi

// requireComplete is false in the build without the tag release: a contract
// operation no wired unit claims answers 501 bootstrap/not-implemented
// (DESIGN 9.1, amendment 148).
const requireComplete = false
