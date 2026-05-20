// Package local implements object_store.Store against the local file
// system. Files live under <root>/<bucket>/<key>; metadata sidecars
// live at <root>/<bucket>/<key>.meta.json. PresignPut/PresignGet return
// API-relative URLs that the api binary serves via an admin handler.
package local

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/syntaqx/brexit/internal/ports/object_store"
)

type Adapter struct {
	root string
}

var _ object_store.Store = (*Adapter)(nil)

func New(root string) *Adapter {
	if root == "" {
		root = "./local-storage"
	}
	return &Adapter{root: root}
}

func (a *Adapter) keyPath(bucket, key string) string {
	return filepath.Join(a.root, bucket, key)
}

func (a *Adapter) metaPath(bucket, key string) string {
	return a.keyPath(bucket, key) + ".meta.json"
}

type metaFile struct {
	ContentType string            `json:"content_type"`
	Size        int64             `json:"size"`
	ETag        string            `json:"etag"`
	UploadedAt  time.Time         `json:"uploaded_at"`
	Metadata    map[string]string `json:"metadata,omitempty"`
}

func (a *Adapter) Put(ctx context.Context, req object_store.PutRequest) (*object_store.Object, error) {
	path := a.keyPath(req.Bucket, req.Key)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := md5.New()
	n, err := io.Copy(io.MultiWriter(f, h), req.Body)
	if err != nil {
		return nil, err
	}
	etag := hex.EncodeToString(h.Sum(nil))
	meta := metaFile{
		ContentType: req.ContentType, Size: n, ETag: etag,
		UploadedAt: time.Now().UTC(), Metadata: req.Metadata,
	}
	mf, err := os.Create(a.metaPath(req.Bucket, req.Key))
	if err != nil {
		return nil, err
	}
	defer mf.Close()
	if err := json.NewEncoder(mf).Encode(meta); err != nil {
		return nil, err
	}
	return &object_store.Object{
		Bucket: req.Bucket, Key: req.Key, Size: n,
		ContentType: req.ContentType, ETag: etag, UploadedAt: meta.UploadedAt,
	}, nil
}

func (a *Adapter) Get(ctx context.Context, bucket, key string) (io.ReadCloser, *object_store.Object, error) {
	meta, err := a.Head(ctx, bucket, key)
	if err != nil {
		return nil, nil, err
	}
	f, err := os.Open(a.keyPath(bucket, key))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, object_store.ErrNotFound
		}
		return nil, nil, err
	}
	return f, meta, nil
}

func (a *Adapter) Head(ctx context.Context, bucket, key string) (*object_store.Object, error) {
	f, err := os.Open(a.metaPath(bucket, key))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, object_store.ErrNotFound
		}
		return nil, err
	}
	defer f.Close()
	var meta metaFile
	if err := json.NewDecoder(f).Decode(&meta); err != nil {
		return nil, err
	}
	return &object_store.Object{
		Bucket: bucket, Key: key, Size: meta.Size,
		ContentType: meta.ContentType, ETag: meta.ETag, UploadedAt: meta.UploadedAt,
	}, nil
}

func (a *Adapter) Delete(ctx context.Context, bucket, key string) error {
	if err := os.Remove(a.keyPath(bucket, key)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Remove(a.metaPath(bucket, key)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (a *Adapter) PresignPut(ctx context.Context, bucket, key, contentType string, ttl time.Duration) (*object_store.PresignedURL, error) {
	return &object_store.PresignedURL{
		URL:       fmt.Sprintf("/v1/admin/local/objects/%s/%s", bucket, key),
		Method:    "PUT",
		ExpiresAt: time.Now().Add(ttl),
	}, nil
}

func (a *Adapter) PresignGet(ctx context.Context, bucket, key string, ttl time.Duration) (*object_store.PresignedURL, error) {
	return &object_store.PresignedURL{
		URL:       fmt.Sprintf("/v1/admin/local/objects/%s/%s", bucket, key),
		Method:    "GET",
		ExpiresAt: time.Now().Add(ttl),
	}, nil
}
