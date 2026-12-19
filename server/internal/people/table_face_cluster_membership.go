package people

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine face-cluster-membership (DESIGN 5.3): the cells of
// migration/design/machines/face-cluster-membership.md, checked cell by cell by tabletest.Conform.

// MemberState is a state of face-cluster-membership; its text is the row label of the machine file.
type MemberState string

// MemberEvent is an event of face-cluster-membership; its text is the column of the machine file.
type MemberEvent string

// States of face-cluster-membership.
const (
	// MemberNone is the pseudo-Initial state: no face_items row has ever had
	// the id (AUTOINCREMENT, never reused). It is the source of detect only; a
	// face id that names no row is MemberGone (amendment 514).
	MemberNone        MemberState = "(none)"
	MemberUnclustered MemberState = "Unclustered"
	MemberAutomatic   MemberState = "automatic"
	MemberManual      MemberState = "manual"
	MemberGone        MemberState = "Gone"
)

// Events of face-cluster-membership.
const (
	MemRecognizeAssign  MemberEvent = "recognize-assign"
	MemMove             MemberEvent = "move"
	MemRemove           MemberEvent = "remove"
	MemMerge            MemberEvent = "merge"
	MemRedetect         MemberEvent = "redetect"
	MemCarryOver        MemberEvent = "carry-over"
	MemRebuildReset     MemberEvent = "rebuild-reset"
	MemClusterDelete    MemberEvent = "cluster-delete"
	MemAssetDelete      MemberEvent = "asset-delete"
	MemRestart          MemberEvent = "restart"
	MemRepositoryDelete MemberEvent = "repository-delete"
	MemDetect           MemberEvent = "detect"
)

var memberTableStates = []MemberState{MemberNone, MemberUnclustered, MemberAutomatic, MemberManual, MemberGone}
var memberTableEvents = []MemberEvent{MemRecognizeAssign, MemMove, MemRemove, MemMerge, MemRedetect, MemCarryOver, MemRebuildReset, MemClusterDelete, MemAssetDelete, MemRestart, MemRepositoryDelete, MemDetect}

// moveRefusal is the two refusals of a live face x move, in this order: the
// face lookup's 404, then ErrCrossOwner (amendment 560).
const moveRefusal = "404: GetFaceForCorrectionScoped finds no face: its Asset is not active or it has no Repository, faces_04.sql:75-76; " +
	"ErrCrossOwner -> 400: the face's Asset owner is not the target person's, service.go:829-833"

