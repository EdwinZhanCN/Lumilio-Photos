package app

import "testing"

func TestProvideIsPerGenerationAndOnce(t *testing.T) {
	g := &Gen{}
	n := 7
	if err := Provide(g, &n); err != nil {
		t.Fatal(err)
	}
	if err := Provide(g, "x"); err != nil {
		t.Fatal(err)
	}
	if got, err := Provided[*int](g); err != nil || got != &n {
		t.Fatalf("*int: %v, %v", got, err)
	}
	if got, err := Provided[string](g); err != nil || got != "x" {
		t.Fatalf("string: %q, %v", got, err)
	}
	m := 8
	if err := Provide(g, &m); err == nil {
		t.Fatal("second *int accepted")
	} else if want := "app: *int is provided twice"; err.Error() != want {
		t.Fatalf("second *int error = %q, want %q", err.Error(), want)
	}
	if got, _ := Provided[*int](g); got != &n {
		t.Fatal("refused Provide replaced the first value")
	}
	if _, err := Provided[*bool](g); err == nil {
		t.Fatal("Provided[*bool] returned without a provider")
	} else if want := "app: nothing provides *bool to this wiring"; err.Error() != want {
		t.Fatalf("Provided[*bool] error = %q, want %q", err.Error(), want)
	}
	if _, err := Provided[*int](&Gen{}); err == nil {
		t.Fatal("a fresh Gen answered Provided[*int]")
	}
}
