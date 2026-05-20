// Package r2 implements object_store.Store against Cloudflare R2 using
// R2's S3-compatible endpoint. R2 speaks SigV4; this adapter signs
// requests with AWS_ACCESS_KEY_ID / AWS_SECRET_ACCESS_KEY semantics
// pointed at https://<account-id>.r2.cloudflarestorage.com.
//
// To keep the dependency surface small for the prototype, signing is
// implemented inline rather than pulling in aws-sdk-go-v2. The
// algorithm is the AWS Signature Version 4 spec, scoped to the "s3"
// service and "auto" region (the convention for R2).
package r2

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/syntaqx/brexit/internal/ports/object_store"
)

const (
	region  = "auto"
	service = "s3"
)

type Adapter struct {
	accountID       string
	accessKeyID     string
	secretAccessKey string
	endpoint        string
	http            *http.Client
}

var _ object_store.Store = (*Adapter)(nil)

// New constructs an R2 adapter. `accountID` is the Cloudflare account
// ID; if empty, `endpoint` must be supplied.
func New(accountID, accessKeyID, secretAccessKey, endpoint string) *Adapter {
	if endpoint == "" {
		endpoint = fmt.Sprintf("https://%s.r2.cloudflarestorage.com", accountID)
	}
	return &Adapter{
		accountID:       accountID,
		accessKeyID:     accessKeyID,
		secretAccessKey: secretAccessKey,
		endpoint:        endpoint,
		http:            &http.Client{Timeout: 30 * time.Second},
	}
}

func (a *Adapter) Put(ctx context.Context, req object_store.PutRequest) (*object_store.Object, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPut,
		fmt.Sprintf("%s/%s/%s", a.endpoint, req.Bucket, req.Key), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if req.ContentType != "" {
		httpReq.Header.Set("Content-Type", req.ContentType)
	}
	for k, v := range req.Metadata {
		httpReq.Header.Set("x-amz-meta-"+k, v)
	}
	if err := a.sign(httpReq, body); err != nil {
		return nil, err
	}
	resp, err := a.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("r2: put: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("r2: http %d: %s", resp.StatusCode, string(raw))
	}
	return &object_store.Object{
		Bucket: req.Bucket, Key: req.Key,
		Size:        int64(len(body)),
		ContentType: req.ContentType,
		ETag:        strings.Trim(resp.Header.Get("ETag"), `"`),
		UploadedAt:  time.Now().UTC(),
	}, nil
}

func (a *Adapter) Get(ctx context.Context, bucket, key string) (io.ReadCloser, *object_store.Object, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet,
		fmt.Sprintf("%s/%s/%s", a.endpoint, bucket, key), nil)
	if err != nil {
		return nil, nil, err
	}
	if err := a.sign(httpReq, nil); err != nil {
		return nil, nil, err
	}
	resp, err := a.http.Do(httpReq)
	if err != nil {
		return nil, nil, fmt.Errorf("r2: get: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return nil, nil, object_store.ErrNotFound
	}
	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, nil, fmt.Errorf("r2: http %d: %s", resp.StatusCode, string(raw))
	}
	obj := &object_store.Object{
		Bucket: bucket, Key: key, Size: resp.ContentLength,
		ContentType: resp.Header.Get("Content-Type"),
		ETag:        strings.Trim(resp.Header.Get("ETag"), `"`),
	}
	return resp.Body, obj, nil
}

func (a *Adapter) Head(ctx context.Context, bucket, key string) (*object_store.Object, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodHead,
		fmt.Sprintf("%s/%s/%s", a.endpoint, bucket, key), nil)
	if err != nil {
		return nil, err
	}
	if err := a.sign(httpReq, nil); err != nil {
		return nil, err
	}
	resp, err := a.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("r2: head: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, object_store.ErrNotFound
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("r2: http %d", resp.StatusCode)
	}
	return &object_store.Object{
		Bucket: bucket, Key: key, Size: resp.ContentLength,
		ContentType: resp.Header.Get("Content-Type"),
		ETag:        strings.Trim(resp.Header.Get("ETag"), `"`),
	}, nil
}

func (a *Adapter) Delete(ctx context.Context, bucket, key string) error {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodDelete,
		fmt.Sprintf("%s/%s/%s", a.endpoint, bucket, key), nil)
	if err != nil {
		return err
	}
	if err := a.sign(httpReq, nil); err != nil {
		return err
	}
	resp, err := a.http.Do(httpReq)
	if err != nil {
		return fmt.Errorf("r2: delete: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 && resp.StatusCode != http.StatusNotFound {
		raw, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("r2: http %d: %s", resp.StatusCode, string(raw))
	}
	return nil
}

