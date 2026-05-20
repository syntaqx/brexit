// Package object_store is the capability port for blob storage. The
// production adapter targets Cloudflare R2; local writes to disk under
// ./local-storage/. Same interface, same bucket-relative key namespace,
// so receipts uploaded through the local adapter "just work" against
// R2 by flipping `BREXIT_OBJECT_STORE`.
package object_store

import (
	"context"
	"errors"
	"io"
	"time"
)

// Object is one stored blob's metadata.
type Object struct {
	Bucket      string
	Key         string
	Size        int64
	ContentType string
	ETag        string
	UploadedAt  time.Time
}

// PutRequest is the input to Store.Put.
type PutRequest struct {
	Bucket      string
	Key         string
	ContentType string
	Body        io.Reader
	Metadata    map[string]string
}

// PresignedURL is what Store.Presign returns. Callers hand it to
// browsers so users can upload/download directly without proxying the
// blob through Brexit's API.
type PresignedURL struct {
	URL       string
	Method    string
	ExpiresAt time.Time
}

// Store is the port every object_store adapter implements.
type Store interface {
	Put(ctx context.Context, req PutRequest) (*Object, error)
	Get(ctx context.Context, bucket, key string) (io.ReadCloser, *Object, error)
	Head(ctx context.Context, bucket, key string) (*Object, error)
	Delete(ctx context.Context, bucket, key string) error
	PresignPut(ctx context.Context, bucket, key, contentType string, ttl time.Duration) (*PresignedURL, error)
	PresignGet(ctx context.Context, bucket, key string, ttl time.Duration) (*PresignedURL, error)
}

// ErrNotFound is returned when the key does not exist.
var ErrNotFound = errors.New("object_store: not found")
