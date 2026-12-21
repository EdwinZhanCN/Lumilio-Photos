package ops

import (
	"errors"
	"slices"
	"testing"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/search"
)

func TestMaintainVectors(t *testing.T) {
	model := search.Training{Outcome: search.TrainOK, Model: []byte{1}, Config: "{}", Rows: 6000}
	cases := []struct {
		name      string
		row       search.VectorRow
		trained   search.Training
		trainErr  error
		calls     []string
		maintains []search.Train
	}{
		{"nothing due", search.VectorRow{Mode: search.ModeFlat, RowCount: 6000}, model, nil,
			[]string{"VectorRow"}, nil},
		{"a step that does not train", search.VectorRow{Mode: search.ModeFlat, RowCount: 10, Pending: true}, model, nil,
			[]string{"VectorRow", "MaintainVectors"}, []search.Train{search.TrainDeferred}},
		{"a step that trains", search.VectorRow{Mode: search.ModeFlat, RowCount: 6000, Pending: true}, model, nil,
			[]string{"VectorRow", "TrainVectors", "MaintainVectors"}, []search.Train{search.TrainOK}},
		{"a training that fails", search.VectorRow{Mode: search.ModeANN, RowCount: 20000, Trained: 9000, Pending: true}, search.Training{}, errors.New("boom"),
			[]string{"VectorRow", "TrainVectors", "MaintainVectors"}, []search.Train{search.TrainFailed}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeCatalog{vectorRow: c.row, training: c.trained, trainErr: c.trainErr}
			s := New(Config{Catalog: f, Clock: clock.NewFake(day)})
			if err := s.MaintainVectors(dl()); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(f.calls, c.calls) {
				t.Errorf("calls %v, want %v", f.calls, c.calls)
			}
			var got []search.Train
			for _, m := range f.maintained {
				got = append(got, m.Outcome)
			}
			if !slices.Equal(got, c.maintains) {
				t.Errorf("outcomes %v, want %v", got, c.maintains)
			}
		})
	}
}
