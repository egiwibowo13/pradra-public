package connector

import (
	"context"
	"fmt"
	"io"

	"github.com/aws/aws-sdk-go-v2/aws"
	awscfg "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
)

// S3Adapter imports a single CSV object from an S3-compatible store. Unlike the
// SQL adapter it does not construct the CSV — the object already is one — so it
// streams the object body straight through as the dataset source.
//
// It builds a fresh client per fetch from the connector's own endpoint, region,
// and credentials: a connector points at an arbitrary external bucket, which is
// not the platform's own MinIO/S3 storage client.
type S3Adapter struct{}

// NewS3Adapter builds an S3 connector adapter.
func NewS3Adapter() *S3Adapter { return &S3Adapter{} }

// Fetch downloads the configured object and returns its body as a reader.
func (a *S3Adapter) Fetch(ctx context.Context, _ uuid.UUID, cfg SourceConfig, cred Credential) (io.ReadCloser, error) {
	region := cfg.Region
	if region == "" {
		region = "us-east-1"
	}
	loadOpts := []func(*awscfg.LoadOptions) error{awscfg.WithRegion(region)}
	if cred.AccessKey != "" || cred.SecretKey != "" {
		loadOpts = append(loadOpts,
			awscfg.WithCredentialsProvider(
				credentials.NewStaticCredentialsProvider(cred.AccessKey, cred.SecretKey, "")))
	}
	if cfg.Endpoint != "" {
		loadOpts = append(loadOpts, awscfg.WithBaseEndpoint(cfg.Endpoint))
	}
	awsCfg, err := awscfg.LoadDefaultConfig(ctx, loadOpts...)
	if err != nil {
		return nil, fmt.Errorf("connector: load aws config: %w", err)
	}
	// Path-style addressing works against MinIO and other S3-compatibles as well
	// as AWS, matching the platform's own storage client.
	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) { o.UsePathStyle = true })
	out, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(cfg.Bucket),
		Key:    aws.String(cfg.ObjectKey),
	})
	if err != nil {
		return nil, fmt.Errorf("connector: get s3://%s/%s: %w", cfg.Bucket, cfg.ObjectKey, err)
	}
	return out.Body, nil
}
