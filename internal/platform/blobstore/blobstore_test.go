package blobstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// Each upload has its own key, even two at the same instant on a coarse clock: a refused upload
// deletes its own object, which must never be the winner's.
func TestResumeUploadKey_UniquePerUploadUnderTheUsersPrefix(t *testing.T) {
	at := time.Unix(1_700_000_000, 5)
	a, b := ResumeUploadKey(7, at), ResumeUploadKey(7, at)
	if a == b {
		t.Errorf("two uploads at one instant share the key %q", a)
	}
	if !strings.HasPrefix(a, "resumes/7-1700000000000000005-") {
		t.Errorf("ResumeUploadKey = %q, want it under resumes/7-<nanos>-", a)
	}
	if strings.HasPrefix(ResumeUploadKey(12, at), ResumeUploadPrefix(1)) {
		t.Error("user 1's prefix matches user 12's keys")
	}
}

type listingStore struct {
	Store
	keys []string
}

func (s listingStore) List(_ context.Context, prefix string) ([]string, error) {
	var out []string
	for _, k := range s.keys {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	return out, nil
}

// Account deletion's list: every upload object of the user and the legacy key, nobody else's.
func TestResumeObjectKeys_EveryObjectOfTheUserAndNoOneElses(t *testing.T) {
	s := listingStore{keys: []string{"resumes/7-1-a", "resumes/7-2-b", "resumes/70-1-c", "resumes/7", "photos/7"}}
	got, err := ResumeObjectKeys(context.Background(), s, 7)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"resumes/7-1-a", "resumes/7-2-b", "resumes/7"}; !slices.Equal(got, want) {
		t.Errorf("ResumeObjectKeys = %v, want %v", got, want)
	}
}

func TestPhotoKey_DerivedFromUserID(t *testing.T) {
	if got := PhotoKey(7); got != "photos/7" {
		t.Errorf("PhotoKey(7) = %q, want photos/7", got)
	}
}

func TestPhotoKey_DoesNotCollideWithResumeKey(t *testing.T) {
	// The two per-user objects share a bucket, so their prefixes must differ — a
	// collision would have an upload silently overwrite the stored CV.
	if key := ResumeUploadKey(7, time.Unix(0, 0)); strings.HasPrefix(key, "photos/") {
		t.Errorf("a résumé key %q shares the photos prefix", key)
	}
}

func TestNew_UnconfiguredReturnsNilStore(t *testing.T) {
	cases := []Config{
		{},
		{Endpoint: "https://hel1.example.com"}, // missing the rest
		{Endpoint: "https://hel1.example.com", Bucket: "b"},                  // missing keys
		{Endpoint: "https://hel1.example.com", Bucket: "b", AccessKey: "ak"}, // missing secret
	}
	for i, c := range cases {
		store, err := New(c)
		if err != nil {
			t.Fatalf("case %d: New returned error for unconfigured: %v", i, err)
		}
		if store != nil {
			t.Errorf("case %d: unconfigured New should return nil store, got %T", i, store)
		}
	}
}

