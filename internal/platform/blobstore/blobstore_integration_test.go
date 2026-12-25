//go:build integration

package blobstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"
)

// TestStore_RoundTrip exercises a real S3-compatible endpoint through the production
// AWS SDK for Go. Run against a live bucket or the compose S3 mock:
//
//	S3_ENDPOINT=http://localhost:9000 S3_BUCKET=hire-resumes S3_ACCESS_KEY=… S3_SECRET_KEY=… \
//		go test -tags=integration ./internal/platform/blobstore/
func TestStore_RoundTrip(t *testing.T) {
	store, err := New(Config{
		Endpoint:  os.Getenv("S3_ENDPOINT"),
		Bucket:    os.Getenv("S3_BUCKET"),
		AccessKey: os.Getenv("S3_ACCESS_KEY"),
		SecretKey: os.Getenv("S3_SECRET_KEY"),
		Region:    os.Getenv("S3_REGION"),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if store == nil {
		t.Skip("S3 not configured (set S3_ENDPOINT/S3_BUCKET/S3_ACCESS_KEY/S3_SECRET_KEY)")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	key := "_it/blobstore-roundtrip-" + rand.Text()
	want := []byte("freehire blobstore round-trip")
	t.Cleanup(func() { deleteTestObject(t, store, key) })

	if err := store.Put(ctx, key, "text/plain", bytes.NewReader(want), int64(len(want))); err != nil {
		t.Fatalf("Put: %v", err)
	}

	rc, err := store.Get(ctx, key)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	got, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("round-trip mismatch: got %q, want %q", got, want)
	}

	if err := store.Delete(ctx, key); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if rc, err := store.Get(ctx, key); err == nil {
		rc.Close()
		t.Fatal("Get after Delete should fail")
	} else if !IsNotFound(err) {
		t.Fatalf("Get after Delete: %v, want IsNotFound", err)
	}
}

// TestBucket_StreamAndPresign covers the two paths only the catalogue export uses: a
// multipart upload from a reader of unknown length and a presigned download link.
func TestBucket_StreamAndPresign(t *testing.T) {
	bucket, err := NewBucket(Config{
		Endpoint:  os.Getenv("S3_ENDPOINT"),
		Bucket:    os.Getenv("S3_BUCKET"),
		AccessKey: os.Getenv("S3_ACCESS_KEY"),
		SecretKey: os.Getenv("S3_SECRET_KEY"),
		Region:    os.Getenv("S3_REGION"),
	})
	if err != nil {
		t.Fatalf("NewBucket: %v", err)
	}
	if bucket == nil {
		t.Skip("S3 not configured (set S3_ENDPOINT/S3_BUCKET/S3_ACCESS_KEY/S3_SECRET_KEY)")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	want := bytes.Repeat([]byte("0123456789abcdef"), streamPartSize/16+1)
	key := "_it/blobstream-" + rand.Text()
	t.Cleanup(func() { deleteTestObject(t, bucket, key) })
	if err := bucket.PutStream(ctx, key, "text/plain", io.LimitReader(bytes.NewReader(want), int64(len(want)))); err != nil {
		t.Fatalf("PutStream: %v", err)
	}
	keys, err := bucket.List(ctx, key)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(keys) != 1 || keys[0] != key {
		t.Fatalf("List = %v, want [%s]", keys, key)
	}
	u, err := bucket.PresignGet(ctx, key, time.Minute)
	if err != nil {
		t.Fatalf("PresignGet: %v", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		t.Fatal("invalid presigned URL")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		t.Fatalf("GET presigned: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("presigned GET: %s", resp.Status)
	}
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read presigned body: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("presigned body: %d bytes, want %d", len(got), len(want))
	}
}

func deleteTestObject(t *testing.T, store Store, key string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := store.Delete(ctx, key); err != nil {
		t.Errorf("delete test object %s: %v", key, err)
	}
}
