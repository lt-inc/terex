// Package store keeps story state and finished videos. Everything lives in object storage
// (MinIO in production, a directory in tests), so the service needs no database of its own.
package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

var ErrNotFound = errors.New("not found")

type Store interface {
	PutJSON(ctx context.Context, key string, v any) error
	GetJSON(ctx context.Context, key string, v any) error
	List(ctx context.Context, prefix string) ([]string, error)
	PutFile(ctx context.Context, key, path, contentType string) error
	Delete(ctx context.Context, key string) error
	// PresignGet returns a URL the downloader can fetch without credentials (cluster-internal address).
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
	// PresignPublicGet is the same for a browser: it carries the public MinIO address.
	PresignPublicGet(ctx context.Context, key string, ttl time.Duration) (string, error)
}

// ── S3 / MinIO ───────────────────────────────────────────────────────────────

type S3 struct {
	c      *minio.Client
	pub    *minio.Client // signs links for browsers; nil = no public address configured
	bucket string
}

func NewS3(endpoint, access, secret, bucket string, useSSL bool) (*S3, error) {
	c, err := minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4(access, secret, ""), Secure: useSSL})
	if err != nil {
		return nil, err
	}
	return &S3{c: c, bucket: bucket}, nil
}

// WithPublic sets the address browsers reach MinIO at. A signature covers the host, so links for
// the panel must be signed for the public host, not the cluster-internal one. The region is fixed
// so that signing needs no request to MinIO.
func (s *S3) WithPublic(endpoint, access, secret string, useSSL bool) error {
	c, err := minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4(access, secret, ""), Secure: useSSL, Region: "us-east-1"})
	if err != nil {
		return err
	}
	s.pub = c
	return nil
}

// EnsureBucket creates the bucket when it does not exist yet.
func (s *S3) EnsureBucket(ctx context.Context) error {
	ok, err := s.c.BucketExists(ctx, s.bucket)
	if err != nil {
		return err
	}
	if !ok {
		return s.c.MakeBucket(ctx, s.bucket, minio.MakeBucketOptions{})
	}
	return nil
}

func (s *S3) PutJSON(ctx context.Context, key string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = s.c.PutObject(ctx, s.bucket, key, bytes.NewReader(b), int64(len(b)), minio.PutObjectOptions{ContentType: "application/json"})
	return err
}

func (s *S3) GetJSON(ctx context.Context, key string, v any) error {
	o, err := s.c.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return err
	}
	defer o.Close()
	b, err := io.ReadAll(o)
	if err != nil {
		if minio.ToErrorResponse(err).Code == "NoSuchKey" {
			return ErrNotFound
		}
		return err
	}
	return json.Unmarshal(b, v)
}

func (s *S3) List(ctx context.Context, prefix string) ([]string, error) {
	var out []string
	for o := range s.c.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
		if o.Err != nil {
			return nil, o.Err
		}
		out = append(out, o.Key)
	}
	sort.Strings(out)
	return out, nil
}

func (s *S3) Delete(ctx context.Context, key string) error {
	return s.c.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{})
}

func (s *S3) PutFile(ctx context.Context, key, path, contentType string) error {
	_, err := s.c.FPutObject(ctx, s.bucket, key, path, minio.PutObjectOptions{ContentType: contentType})
	return err
}

func (s *S3) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	u, err := s.c.PresignedGetObject(ctx, s.bucket, key, ttl, nil)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

func (s *S3) PresignPublicGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	if s.pub == nil {
		return "", errors.New("S3_PUBLIC_ENDPOINT is not configured")
	}
	u, err := s.pub.PresignedGetObject(ctx, s.bucket, key, ttl, nil)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

// ── directory (tests, local runs) ────────────────────────────────────────────

type Dir struct{ Root string }

func (d Dir) path(key string) string { return filepath.Join(d.Root, filepath.FromSlash(key)) }

func (d Dir) PutJSON(_ context.Context, key string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(d.path(key)), 0o755); err != nil {
		return err
	}
	return os.WriteFile(d.path(key), b, 0o644)
}

func (d Dir) GetJSON(_ context.Context, key string, v any) error {
	b, err := os.ReadFile(d.path(key))
	if errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func (d Dir) List(_ context.Context, prefix string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(d.Root, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(d.Root, p)
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, prefix) {
			out = append(out, rel)
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

func (d Dir) Delete(_ context.Context, key string) error {
	if err := os.Remove(d.path(key)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (d Dir) PutFile(_ context.Context, key, path, _ string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(d.path(key)), 0o755); err != nil {
		return err
	}
	return os.WriteFile(d.path(key), b, 0o644)
}

func (d Dir) PresignGet(_ context.Context, key string, _ time.Duration) (string, error) {
	return "file://" + d.path(key), nil
}

func (d Dir) PresignPublicGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	return d.PresignGet(ctx, key, ttl)
}
