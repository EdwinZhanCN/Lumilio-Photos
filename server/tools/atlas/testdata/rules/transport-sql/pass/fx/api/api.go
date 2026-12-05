package api

import "fx/capability"

// Handler maps a capability answer.
func Handler(service *capability.Service) string { return service.User() }
