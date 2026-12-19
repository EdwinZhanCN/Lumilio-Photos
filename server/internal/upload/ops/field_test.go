package ops_test

import (
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/upload/ops"
)

// The names of a batch part: single_{session} and chunk_{session}_{index}_{total}
// with a UUID session, an index below a positive total (legacy field_parser_test).
func TestParseFileField(t *testing.T) {
	good := map[string]ops.FileField{
		"single_" + sidA:         {Kind: ops.FieldSingle, SessionText: sidA, TotalChunks: 1},
		"chunk_" + sidA + "_0_1": {Kind: ops.FieldChunk, SessionText: sidA, ChunkIndex: 0, TotalChunks: 1},
		"chunk_" + sidA + "_2_3": {Kind: ops.FieldChunk, SessionText: sidA, ChunkIndex: 2, TotalChunks: 3},
	}
	for name, want := range good {
		got, err := ops.ParseFileField(name)
		if err != nil || got.Kind != want.Kind || got.SessionText != want.SessionText || got.ChunkIndex != want.ChunkIndex || got.TotalChunks != want.TotalChunks || got.Session.String() != sidA {
			t.Errorf("%s = %+v, %v", name, got, err)
		}
	}
	for _, name := range []string{
		"", "file", "single", "single_", "single_abc", "single_" + sidA + "_x", "chunk_" + sidA, "chunk_" + sidA + "_0",
		"chunk_" + sidA + "_x_3", "chunk_" + sidA + "_0_x", "chunk_" + sidA + "_-1_3", "chunk_" + sidA + "_0_0", "chunk_" + sidA + "_3_3",
		"chunk_abc_0_1", "multi_" + sidA,
	} {
		if got, err := ops.ParseFileField(name); err == nil {
			t.Errorf("%q parsed as %+v", name, got)
		}
	}
}

// A file is supported by its extension alone, and the canonical MIME type is
// the table's, whatever the client's content type said.
func TestValidateFile(t *testing.T) {
	for name, want := range map[string]ops.Media{
		"a.jpg": {Type: asset.Photo, Mime: "image/jpeg"}, "A.JPEG": {Type: asset.Photo, Mime: "image/jpeg"},
		"x.CR3": {Type: asset.Photo, Mime: "image/x-canon-cr3"}, "c.mov": {Type: asset.Video, Mime: "video/quicktime"},
		"m.m4v": {Type: asset.Video, Mime: "video/mp4"}, "s.flac": {Type: asset.Audio, Mime: "audio/flac"},
		"dir/with.dots.png": {Type: asset.Photo, Mime: "image/png"},
	} {
		if got, err := ops.ValidateFile(name); err != nil || got != want {
			t.Errorf("%s = %+v, %v", name, got, err)
		}
	}
	for _, name := range []string{"", "noext", "note.txt", "archive.zip", ".jpg.bak", "photo."} {
		if got, err := ops.ValidateFile(name); err == nil {
			t.Errorf("%q accepted as %+v", name, got)
		}
	}
}
