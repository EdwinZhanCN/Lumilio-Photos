package ops

import "lumilio.dev/server/internal/kernel/wait"

// RunMaintenanceOn is RunMaintenance on a machine the test reads afterwards.
func (s *Service) RunMaintenanceOn(stop wait.Deadline, m *Maintenance) { s.runMaintenance(stop, m) }
