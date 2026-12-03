// Package people is the HTTP transport of recognized people, registered on
// Huma through [server/internal/api/httpx] and calling
// [server/internal/people.Service].
//
// Reads (the people list, a person, their faces and face crops, their
// Assets) take an optional session and are scoped to the signed-in user's
// people, or unscoped for an administrator. Corrections (rename, merge, move
// or remove a face, cover, hidden) and the cluster rebuild need a session; a
// correction across owners is a 400, and one that empties and removes the
// person answers a null person.
//
// A person's Assets are an asset-wall query
// ([server/internal/api/assetquery]) with the person as a filter, listed
// through [server/internal/assets.Service]. Face crops are streamed from the
// Repository ([Files]) with an ETag and a day of public caching; an <img>
// without a session presents a media token ([MediaTokens]) instead.
package people
