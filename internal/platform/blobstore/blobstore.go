// Package blobstore is a minimal, provider-agnostic object-storage abstraction.
// The application depends only on the Store interface and generic S3 settings
// (endpoint/bucket/access/secret) — no bucket name, host, or provider is baked in
// here; freehire-ops owns those via the environment. A nil Store means storage is
// unconfigured and the caller degrades.
package blobstore

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// Store stores and retrieves blobs by key.
type Store interface {
	Put(ctx context.Context, key, contentType string, r io.Reader, size int64) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
	// List returns the key of every object whose key starts with prefix.
	List(ctx context.Context, prefix string) ([]string, error)
}

// IsNotFound reports whether an error wraps S3's missing-object response.
func IsNotFound(err error) bool {
	var nokey *s3types.NoSuchKey
	return errors.As(err, &nokey)
}

// Config is the generic S3 connection settings, read from the environment. Any
// S3-compatible endpoint works (Hetzner Object Storage, AWS, R2, MinIO).
type Config struct {
	Endpoint  string
	Bucket    string
	AccessKey string
	SecretKey string
	// Region overrides the signing region inferred from the endpoint.
	Region string
}

func (c Config) configured() bool {
	return c.Endpoint != "" && c.Bucket != "" && c.AccessKey != "" && c.SecretKey != ""
}

// ResumeUploadKey is the object key one résumé upload is written under: the authenticated user
// id (never client input), the upload's instant and a random suffix, so each upload has its own
// object. Readers take the key from the pointer on the users row; old rows point at the fixed
// `resumes/<id>`. The flat key also works on providers that reject keys below an existing object.
func ResumeUploadKey(userID int64, at time.Time) string {
	return fmt.Sprintf("%s%d-%s", ResumeUploadPrefix(userID), at.UnixNano(), rand.Text()[:16])
}

// ResumeUploadPrefix is what every upload key of one user starts with. The id ends at the "-",
// so user 1's prefix never matches user 12's keys.
func ResumeUploadPrefix(userID int64) string { return fmt.Sprintf("resumes/%d-", userID) }

// ResumeObjectKeys is every object a user's CV may be stored under, whatever the pointer says:
// each upload's object plus the legacy fixed key (named even if absent; deleting a missing
// object succeeds). Account deletion erases them all so no leftover outlives the account.
func ResumeObjectKeys(ctx context.Context, s Store, userID int64) ([]string, error) {
	keys, err := s.List(ctx, ResumeUploadPrefix(userID))
	if err != nil {
		return nil, err
	}
	return append(keys, fmt.Sprintf("resumes/%d", userID)), nil
}

// PhotoKey is the per-user object key for a stored headshot, derived from the
// authenticated user id, never from client input.
func PhotoKey(userID int64) string {
	return fmt.Sprintf("photos/%d", userID)
}

// Bucket is a Store that can also stream an object of unknown length in and hand out a
// time-limited download link. It backs the catalogue export, whose objects are far too large
// to buffer and are fetched by the customer straight from the bucket.
type Bucket interface {
	Store
	// PutStream uploads r until EOF, using multipart uploads for large objects.
	PutStream(ctx context.Context, key, contentType string, r io.Reader) error
	// PresignGet returns a URL that serves the object without credentials until ttl runs out.
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
}

// NewBucket is New for a Bucket: (nil, nil) when the settings are incomplete.
func NewBucket(c Config) (Bucket, error) {
	s, err := newS3(c)
	if s == nil || err != nil {
		return nil, err
	}
	return s, nil
}

// New builds an S3-backed Store from the config, or returns (nil, nil) when the settings
// are incomplete (storage disabled). It does not dial.
func New(c Config) (Store, error) {
	s, err := newS3(c)
	if s == nil || err != nil {
		return nil, err
	}
	return s, nil
}

func newS3(c Config) (*s3Store, error) {
	if !c.configured() {
		return nil, nil
	}
	endpoint := c.Endpoint
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("blobstore: parse endpoint: %w", err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("blobstore: endpoint must be an HTTP(S) host")
	}
	region := c.Region
	if region == "" {
		region = signingRegion(u.Hostname())
	}
	client := s3.New(s3.Options{
		Credentials:                credentials.NewStaticCredentialsProvider(c.AccessKey, c.SecretKey, ""),
		Region:                     region,
		BaseEndpoint:               aws.String(endpoint),
		UsePathStyle:               true,
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
	})
	return &s3Store{client: client, bucket: c.Bucket}, nil
}

func signingRegion(host string) string {
	host = strings.ToLower(host)
	if region, ok := strings.CutSuffix(host, ".your-objectstorage.com"); ok {
		return region
	}
	if subdomain, ok := strings.CutSuffix(strings.TrimSuffix(host, ".cn"), ".amazonaws.com"); ok {
		for _, prefix := range []string{"s3.dualstack.", "s3-fips.dualstack.", "s3-fips.", "s3.", "s3-"} {
			if region, ok := strings.CutPrefix(subdomain, prefix); ok &&
				!strings.Contains(region, ".") && strings.Count(region, "-") >= 2 {
				return region
			}
		}
	}
	return "us-east-1"
}

type s3Store struct {
	client *s3.Client
	bucket string
}

func (s *s3Store) Put(ctx context.Context, key, contentType string, r io.Reader, size int64) error {
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(key),
		Body:          r,
		ContentLength: aws.Int64(size),
		ContentType:   aws.String(contentType),
	})
	if err != nil {
		return fmt.Errorf("blobstore: put %s: %w", key, err)
	}
	return nil
}

// 64 MiB parts let the catalogue export stream up to 625 GiB within S3's 10,000-part limit.
const streamPartSize = 64 << 20

func (s *s3Store) PutStream(ctx context.Context, key, contentType string, r io.Reader) error {
	uploader := transfermanager.New(s.client, func(o *transfermanager.Options) {
		o.PartSizeBytes = streamPartSize
		o.MultipartUploadThreshold = streamPartSize
		o.Concurrency = 1
		o.FailTimeout = 15 * time.Second
		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
	})
	_, err := uploader.UploadObject(ctx, &transfermanager.UploadObjectInput{
		Bucket:      aws.String(s.bucket),
		Key:         aws.String(key),
		Body:        r,
		ContentType: aws.String(contentType),
	})
	if err != nil {
		return fmt.Errorf("blobstore: put %s: %w", key, err)
	}
	return nil
}

func (s *s3Store) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	presigner := s3.NewPresignClient(s.client)
	req, err := presigner.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", fmt.Errorf("blobstore: presign %s: %w", key, err)
	}
	return req.URL, nil
}

func (s *s3Store) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		return nil, fmt.Errorf("blobstore: get %s: %w", key, err)
	}
	return out.Body, nil
}

func (s *s3Store) Delete(ctx context.Context, key string) error {
	if _, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)}); err != nil {
		return fmt.Errorf("blobstore: delete %s: %w", key, err)
	}
	return nil
}

func (s *s3Store) List(ctx context.Context, prefix string) ([]string, error) {
	var keys []string
	p := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(s.bucket), Prefix: aws.String(prefix),
	})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("blobstore: list %s: %w", prefix, err)
		}
		for _, obj := range page.Contents {
			keys = append(keys, aws.ToString(obj.Key))
		}
	}
	return keys, nil
}
