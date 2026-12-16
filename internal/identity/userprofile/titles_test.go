package userprofile_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/identity/userprofile"
)

func TestNormalizeTitles(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"folds whitespace", []string{"  Senior   Product\tManager "}, []string{"Senior Product Manager"}},
		{"drops the title search's quotes", []string{`"Product Owner"`, `Head of "Growth"`}, []string{"Product Owner", "Head of Growth"}},
		{"drops blanks", []string{"", "   ", `""`, "Product Owner"}, []string{"Product Owner"}},
		{"keeps the first spelling of a repeat", []string{"Product Owner", "product  owner", "PRODUCT OWNER"}, []string{"Product Owner"}},
		{"an empty list clears", nil, []string{}},
	}
	for _, c := range cases {
		got, err := userprofile.NormalizeTitles(c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got == nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: NormalizeTitles(%q) = %#v, want %#v", c.name, c.in, got, c.want)
		}
	}
}

func TestNormalizeTitles_Bounds(t *testing.T) {
	six := []string{"A", "B", "C", "D", "E", "F"}
	if _, err := userprofile.NormalizeTitles(six); !errors.Is(err, userprofile.ErrTooManyTitles) {
		t.Errorf("six titles: err = %v, want ErrTooManyTitles", err)
	}
	// Repeats do not count towards the cap.
	if got, err := userprofile.NormalizeTitles(append(six[:5:5], "a", "b")); err != nil || len(got) != 5 {
		t.Errorf("five titles and two repeats: %v, %v", got, err)
	}
	if _, err := userprofile.NormalizeTitles([]string{strings.Repeat("я", 101)}); !errors.Is(err, userprofile.ErrInvalidTitle) {
		t.Errorf("101 characters: err = %v, want ErrInvalidTitle", err)
	}
	if _, err := userprofile.NormalizeTitles([]string{strings.Repeat("я", 100)}); err != nil {
		t.Errorf("100 characters: %v", err)
	}
	// Five long Latin titles fit the alert's query; five long Cyrillic ones, six times longer
	// once URL-encoded, do not.
	latin := make([]string, 5)
	cyrillic := make([]string, 5)
	for i := range latin {
		latin[i] = fmt.Sprintf("%d %s", i, strings.Repeat("x", 98))
		cyrillic[i] = fmt.Sprintf("%d %s", i, strings.Repeat("я", 40))
	}
	if _, err := userprofile.NormalizeTitles(latin); err != nil {
		t.Errorf("five 100-character Latin titles: %v", err)
	}
	if _, err := userprofile.NormalizeTitles(cyrillic); !errors.Is(err, userprofile.ErrTitlesTooLong) {
		t.Errorf("five 42-character Cyrillic titles: err = %v, want ErrTitlesTooLong", err)
	}
	if _, err := userprofile.NormalizeTitles(cyrillic[:3]); err != nil {
		t.Errorf("three of them: %v", err)
	}
}

func TestSetTitles_StoresTheNormalizedList(t *testing.T) {
	repo := &fakeRepo{}
	svc := userprofile.New(repo)
	p, err := svc.SetTitles(context.Background(), 7, []string{" Product Owner ", "product owner", "Product Manager"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Product Owner", "Product Manager"}
	if !slices.Equal(repo.titles, want) || !slices.Equal(p.Titles, want) {
		t.Errorf("stored %v, returned %v, want %v", repo.titles, p.Titles, want)
	}
	if _, err := svc.SetTitles(context.Background(), 7, []string{"A", "B", "C", "D", "E", "F"}); !errors.Is(err, userprofile.ErrTooManyTitles) {
		t.Errorf("err = %v, want ErrTooManyTitles", err)
	}
}
