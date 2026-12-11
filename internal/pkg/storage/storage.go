// Package storage provides an S3-compatible object storage client used by
// AIForge modules to store and retrieve bulk data (datasets, model artifacts,
// feature set materializations). It wraps the AWS SDK for Go v2 S3 client so
// services never handle S3 clients directly, per docs/24-storage-design.md.
//
// The client works against any S3-compatible provider (AWS S3, MinIO, GCS via
// S3 gateway). For local development it targets the MinIO instance brought up
// by docker-compose (P-002).
package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awscfg "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/manager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Config holds the connection settings for the S3-compatible storage backend.
type Config struct {
	Endpoint  string // e.g. http://localhost:9000 for MinIO; empty for AWS default
	AccessKey string
	SecretKey string
	Bucket    string
	Region    string // e.g. "us-east-1"; arbitrary for MinIO
	UseSSL    bool   // ignored when Endpoint is empty
	MaxBodyMB int    // optional sanity limit enforced by callers, not the client
}

// Client is the storage abstraction used by domain modules. It is safe for
// concurrent use.
type Client struct {
	s3       *s3.Client
	uploader *manager.Uploader
	bucket   string
}

// New builds a Client against the given config. The bucket is not created here
// — provisioning is handled out of band (the minio-init container for local
// dev). When AccessKey/SecretKey are empty, the default credential chain is
// used (AWS env/profile); otherwise static credentials are assumed, which is
// the MinIO case.
func New(ctx context.Context, cfg Config) (*Client, error) {
	if cfg.Bucket == "" {
		return nil, errors.New("storage: bucket is required")
	}
	region := cfg.Region
	if region == "" {
		region = "us-east-1"
	}
	var creds aws.CredentialsProvider
	if cfg.AccessKey != "" || cfg.SecretKey != "" {
		creds = credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, "")
	}
	loadOpts := []func(*awscfg.LoadOptions) error{
		awscfg.WithRegion(region),
		awscfg.WithCredentialsProvider(creds),
	}
	if cfg.Endpoint != "" {
		loadOpts = append(loadOpts, awscfg.WithBaseEndpoint(cfg.Endpoint))
	}
	awsCfg, err := awscfg.LoadDefaultConfig(ctx, loadOpts...)
	if err != nil {
		return nil, fmt.Errorf("storage: load aws config: %w", err)
	}
	// Force path-style addressing for S3-compatible providers like MinIO.
	s3Client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.UsePathStyle = true
	})
	return &Client{
		s3:       s3Client,
		uploader: manager.NewUploader(s3Client),
		bucket:   cfg.Bucket,
	}, nil
}

// Bucket returns the configured bucket name.
func (c *Client) Bucket() string { return c.bucket }

// Put uploads the contents of r to the given key. contentType is set on the
// object when non-empty. The reader is fully consumed. For large objects the
// S3 manager performs multipart upload automatically.
func (c *Client) Put(ctx context.Context, key, contentType string, r io.Reader) error {
	if key == "" {
		return errors.New("storage: empty key")
	}
	input := &s3.PutObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
		Body:   r,
	}
	if contentType != "" {
		input.ContentType = aws.String(contentType)
	}
	if _, err := c.uploader.Upload(ctx, input); err != nil {
		return fmt.Errorf("storage: put %s: %w", key, err)
	}
	return nil
}

// Get downloads the object at key and returns a streaming reader. The caller
// must close the reader.
func (c *Client) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if key == "" {
		return nil, errors.New("storage: empty key")
	}
	out, err := c.s3.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, fmt.Errorf("storage: get %s: %w", key, err)
	}
	return out.Body, nil
}

// Head returns the object size and whether it exists. A not-found error is
// reported as (0, false, nil).
func (c *Client) Head(ctx context.Context, key string) (int64, bool, error) {
	if key == "" {
		return 0, false, errors.New("storage: empty key")
	}
	out, err := c.s3.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isNotFound(err) {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("storage: head %s: %w", key, err)
	}
	if out.ContentLength == nil {
		return 0, true, nil
	}
	return *out.ContentLength, true, nil
}

// Copy duplicates srcKey to dstKey within the same bucket.
func (c *Client) Copy(ctx context.Context, srcKey, dstKey string) error {
	if srcKey == "" || dstKey == "" {
		return errors.New("storage: empty key")
	}
	_, err := c.s3.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:     aws.String(c.bucket),
		Key:        aws.String(dstKey),
		CopySource: aws.String(c.bucket + "/" + srcKey),
	})
	if err != nil {
		return fmt.Errorf("storage: copy %s -> %s: %w", srcKey, dstKey, err)
	}
	return nil
}

// Delete removes the object at key. Missing objects are not an error.
func (c *Client) Delete(ctx context.Context, key string) error {
	if key == "" {
		return errors.New("storage: empty key")
	}
	_, err := c.s3.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("storage: delete %s: %w", key, err)
	}
	return nil
}

// PresignGet returns a time-limited URL for downloading key without exposing
// platform credentials to end users (docs/24).
func (c *Client) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	if key == "" {
		return "", errors.New("storage: empty key")
	}
	presignClient := s3.NewPresignClient(c.s3)
	req, err := presignClient.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", fmt.Errorf("storage: presign get %s: %w", key, err)
	}
	return req.URL, nil
}
