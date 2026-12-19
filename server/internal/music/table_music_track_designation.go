package music

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine music-track-designation (DESIGN 5.3): the cells of
// migration/design/machines/music-track-designation.md, checked cell by cell by tabletest.Conform.

// DesignationState is a state of music-track-designation; its text is the row label of the machine file.
type DesignationState string

// DesignationEvent is an event of music-track-designation; its text is the column of the machine file.
type DesignationEvent string

// States of music-track-designation.
const (
	DesignationAbsent DesignationState = "Absent"
	DesignationMusic  DesignationState = "music"
	DesignationOther  DesignationState = "other"
)

// Events of music-track-designation.
const (
	DesOnAssetAudioCreated  DesignationEvent = "asset-audio-created"
	DesOnAssetNoLongerAudio DesignationEvent = "asset-no-longer-audio"
	DesOnSetMusic           DesignationEvent = "set-designation-music"
	DesOnSetOther           DesignationEvent = "set-designation-other"
	DesOnSync               DesignationEvent = "sync"
	DesOnResetOverrides     DesignationEvent = "reset-overrides"
	DesOnAssetOwnerOrType   DesignationEvent = "asset-owner-or-type-update"
	DesOnPatchTrack         DesignationEvent = "patch-track"
	DesOnAssetDelete        DesignationEvent = "asset-delete"
	DesOnRestart            DesignationEvent = "restart"
)

// staleRevision is the refusal of the revision fence [G1] of the set and patch
// cells: UpdateMusicTrack ... AND revision = expected_revision matches no row
// (music.sql:138-160, service.go:997-999; amendment 496).
const staleRevision = "ErrConflict -> 409: the track's revision is not the expected one"

var designationTableStates = []DesignationState{DesignationAbsent, DesignationMusic, DesignationOther}
var designationTableEvents = []DesignationEvent{DesOnAssetAudioCreated, DesOnAssetNoLongerAudio, DesOnSetMusic, DesOnSetOther, DesOnSync, DesOnResetOverrides, DesOnAssetOwnerOrType, DesOnPatchTrack, DesOnAssetDelete, DesOnRestart}

// DesignationTable is migration/design/machines/music-track-designation.md.
var DesignationTable = table.New("music-track-designation", designationTableStates, designationTableEvents,
	// Absent
	table.Go(DesignationAbsent, DesOnAssetAudioCreated, DesignationMusic),
	table.Go(DesignationAbsent, DesOnAssetNoLongerAudio, DesignationAbsent),
	table.Refuse[DesignationState, DesignationEvent](DesignationAbsent, DesOnSetMusic, "no track"),
	table.Refuse[DesignationState, DesignationEvent](DesignationAbsent, DesOnSetOther, "no track"),
	table.Go(DesignationAbsent, DesOnSync, DesignationAbsent),
	table.Refuse[DesignationState, DesignationEvent](DesignationAbsent, DesOnResetOverrides, "no track"),
	table.Go(DesignationAbsent, DesOnAssetOwnerOrType, DesignationMusic),
	table.Refuse[DesignationState, DesignationEvent](DesignationAbsent, DesOnPatchTrack, "no track"),
	table.Go(DesignationAbsent, DesOnAssetDelete, DesignationAbsent),
	table.Go(DesignationAbsent, DesOnRestart, DesignationAbsent),
	// music
	table.Go(DesignationMusic, DesOnAssetAudioCreated, DesignationMusic),
	table.Go(DesignationMusic, DesOnAssetNoLongerAudio, DesignationAbsent),
	table.Go(DesignationMusic, DesOnSetMusic, DesignationMusic).OrRefuse(staleRevision),
	table.Go(DesignationMusic, DesOnSetOther, DesignationOther).OrRefuse(staleRevision),
	table.Go(DesignationMusic, DesOnSync, DesignationMusic, DesignationOther),
	table.Go(DesignationMusic, DesOnResetOverrides, DesignationMusic),
	table.Go(DesignationMusic, DesOnAssetOwnerOrType, DesignationMusic),
	table.Go(DesignationMusic, DesOnPatchTrack, DesignationMusic, DesignationOther).OrRefuse(staleRevision),
	table.Go(DesignationMusic, DesOnAssetDelete, DesignationAbsent),
	table.Go(DesignationMusic, DesOnRestart, DesignationMusic),
	// other
	table.Go(DesignationOther, DesOnAssetAudioCreated, DesignationOther),
	table.Go(DesignationOther, DesOnAssetNoLongerAudio, DesignationAbsent),
	table.Go(DesignationOther, DesOnSetMusic, DesignationMusic).OrRefuse(staleRevision),
	table.Go(DesignationOther, DesOnSetOther, DesignationOther).OrRefuse(staleRevision),
	table.Go(DesignationOther, DesOnSync, DesignationOther),
	table.Go(DesignationOther, DesOnResetOverrides, DesignationMusic),
	table.Go(DesignationOther, DesOnAssetOwnerOrType, DesignationOther),
	table.Go(DesignationOther, DesOnPatchTrack, DesignationMusic, DesignationOther).OrRefuse(staleRevision),
	table.Go(DesignationOther, DesOnAssetDelete, DesignationAbsent),
	table.Go(DesignationOther, DesOnRestart, DesignationOther),
)