// PresignPut / PresignGet produce SigV4 query-string-signed URLs.
func (a *Adapter) PresignPut(ctx context.Context, bucket, key, contentType string, ttl time.Duration) (*object_store.PresignedURL, error) {
	return a.presign(http.MethodPut, bucket, key, contentType, ttl)
}

func (a *Adapter) PresignGet(ctx context.Context, bucket, key string, ttl time.Duration) (*object_store.PresignedURL, error) {
	return a.presign(http.MethodGet, bucket, key, "", ttl)
}

func (a *Adapter) presign(method, bucket, key, contentType string, ttl time.Duration) (*object_store.PresignedURL, error) {
	if ttl <= 0 {
		return nil, errors.New("r2: presign ttl must be > 0")
	}
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	scope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, service)
	host := strings.TrimPrefix(strings.TrimPrefix(a.endpoint, "https://"), "http://")

	q := url.Values{}
	q.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	q.Set("X-Amz-Credential", a.accessKeyID+"/"+scope)
	q.Set("X-Amz-Date", amzDate)
	q.Set("X-Amz-Expires", fmt.Sprintf("%d", int(ttl.Seconds())))
	q.Set("X-Amz-SignedHeaders", "host")

	canonicalQuery := q.Encode()
	canonicalRequest := strings.Join([]string{
		method,
		"/" + bucket + "/" + key,
		canonicalQuery,
		"host:" + host + "\n",
		"host",
		"UNSIGNED-PAYLOAD",
	}, "\n")
	hash := sha256.Sum256([]byte(canonicalRequest))
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256", amzDate, scope, hex.EncodeToString(hash[:]),
	}, "\n")

	signingKey := deriveSigningKey(a.secretAccessKey, dateStamp, region, service)
	signature := hmacHex(signingKey, stringToSign)
	q.Set("X-Amz-Signature", signature)

	return &object_store.PresignedURL{
		URL:       fmt.Sprintf("%s/%s/%s?%s", a.endpoint, bucket, key, q.Encode()),
		Method:    method,
		ExpiresAt: now.Add(ttl),
	}, nil
}

// ---- SigV4 signing ----

func (a *Adapter) sign(req *http.Request, body []byte) error {
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	var payloadHash string
	if body == nil {
		payloadHash = emptySHA256
	} else {
		h := sha256.Sum256(body)
		payloadHash = hex.EncodeToString(h[:])
	}
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	req.Header.Set("Host", req.URL.Host)

	// Build canonical request.
	canonicalQuery := canonicalEncode(req.URL.Query())
	signedHeaderNames, canonicalHeaders := canonicalHeaderList(req.Header)
	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI(req.URL.Path),
		canonicalQuery,
		canonicalHeaders,
		signedHeaderNames,
		payloadHash,
	}, "\n")
	hash := sha256.Sum256([]byte(canonicalRequest))

	scope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, service)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256", amzDate, scope, hex.EncodeToString(hash[:]),
	}, "\n")
	signingKey := deriveSigningKey(a.secretAccessKey, dateStamp, region, service)
	signature := hmacHex(signingKey, stringToSign)

	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		a.accessKeyID, scope, signedHeaderNames, signature,
	))
	return nil
}

const emptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

func canonicalURI(p string) string {
	if p == "" {
		return "/"
	}
	return p
}

func canonicalEncode(q url.Values) string {
	if len(q) == 0 {
		return ""
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		for _, v := range q[k] {
			parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(v))
		}
	}
	return strings.Join(parts, "&")
}

func canonicalHeaderList(h http.Header) (string, string) {
	type kv struct{ k, v string }
	pairs := make([]kv, 0, len(h))
	for k, vs := range h {
		lk := strings.ToLower(k)
		pairs = append(pairs, kv{lk, strings.TrimSpace(strings.Join(vs, ","))})
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].k < pairs[j].k })
	var canonical, signed strings.Builder
	for i, p := range pairs {
		canonical.WriteString(p.k)
		canonical.WriteString(":")
		canonical.WriteString(p.v)
		canonical.WriteString("\n")
		if i > 0 {
			signed.WriteString(";")
		}
		signed.WriteString(p.k)
	}
	return signed.String(), canonical.String()
}

func deriveSigningKey(secret, date, region, service string) []byte {
	kDate := hmacBytes([]byte("AWS4"+secret), date)
	kRegion := hmacBytes(kDate, region)
	kService := hmacBytes(kRegion, service)
	return hmacBytes(kService, "aws4_request")
}

func hmacBytes(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	_, _ = m.Write([]byte(data))
	return m.Sum(nil)
}

func hmacHex(key []byte, data string) string {
	return hex.EncodeToString(hmacBytes(key, data))
}
