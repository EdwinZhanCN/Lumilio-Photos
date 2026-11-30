// Package people is the face capability: detected faces of an Asset, their
// crops, and the face clusters a person sees as People.
//
// [Service] (built by [New]) lists and reads people ([Person], [PersonFace],
// [PersonFaceCrop]) and applies a person's corrections: rename, merge, move
// or remove a face, cover, and hidden. A correction that would put two
// owners' faces in one cluster fails with [ErrCrossOwner].
// [Service.RebuildFaceClusters] reclusters a scope with HDBSCAN in bounded
// publishes and reports a [FaceClusterRebuildResult].
//
// Face results reach the catalog through the commit coordinator in three
// steps. [PublishFaceCrops] cuts every detected face out of the source image
// and publishes it as an immutable faces artifact ([FaceCrops]) before any
// transaction opens. [Service.PlanFaceRecognition] reads the faces'
// neighbourhood on the query-only pool as a [FaceRecognitionPlan].
// [Service.ApplyFaceResultsTx] then writes the result in the coordinator's
// transaction: recognition is incremental DBSCAN decided from the plan and
// bounded, keyed re-reads, ordered by SQLite's single writer, so no lock is
// taken and a stale plan never names a cluster that no longer holds its face.
//
// On any face re-detection, including a model upgrade,
// captureManualFaceAssignments runs before old faces are removed.
// reapplyManualFaceAssignments matches positive overlaps in descending IoU
// order, with each face and assignment used at most once: IoU >= 0.5 stays
// manual; smaller positive overlap becomes an unconfirmed automatic member.
// Empty people are dissolved only after assignments are reapplied.
package people
