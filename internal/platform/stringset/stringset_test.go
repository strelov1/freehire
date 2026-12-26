package stringset

import (
	"reflect"
	"testing"
)

func TestOf(t *testing.T) {
	if got := Of("go", "c", "go"); !reflect.DeepEqual(got, map[string]bool{"go": true, "c": true}) {
		t.Errorf("got %v", got)
	}
	if got := Of(); got == nil || len(got) != 0 {
		t.Errorf("no items must return an empty, non-nil set, got %v", got)
	}
}

func TestContainsAny(t *testing.T) {
	if !ContainsAny("remote first", []string{"office", "remote"}) {
		t.Error("want a match")
	}
	if ContainsAny("remote first", []string{"office"}) || ContainsAny("remote first", nil) {
		t.Error("want no match")
	}
}
