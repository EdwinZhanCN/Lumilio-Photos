// Package albums owns albums: a user's ordered collections of Assets.
// [Service] (built by [New]) creates, lists, updates, and deletes albums and
// moves Assets in and out of them; [Summary] carries an album's Asset count
// and the Asset its cover shows.
//
// A bio album keeps the species predictions of its photos. A photo that
// joins one is queued for BioCLIP when BioCLIP is enabled and a Lumen node
// offers it; a photo that leaves every bio album, by removal, deletion, or
// the album leaving the bio type, loses its predictions in the same catalog
// transaction. [Service.RebuildBioClip] queues the album's photos that still
// have none.
package albums
