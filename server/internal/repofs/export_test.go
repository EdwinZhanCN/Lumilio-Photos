package repofs

// PublishCopyOpened is PublishCopy with opened run after the source is open
// and its length checked, before the copy: the one point a test can change the
// source deterministically between the two length checks.
func (a ArtifactFS) PublishCopyOpened(repo Repo, art ArtifactID, src Path, size int64, opened func()) (bool, error) {
	return a.publishCopy(repo, art, src, size, opened)
}

// Unreachable is unreachable, for a test of the classification itself.
var Unreachable = unreachable
