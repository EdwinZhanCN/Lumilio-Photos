package storage

// RuntimeReasonRecoveryRequired is the reason a degraded runtime reports.
const RuntimeReasonRecoveryRequired = "storage_recovery_required"

// RuntimeFacts are the two anchors of the storage runtime.
type RuntimeFacts struct {
	HasDefaultLocation bool
	HasPrimary         bool
}

// RuntimeStatusValue is a live availability fact, separate from the bootstrap
// phase that becomes durable once setup completes.
type RuntimeStatusValue struct {
	State  RuntimeState
	Reason string
}

// RuntimeStatus is the machine storage-runtime-status: active when both the
// Default Storage Location row and the primary Repository row exist. After
// setup, one Repository's reachability does not degrade the instance.
func RuntimeStatus(f RuntimeFacts) RuntimeStatusValue {
	if f.HasDefaultLocation && f.HasPrimary {
		return RuntimeStatusValue{State: RuntimeActive}
	}
	return RuntimeStatusValue{State: RuntimeDegraded, Reason: RuntimeReasonRecoveryRequired}
}
