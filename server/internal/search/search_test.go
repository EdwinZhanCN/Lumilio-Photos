package search

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
)

func TestParseTasks(t *testing.T) {
	got, err := ParseTasks([]string{" OCR ", "Semantic", "video_semantic", "face"})
	if err != nil || !same(got, []Task{TaskOCR, TaskSemantic, TaskVideoSemantic, TaskFace}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := ParseTasks(nil); got != nil || err != nil {
		t.Errorf("none: %v, %v", got, err)
	}
	for _, bad := range [][]string{{"bioclip"}, {"nope"}, {"ocr", "BioCLIP"}, {""}} {
		if _, err := ParseTasks(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%v: %v, want a 400", bad, err)
		}
	}
}

func TestNormalizeTasks(t *testing.T) {
	for _, c := range []struct{ in, want []Task }{
		{nil, []Task{TaskSemantic, TaskOCR, TaskFace, TaskVideoSemantic}},
		{[]Task{}, []Task{TaskSemantic, TaskOCR, TaskFace, TaskVideoSemantic}},
		{[]Task{TaskVideoSemantic, TaskOCR, TaskOCR, TaskBioCLIP, "nope"}, []Task{TaskOCR, TaskVideoSemantic}},
		{[]Task{TaskBioCLIP}, []Task{}},
	} {
		if got := NormalizeTasks(c.in); !same(got, c.want) {
			t.Errorf("%v: %v, want %v", c.in, got, c.want)
		}
	}
}

func TestExpandResetTasks(t *testing.T) {
	for _, c := range []struct{ in, want []Task }{
		{[]Task{TaskSemantic}, []Task{TaskSemantic, TaskVideoSemantic}},
		{[]Task{TaskSemantic, TaskOCR}, []Task{TaskOCR, TaskSemantic, TaskVideoSemantic}},
		{[]Task{TaskSemantic, TaskVideoSemantic}, []Task{TaskSemantic, TaskVideoSemantic}},
		{[]Task{TaskOCR}, []Task{TaskOCR}},
	} {
		if got := ExpandResetTasks(c.in); !same(got, c.want) {
			t.Errorf("%v: %v, want %v", c.in, got, c.want)
		}
	}
}

func TestEnabledAndDisabledTasks(t *testing.T) {
	all := []Task{TaskSemantic, TaskBioCLIP, TaskOCR, TaskFace, TaskVideoSemantic}
	ml := ML{SemanticEnabled: true, OCREnabled: true, VideoSemanticEnabled: true}
	en := EnabledTasks(all, ml)
	if !same(en, []Task{TaskSemantic, TaskOCR, TaskVideoSemantic}) {
		t.Errorf("enabled %v", en)
	}
	if got := DisabledTasks(all, en); !same(got, []Task{TaskBioCLIP, TaskFace}) {
		t.Errorf("disabled %v", got)
	}
	// A video task needs semantic on too.
	if got := EnabledTasks([]Task{TaskVideoSemantic}, ML{VideoSemanticEnabled: true}); len(got) != 0 {
		t.Errorf("video without semantic: %v", got)
	}
	if got := EnabledTasks([]Task{TaskBioCLIP, TaskFace}, ML{BioCLIPEnabled: true, FaceEnabled: true}); len(got) != 2 {
		t.Errorf("bioclip and face: %v", got)
	}
	if got := EnabledTasks(all, ML{}); len(got) != 0 {
		t.Errorf("nothing on: %v", got)
	}
}

func TestPhotoAndVideoTasks(t *testing.T) {
	in := []Task{TaskSemantic, TaskVideoSemantic, TaskOCR, TaskFace, TaskBioCLIP}
	if got := PhotoTasks(in); !same(got, []Task{TaskSemantic, TaskOCR, TaskFace, TaskBioCLIP}) {
		t.Errorf("photo %v", got)
	}
	if got := VideoTasks(in); !same(got, []Task{TaskVideoSemantic}) {
		t.Errorf("video %v", got)
	}
}

func TestNormalizeLimit(t *testing.T) {
	for in, want := range map[int]int{-5: 200, 0: 200, 1: 1, 200: 200, 500: 500, 501: 500, 100000: 500} {
		if got := NormalizeLimit(in); got != want {
			t.Errorf("NormalizeLimit(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestPlanReindex(t *testing.T) {
	repo := id.Nth(7)
	allOn := ML{SemanticEnabled: true, OCREnabled: true, FaceEnabled: true, VideoSemanticEnabled: true}
	cases := []struct {
		name string
		in   ReindexInput
		ml   ML
		want ReindexPlan
		err  error
	}{
		{"defaults", ReindexInput{MissingOnly: true}, allOn,
			ReindexPlan{Requested: []Task{TaskSemantic, TaskOCR, TaskFace, TaskVideoSemantic}, Disabled: []Task{}, Limit: 200, MissingOnly: true, Create: true}, nil},
		{"some off", ReindexInput{Tasks: []Task{TaskOCR, TaskFace}, Limit: 50}, ML{OCREnabled: true},
			ReindexPlan{Requested: []Task{TaskOCR}, Disabled: []Task{TaskFace}, Limit: 50, Create: true}, nil},
		{"all off", ReindexInput{Tasks: []Task{TaskOCR}, MissingOnly: true}, ML{},
			ReindexPlan{Requested: []Task{}, Disabled: []Task{TaskOCR}, Limit: 200, MissingOnly: true}, nil},
		{"limit capped", ReindexInput{Tasks: []Task{TaskOCR}, Limit: 9999}, allOn,
			ReindexPlan{Requested: []Task{TaskOCR}, Disabled: []Task{}, Limit: 500, Create: true}, nil},
		{"reset expands and ignores missing_only", ReindexInput{Tasks: []Task{TaskSemantic}, ResetSemantic: true, MissingOnly: true}, allOn,
			ReindexPlan{Requested: []Task{TaskSemantic, TaskVideoSemantic}, Disabled: []Task{}, Limit: 200, Create: true}, nil},
		{"reset of one repository", ReindexInput{Repository: repo, ResetSemantic: true}, allOn, ReindexPlan{}, ErrResetNeedsGlobalScope},
		{"reset of one repository, all off", ReindexInput{Repository: repo, ResetSemantic: true}, ML{}, ReindexPlan{}, ErrResetNeedsGlobalScope},
		{"no known task", ReindexInput{Tasks: []Task{TaskBioCLIP}}, allOn, ReindexPlan{}, ErrNoTasks},
	}
	for _, c := range cases {
		got, err := PlanReindex(c.in, c.ml)
		if !errors.Is(err, c.err) {
			t.Errorf("%s: err %v, want %v", c.name, err, c.err)
			continue
		}
		if err == nil && !same(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
	// A refusal that the handler answers 400 wraps ErrInvalid; the one the old
	// service left a 500 does not (amendments 436, 438).
	if !errors.Is(ErrResetNeedsGlobalScope, ErrInvalid) || errors.Is(ErrNoTasks, ErrInvalid) || errors.Is(ErrCursor, ErrInvalid) {
		t.Error("the sentinels' classes changed")
	}
}

func TestParseCursor(t *testing.T) {
	for in, want := range map[string]int{"": 0, "0": 0, "200": 200} {
		if got, err := ParseCursor(in); err != nil || got != want {
			t.Errorf("%q: %d, %v", in, got, err)
		}
	}
	for _, bad := range []string{"-1", "x", "1.5", " 3"} {
		if _, err := ParseCursor(bad); !errors.Is(err, ErrCursor) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestNextPage(t *testing.T) {
	cases := []struct {
		missing           bool
		cands, limit, off int
		wantNext          int
		wantMore          bool
	}{
		{false, 200, 200, 0, 200, true},
		{false, 200, 200, 400, 600, true},
		{false, 199, 200, 0, 0, false},
		{false, 0, 200, 0, 0, false},
		{true, 200, 200, 0, 0, false},
		{false, 5, 0, 0, 0, false},
	}
	for _, c := range cases {
		next, more := NextPage(c.missing, c.cands, c.limit, c.off)
		if next != c.wantNext || more != c.wantMore {
			t.Errorf("%+v: %d %v", c, next, more)
		}
	}
}

func TestResetOnPage(t *testing.T) {
	sem := []Task{TaskSemantic, TaskOCR}
	if !ResetOnPage(true, 0, sem) || ResetOnPage(true, 200, sem) || ResetOnPage(false, 0, sem) || ResetOnPage(true, 0, []Task{TaskOCR}) {
		t.Error("a reset is honoured on the first page of a rebuild with the semantic task only")
	}
	// No task enabled at page time: the prepared page keeps the raw flag
	// (legacy: search/indexing/service.go:455-456).
	if !ResetOnPage(true, 0, nil) || !ResetOnPage(true, 200, nil) || ResetOnPage(false, 0, nil) {
		t.Error("with no enabled task the raw reset flag is kept at any offset")
	}
}

func TestKeysRoundTrip(t *testing.T) {
	ok := OCRKey{Source: 7, Version: 9}
	if got, err := ParseOCRKey(ok.String()); err != nil || got != ok {
		t.Errorf("ocr: %v, %v", got, err)
	}
	rk := ReindexKey{Receipt: id.Nth(42), Revision: 3}
	if got, err := ParseReindexKey(rk.String()); err != nil || got != rk {
		t.Errorf("reindex: %v, %v", got, err)
	}
	for _, bad := range []string{"", "all", "all:1", "one:1:1", "all:0:1", "all:1:0", "all:x:1", "all:1:2:3"} {
		if _, err := ParseOCRKey(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("ocr %q: %v", bad, err)
		}
	}
	for _, bad := range []string{"", "x", id.Nth(1).String(), id.Nth(1).String() + ":0", id.Nth(1).String() + ":x", "nope:1", id.Nth(1).String() + ":1:2"} {
		if _, err := ParseReindexKey(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("reindex %q: %v", bad, err)
		}
	}
}