func TestIsNotFound(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"NoSuchKey", &s3types.NoSuchKey{}, true},
		{
			"NoSuchKey wrapped by Get's %w",
			fmt.Errorf("blobstore: get resumes/7: %w", &s3types.NoSuchKey{}),
			true,
		},
		{"a different S3 error", &s3types.AccessDenied{}, false},
		{"a non-S3 error", errors.New("connection reset"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsNotFound(tc.err); got != tc.want {
				t.Errorf("IsNotFound(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestNew_ConfiguredReturnsStore(t *testing.T) {
	// The client is built without dialing, so a fully-configured Config yields a usable
	// Store without any network.
	store, err := New(Config{
		Endpoint:  "https://hel1.your-objectstorage.com",
		Bucket:    "freehire-resumes",
		AccessKey: "ak",
		SecretKey: "sk",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if store == nil {
		t.Fatal("configured New should return a non-nil store")
	}
}

func TestBucket_S3Requests(t *testing.T) {
	const (
		key     = "exports/current.json"
		payload = "catalogue"
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/bucket/"+key:
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != payload {
				t.Errorf("upload body = %q, error = %v", body, err)
			}
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/bucket/"+key:
			_, _ = io.WriteString(w, payload)
		case r.Method == http.MethodDelete && r.URL.Path == "/bucket/"+key:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/bucket" && r.URL.Query().Get("prefix") == "exports/":
			if r.URL.Query().Get("continuation-token") == "next" {
				_, _ = io.WriteString(w, "<ListBucketResult><Contents><Key>"+key+"</Key></Contents></ListBucketResult>")
				return
			}
			_, _ = io.WriteString(w, "<ListBucketResult><IsTruncated>true</IsTruncated><NextContinuationToken>next</NextContinuationToken></ListBucketResult>")
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "<Error><Code>NoSuchKey</Code></Error>")
		}
	}))
	defer server.Close()

	ctx := t.Context()
	bucket, err := NewBucket(Config{Endpoint: server.URL, Bucket: "bucket", AccessKey: "ak", SecretKey: "sk"})
	if err != nil {
		t.Fatal(err)
	}
	if err := bucket.Put(ctx, key, "application/json", strings.NewReader(payload), int64(len(payload))); err != nil {
		t.Fatal(err)
	}
	if err := bucket.PutStream(ctx, key, "application/json", strings.NewReader(payload)); err != nil {
		t.Fatal(err)
	}
	body, err := bucket.Get(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(body)
	_ = body.Close()
	if err != nil || string(got) != payload {
		t.Fatalf("Get body = %q, error = %v", got, err)
	}
	if _, err := bucket.Get(ctx, "missing"); !IsNotFound(err) {
		t.Fatalf("Get missing: %v, want NoSuchKey", err)
	}
	keys, err := bucket.List(ctx, "exports/")
	if err != nil || !slices.Equal(keys, []string{key}) {
		t.Fatalf("List = %v, error = %v", keys, err)
	}
	signed, err := bucket.PresignGet(ctx, key, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(signed)
	if err != nil || u.Path != "/bucket/"+key || u.Query().Get("X-Amz-Expires") != "60" {
		t.Fatalf("unexpected presigned request: %s", signed)
	}
	if err := bucket.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
}

func TestBucket_PresignsForConfiguredEndpointRegion(t *testing.T) {
	for _, tc := range []struct {
		endpoint string
		override string
		want     string
	}{
		{"hel1.your-objectstorage.com", "", "hel1"},
		{"s3.eu-central-1.amazonaws.com", "", "eu-central-1"},
		{"s3-us-west-2.amazonaws.com", "", "us-west-2"},
		{"s3.dualstack.cn-north-1.amazonaws.com.cn", "", "cn-north-1"},
		{"s3.amazonaws.com", "", "us-east-1"},
		{"s3.example.com", "eu-central-1", "eu-central-1"},
		{"s3.us-west-2.amazonaws.com", "eu-central-1", "eu-central-1"},
	} {
		t.Run(tc.endpoint, func(t *testing.T) {
			bucket, err := NewBucket(Config{
				Endpoint: tc.endpoint, Bucket: "example-bucket", AccessKey: "ak", SecretKey: "sk", Region: tc.override,
			})
			if err != nil {
				t.Fatal(err)
			}
			signed, err := bucket.PresignGet(t.Context(), "resumes/7", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			u, err := url.Parse(signed)
			if err != nil {
				t.Fatal(err)
			}
			credential := u.Query().Get("X-Amz-Credential")
			if !strings.HasSuffix(credential, "/"+tc.want+"/s3/aws4_request") {
				t.Errorf("credential scope = %q, want region %s", credential, tc.want)
			}
		})
	}
}
