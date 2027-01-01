//go:build !linux

package mdns

import "errors"

// The desktop apps announce with the system's own service (Bonjour, DNS-SD)
// where the server runs on macOS or Windows.
var errUnsupported = errors.New("the server announces itself on Linux only")

func openSocket() (socket, error) { return nil, errUnsupported }

func physicalLinks() ([]Link, error) { return nil, errUnsupported }
