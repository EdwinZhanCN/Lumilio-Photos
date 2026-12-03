// Package duplicates is the HTTP transport of duplicate review (the
// Utilities Rail "Duplicates" page), registered on Huma through
// [server/internal/api/httpx] and calling
// [server/internal/duplicates.Service].
//
// Every operation needs a session on an initialized Server. The summary, the
// group list and one group, merge, and dismiss are scoped to the signed-in
// user's groups (an administrator's are global), so a foreign group is 404.
// Detection rebuilds a repository's pending duplicate graph and is for an
// administrator. A merge keeps the chosen Asset and moves the others into
// their repository trash; a refused move answers asset/offline,
// asset/missing, or repository/conflict, and a group already merged or
// dismissed answers 409.
package duplicates
