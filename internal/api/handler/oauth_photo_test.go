package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/strelov1/freehire/internal/candidate/headshot"
)

type fakePhotos struct {
	present bool
	stored  []byte
}

func (f *fakePhotos) Status(context.Context, int64) (headshot.Meta, error) {
	return headshot.Meta{Present: f.present}, nil
}

func (f *fakePhotos) Put(_ context.Context, _ int64, data []byte) (headshot.Meta, error) {
	f.stored = data
	return headshot.Meta{Present: true}, nil
}

func TestAdoptPhoto(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("jpeg-bytes"))
	}))
	defer srv.Close()
	ctx := context.Background()

	t.Run("stores the photo of an account without one", func(t *testing.T) {
		photos := &fakePhotos{}
		if err := adoptPhoto(ctx, photos, srv.Client(), 1, srv.URL+"/p.jpg"); err != nil {
			t.Fatal(err)
		}
		if string(photos.stored) != "jpeg-bytes" {
			t.Fatalf("stored %q", photos.stored)
		}
	})

	t.Run("keeps a photo the member already has", func(t *testing.T) {
		photos := &fakePhotos{present: true}
		if err := adoptPhoto(ctx, photos, srv.Client(), 1, srv.URL+"/p.jpg"); err != nil {
			t.Fatal(err)
		}
		if photos.stored != nil {
			t.Fatal("replaced an existing headshot")
		}
	})

	t.Run("a failed download stores nothing", func(t *testing.T) {
		photos := &fakePhotos{}
		if err := adoptPhoto(ctx, photos, srv.Client(), 1, srv.URL+"/missing"); err == nil {
			t.Fatal("want an error")
		}
		if photos.stored != nil {
			t.Fatal("stored a failed download")
		}
	})
}
