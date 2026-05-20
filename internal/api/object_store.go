package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// ---- inputs ----

type presignPutInput struct {
	Body struct {
		Bucket      string `json:"bucket"`
		Key         string `json:"key"`
		ContentType string `json:"content_type,omitempty"`
		TTLSeconds  int    `json:"ttl_seconds,omitempty" default:"900"`
	}
}

type presignGetInput struct {
	Body struct {
		Bucket     string `json:"bucket"`
		Key        string `json:"key"`
		TTLSeconds int    `json:"ttl_seconds,omitempty" default:"900"`
	}
}

type presignedURLOutput struct {
	Body struct {
		URL       string    `json:"url"`
		Method    string    `json:"method"`
		ExpiresAt time.Time `json:"expires_at"`
	}
}

func registerObjectStore(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "presignPut",
		Method:      http.MethodPost,
		Path:        "/v1/object-store/presign/put",
		Summary:     "Pre-sign an upload URL the client can PUT directly to",
		Tags:        []string{"object_store"},
	}, func(ctx context.Context, in *presignPutInput) (*presignedURLOutput, error) {
		ttl := time.Duration(in.Body.TTLSeconds) * time.Second
		if ttl <= 0 {
			ttl = 15 * time.Minute
		}
		store := d.Router.ObjectStore(ctx, nil)
		u, err := store.PresignPut(ctx, in.Body.Bucket, in.Body.Key, in.Body.ContentType, ttl)
		if err != nil {
			return nil, huma.Error502BadGateway("presign put: " + err.Error())
		}
		out := &presignedURLOutput{}
		out.Body.URL = u.URL
		out.Body.Method = u.Method
		out.Body.ExpiresAt = u.ExpiresAt
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "presignGet",
		Method:      http.MethodPost,
		Path:        "/v1/object-store/presign/get",
		Summary:     "Pre-sign a download URL the client can GET directly from",
		Tags:        []string{"object_store"},
	}, func(ctx context.Context, in *presignGetInput) (*presignedURLOutput, error) {
		ttl := time.Duration(in.Body.TTLSeconds) * time.Second
		if ttl <= 0 {
			ttl = 15 * time.Minute
		}
		store := d.Router.ObjectStore(ctx, nil)
		u, err := store.PresignGet(ctx, in.Body.Bucket, in.Body.Key, ttl)
		if err != nil {
			return nil, huma.Error502BadGateway("presign get: " + err.Error())
		}
		out := &presignedURLOutput{}
		out.Body.URL = u.URL
		out.Body.Method = u.Method
		out.Body.ExpiresAt = u.ExpiresAt
		return out, nil
	})
}
