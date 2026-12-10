package headshot

import (
	"bytes"
	"context"
	"errors"
	"image"
	"io"
	"strings"
	"testing"
	"time"

	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/platform/db"
)

// fakeBlobs is an in-memory blobstore.Store recording what was written under which key.
type fakeBlobs struct {
	objects  map[string][]byte
	types    map[string]string
	deleted  []string
	putErr   error
	getErr   error
	deletErr error
}

func newFakeBlobs() *fakeBlobs {
	return &fakeBlobs{objects: map[string][]byte{}, types: map[string]string{}}
}

func (f *fakeBlobs) Put(_ context.Context, key, contentType string, r io.Reader, _ int64) error {
	if f.putErr != nil {
		return f.putErr
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	f.objects[key] = data
	f.types[key] = contentType
	return nil
}

func (f *fakeBlobs) Get(_ context.Context, key string) (io.ReadCloser, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	data, ok := f.objects[key]
	if !ok {
		// Mirrors the shape blobstore.IsNotFound actually recognizes, so this fake
		// exercises the real translation to ErrNotStored rather than a stand-in error.
		return nil, &s3types.NoSuchKey{}
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (f *fakeBlobs) List(_ context.Context, prefix string) ([]string, error) {
	var out []string
	for k := range f.objects {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	return out, nil
}

func (f *fakeBlobs) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err // as the S3 client: a done context sends nothing
	}
	if f.deletErr != nil {
		return f.deletErr
	}
	f.deleted = append(f.deleted, key)
	delete(f.objects, key)
	return nil
}

// fakeRepo is an in-memory pointer repository.
type fakeRepo struct {
	key        string
	uploadedAt time.Time
	sets       int
	clears     int
}

func (r *fakeRepo) GetPhoto(context.Context, int64) (db.GetUserPhotoRow, error) {
	return db.GetUserPhotoRow{
		PhotoObjectKey:  pgtype.Text{String: r.key, Valid: r.key != ""},
		PhotoUploadedAt: pgtype.Timestamptz{Time: r.uploadedAt, Valid: !r.uploadedAt.IsZero()},
	}, nil
}

func (r *fakeRepo) SetPhoto(_ context.Context, _ int64, key string) error {
	// A monotonic stamp rather than time.Now(): two uploads in the same millisecond would
	// otherwise make "the upload time advanced" flaky rather than false.
	r.key, r.sets = key, r.sets+1
	r.uploadedAt = time.Unix(1_700_000_000, 0).UTC().Add(time.Duration(r.sets) * time.Second)
	return nil
}

func (r *fakeRepo) ClearPhoto(context.Context, int64) error {
	r.key, r.uploadedAt, r.clears = "", time.Time{}, r.clears+1
	return nil
}

// expiringRepo fails the pointer write the way an expired caller deadline does.
type expiringRepo struct {
	fakeRepo
	cancel context.CancelFunc
}

func (r *expiringRepo) SetPhoto(context.Context, int64, string) error {
	r.cancel()
	return context.DeadlineExceeded
}

func TestStore_PutRemovesTheObjectWhenTheDeadlineFailsThePointer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	blobs := newFakeBlobs()
	s := &Store{blobs: blobs, repo: &expiringRepo{cancel: cancel}}
	if _, err := s.Put(ctx, 7, testImage(t)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the pointer write's error", err)
	}
	if len(blobs.objects) != 0 {
		t.Fatalf("orphaned objects left: %v", blobs.objects)
	}
}

// goneRepo is an account deleted while its first upload's pointer write failed.
type goneRepo struct{ fakeRepo }

func (goneRepo) SetPhoto(context.Context, int64, string) error { return errors.New("write failed") }

func (goneRepo) GetPhoto(context.Context, int64) (db.GetUserPhotoRow, error) {
	return db.GetUserPhotoRow{}, pgx.ErrNoRows
}

func TestStore_PutRemovesTheObjectOfADeletedAccount(t *testing.T) {
	blobs := newFakeBlobs()
	s := &Store{blobs: blobs, repo: &goneRepo{}}
	if _, err := s.Put(context.Background(), 7, testImage(t)); err == nil {
		t.Fatal("want the pointer write's error")
	}
	if len(blobs.objects) != 0 {
		t.Fatalf("object outlived the account: %v", blobs.objects)
	}
}

func TestStore_PutKeepsTheObjectAnEarlierPointerNames(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	blobs := newFakeBlobs()
	repo := &expiringRepo{cancel: cancel}
	repo.key = "photos/7"
	s := &Store{blobs: blobs, repo: repo}
	if _, err := s.Put(ctx, 7, testImage(t)); err == nil {
		t.Fatal("want the pointer write's error")
	}
	if _, ok := blobs.objects["photos/7"]; !ok {
		t.Fatal("deleted the object the existing pointer names")
	}
}

func testImage(t *testing.T) []byte {
	t.Helper()
	return encode(t, bands(300, 100, false, red, green, blue), "jpeg")
}

func TestStore_PutNormalizesAndStoresUnderTheDerivedKey(t *testing.T) {
	blobs, repo := newFakeBlobs(), &fakeRepo{}
	s := New(blobs, repo)

	meta, err := s.Put(context.Background(), 42, testImage(t))
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	if !meta.Present || meta.UploadedAt == nil {
		t.Errorf("Put returned %+v, want a present headshot with an upload time", meta)
	}
	stored, ok := blobs.objects["photos/42"]
	if !ok {
		t.Fatalf("nothing stored under photos/42, have %v", blobs.objects)
	}
	if got := blobs.types["photos/42"]; got != contentType {
		t.Errorf("content type = %q, want %q", got, contentType)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(stored))
	if err != nil {
		t.Fatalf("stored object does not decode: %v", err)
	}
	if format != "jpeg" || cfg.Width != outputEdge || cfg.Height != outputEdge {
		t.Errorf("stored %s %dx%d, want jpeg %dx%d", format, cfg.Width, cfg.Height, outputEdge, outputEdge)
	}
}

func TestStore_PutRejectsNonImageWithoutTouchingStorage(t *testing.T) {
	blobs, repo := newFakeBlobs(), &fakeRepo{}
	s := New(blobs, repo)

	if _, err := s.Put(context.Background(), 42, []byte("%PDF-1.7")); !errors.Is(err, ErrUnsupportedImage) {
		t.Fatalf("Put error = %v, want ErrUnsupportedImage", err)
	}
	if len(blobs.objects) != 0 || repo.sets != 0 {
		t.Errorf("a refused upload wrote %d objects and %d pointers, want none", len(blobs.objects), repo.sets)
	}
}

func TestStore_PutReplacesTheExistingHeadshot(t *testing.T) {
	blobs, repo := newFakeBlobs(), &fakeRepo{}
	s := New(blobs, repo)

	// Two visibly different images: identical bytes would make "replaced" indistinguishable
	// from "silently kept the first one".
	first, err := s.Put(context.Background(), 42, encode(t, bands(300, 100, false, red), "jpeg"))
	if err != nil {
		t.Fatalf("first Put: %v", err)
	}
	stored := append([]byte(nil), blobs.objects["photos/42"]...)

	second, err := s.Put(context.Background(), 42, encode(t, bands(300, 100, false, blue), "jpeg"))
	if err != nil {
		t.Fatalf("second Put: %v", err)
	}

	if len(blobs.objects) != 1 {
		t.Errorf("two uploads left %d objects, want 1 (the key is derived, not accumulated)", len(blobs.objects))
	}
	if bytes.Equal(stored, blobs.objects["photos/42"]) {
		t.Error("the second upload did not replace the stored bytes")
	}
	if got := dominant(decodeResult(t, blobs.objects["photos/42"]).At(256, 256)); got != "blue" {
		t.Errorf("stored image is %s, want blue — the newer upload is not what is stored", got)
	}
	if first.UploadedAt == nil || second.UploadedAt == nil || !second.UploadedAt.After(*first.UploadedAt) {
		t.Errorf("upload time did not advance: %v then %v", first.UploadedAt, second.UploadedAt)
	}
}

func TestStore_GetReturnsStoredBytes(t *testing.T) {
	blobs, repo := newFakeBlobs(), &fakeRepo{}
	s := New(blobs, repo)
	if _, err := s.Put(context.Background(), 42, testImage(t)); err != nil {
		t.Fatalf("Put: %v", err)
	}

	got, err := s.Get(context.Background(), 42)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !bytes.Equal(got, blobs.objects["photos/42"]) {
		t.Error("Get returned bytes other than the stored object")
	}
}

func TestStore_GetWithoutAHeadshot(t *testing.T) {
	s := New(newFakeBlobs(), &fakeRepo{})
	if _, err := s.Get(context.Background(), 42); !errors.Is(err, ErrNotStored) {
		t.Errorf("Get error = %v, want ErrNotStored", err)
	}
}

func TestStore_GetMissingObjectIsNotStored(t *testing.T) {
	// Pointer present but the bucket object is gone (e.g. a recreated MinIO volume) — the
	// blobstore-level not-found error must translate to ErrNotStored, not a raw 500.
	repo := &fakeRepo{key: "photos/42", uploadedAt: time.Now().UTC()}
	s := New(newFakeBlobs(), repo)
	if _, err := s.Get(context.Background(), 42); !errors.Is(err, ErrNotStored) {
		t.Errorf("Get error = %v, want ErrNotStored", err)
	}
}

func TestStore_DeleteClearsObjectAndPointer(t *testing.T) {
	blobs, repo := newFakeBlobs(), &fakeRepo{}
	s := New(blobs, repo)
	if _, err := s.Put(context.Background(), 42, testImage(t)); err != nil {
		t.Fatalf("Put: %v", err)
	}

	if err := s.Delete(context.Background(), 42); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(blobs.objects) != 0 || repo.clears != 1 {
		t.Errorf("after Delete: %d objects, %d pointer clears; want 0 and 1", len(blobs.objects), repo.clears)
	}
	meta, err := s.Status(context.Background(), 42)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if meta.Present {
		t.Error("Status still reports a headshot after Delete")
	}
}

func TestStore_DisabledWithoutObjectStorage(t *testing.T) {
	s := New(nil, &fakeRepo{})
	if s.Enabled() {
		t.Fatal("a store with no blobstore reports itself enabled")
	}
	ctx := context.Background()
	ops := map[string]error{
		"Put":    func() error { _, err := s.Put(ctx, 42, testImage(t)); return err }(),
		"Get":    func() error { _, err := s.Get(ctx, 42); return err }(),
		"Status": func() error { _, err := s.Status(ctx, 42); return err }(),
		"Delete": s.Delete(ctx, 42),
	}
	for name, err := range ops {
		if !errors.Is(err, ErrStorageDisabled) {
			t.Errorf("%s error = %v, want ErrStorageDisabled", name, err)
		}
	}
}

// A nil *Store — what a caller assembled without object storage holds — must answer
// rather than panic, so the render path can ask for a photo unconditionally.
func TestStore_NilReceiverIsDisabled(t *testing.T) {
	var s *Store
	if s.Enabled() {
		t.Fatal("nil store reports itself enabled")
	}
	if _, err := s.Get(context.Background(), 42); !errors.Is(err, ErrStorageDisabled) {
		t.Errorf("Get on nil store = %v, want ErrStorageDisabled", err)
	}
}