// MemberTable is migration/design/machines/face-cluster-membership.md.
var MemberTable = table.New("face-cluster-membership", memberTableStates, memberTableEvents,
	// (none): the source of detect; its other cells are Gone's refusals (amendment 514)
	table.Refuse[MemberState, MemberEvent](MemberNone, MemRecognizeAssign, "no face row; FK"),
	table.Refuse[MemberState, MemberEvent](MemberNone, MemMove, "404"),
	table.Refuse[MemberState, MemberEvent](MemberNone, MemRemove, "404"),
	table.Refuse[MemberState, MemberEvent](MemberNone, MemMerge, ""),
	table.Refuse[MemberState, MemberEvent](MemberNone, MemRedetect, ""),
	table.Refuse[MemberState, MemberEvent](MemberNone, MemCarryOver, ""),
	table.Refuse[MemberState, MemberEvent](MemberNone, MemRebuildReset, ""),
	table.Refuse[MemberState, MemberEvent](MemberNone, MemClusterDelete, ""),
	table.Refuse[MemberState, MemberEvent](MemberNone, MemAssetDelete, ""),
	table.Refuse[MemberState, MemberEvent](MemberNone, MemRestart, ""),
	table.Go(MemberNone, MemRepositoryDelete, MemberNone),
	table.Go(MemberNone, MemDetect, MemberUnclustered),
	// Unclustered
	table.Go(MemberUnclustered, MemRecognizeAssign, MemberAutomatic),
	table.Go(MemberUnclustered, MemMove, MemberManual).OrRefuse(moveRefusal),
	table.Refuse[MemberState, MemberEvent](MemberUnclustered, MemRemove, "GetPersonFaceScoped finds no membership -> 404, service.go:870-877"),
	table.Refuse[MemberState, MemberEvent](MemberUnclustered, MemMerge, "not a member"),
	table.Go(MemberUnclustered, MemRedetect, MemberGone),
	table.Go(MemberUnclustered, MemCarryOver, MemberAutomatic, MemberManual),
	table.Go(MemberUnclustered, MemRebuildReset, MemberUnclustered),
	table.Go(MemberUnclustered, MemClusterDelete, MemberUnclustered),
	table.Go(MemberUnclustered, MemAssetDelete, MemberGone),
	table.Go(MemberUnclustered, MemRestart, MemberUnclustered),
	table.Go(MemberUnclustered, MemRepositoryDelete, MemberGone),
	table.Go(MemberUnclustered, MemDetect, MemberUnclustered),
	// automatic
	table.Go(MemberAutomatic, MemRecognizeAssign, MemberAutomatic),
	table.Go(MemberAutomatic, MemMove, MemberManual, MemberAutomatic).OrRefuse(moveRefusal),
	table.Go(MemberAutomatic, MemRemove, MemberUnclustered).OrRefuse("GetPersonFaceScoped finds no membership of the named person -> 404"),
	table.Go(MemberAutomatic, MemMerge, MemberManual),
	table.Go(MemberAutomatic, MemRedetect, MemberGone),
	table.Go(MemberAutomatic, MemCarryOver, MemberAutomatic),
	table.Go(MemberAutomatic, MemRebuildReset, MemberUnclustered),
	table.Go(MemberAutomatic, MemClusterDelete, MemberUnclustered),
	table.Go(MemberAutomatic, MemAssetDelete, MemberGone),
	table.Go(MemberAutomatic, MemRestart, MemberAutomatic),
	table.Go(MemberAutomatic, MemRepositoryDelete, MemberGone),
	table.Go(MemberAutomatic, MemDetect, MemberAutomatic),
	// manual
	table.Go(MemberManual, MemRecognizeAssign, MemberManual),
	table.Go(MemberManual, MemMove, MemberManual).OrRefuse(moveRefusal),
	table.Go(MemberManual, MemRemove, MemberUnclustered).OrRefuse("GetPersonFaceScoped finds no membership of the named person -> 404"),
	table.Go(MemberManual, MemMerge, MemberManual),
	table.Go(MemberManual, MemRedetect, MemberGone),
	table.Go(MemberManual, MemCarryOver, MemberManual),
	table.Go(MemberManual, MemRebuildReset, MemberManual),
	table.Go(MemberManual, MemClusterDelete, MemberUnclustered),
	table.Go(MemberManual, MemAssetDelete, MemberGone),
	table.Go(MemberManual, MemRestart, MemberManual),
	table.Go(MemberManual, MemRepositoryDelete, MemberGone),
	table.Go(MemberManual, MemDetect, MemberManual),
	// Gone
	table.Refuse[MemberState, MemberEvent](MemberGone, MemRecognizeAssign, "no face row; FK"),
	table.Refuse[MemberState, MemberEvent](MemberGone, MemMove, "404"),
	table.Refuse[MemberState, MemberEvent](MemberGone, MemRemove, "404"),
	table.Refuse[MemberState, MemberEvent](MemberGone, MemMerge, ""),
	table.Refuse[MemberState, MemberEvent](MemberGone, MemRedetect, ""),
	table.Refuse[MemberState, MemberEvent](MemberGone, MemCarryOver, ""),
	table.Refuse[MemberState, MemberEvent](MemberGone, MemRebuildReset, ""),
	table.Refuse[MemberState, MemberEvent](MemberGone, MemClusterDelete, ""),
	table.Refuse[MemberState, MemberEvent](MemberGone, MemAssetDelete, ""),
	table.Refuse[MemberState, MemberEvent](MemberGone, MemRestart, ""),
	table.Go(MemberGone, MemRepositoryDelete, MemberGone),
	table.Go(MemberGone, MemDetect, MemberGone),
)
