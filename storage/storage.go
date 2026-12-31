package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/gabriel-vasile/mimetype"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
)

type Config struct {
	Endpoint       string
	PublicEndpoint string
	Region         string
	AccessKey      string
	SecretKey      string
	Bucket         string
	UsePathStyle   bool
}

type Store interface {
	PutObject(ctx context.Context, key string, body io.Reader, allowedMIMETypes ...string) (string, error)
	GetObject(ctx context.Context, key string) (*Object, error)
	DeleteObject(ctx context.Context, key string) error
	PresignedURL(ctx context.Context, key string, ttl time.Duration) (string, error)
}

type Client struct {
	client        *s3.Client
	presignClient *s3.Client
	bucket        string
}

var _ Store = (*Client)(nil)

type Object struct {
	Body        io.ReadCloser
	ContentType string
	Size        int64
}

func Init(cfg Config) (*Client, error) {
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	creds := credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, "")
	opts := s3.Options{
		Region:       cfg.Region,
		Credentials:  creds,
		UsePathStyle: cfg.UsePathStyle,
	}
	if cfg.Endpoint != "" {
		opts.BaseEndpoint = aws.String(cfg.Endpoint)
	}

	presignOpts := opts
	if cfg.PublicEndpoint != "" {
		presignOpts.BaseEndpoint = aws.String(cfg.PublicEndpoint)
	}

	client := &Client{
		client:        s3.New(opts),
		presignClient: s3.New(presignOpts),
		bucket:        cfg.Bucket,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.ensureBucket(ctx); err != nil {
		return nil, err
	}

	return client, nil
}

// detects the body's content type, validates it, and uploads the object
func (c *Client) PutObject(ctx context.Context, key string, body io.Reader, allowedMIMETypes ...string) (string, error) {
	data, err := io.ReadAll(body)
	if err != nil {
		return "", apperrors.Here(fmt.Errorf("read object %s: %w", key, err))
	}
	if len(data) == 0 {
		return "", apperrors.Here(apperrors.MissingFile)
	}

	detected := mimetype.Detect(data)
	mediaType, _, err := mime.ParseMediaType(detected.String())
	if err != nil {
		return "", apperrors.Here(fmt.Errorf("parse content type %q: %w", detected.String(), err))
	}
	if !mimeTypeAllowed(mediaType, allowedMIMETypes) {
		return "", apperrors.Here(apperrors.InvalidMime)
	}

	_, err = c.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(c.bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(data),
		ContentType: aws.String(mediaType),
	})
	if err != nil {
		return "", apperrors.Here(fmt.Errorf("put object %s: %w", key, err))
	}
	return mediaType, nil
}

func mimeTypeAllowed(mediaType string, allowed []string) bool {
	for _, candidate := range allowed {
		parsed, _, err := mime.ParseMediaType(candidate)
		if err == nil && parsed == mediaType {
			return true
		}
	}
	return false
}

func (c *Client) GetObject(ctx context.Context, key string) (*Object, error) {
	out, err := c.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, apperrors.Here(fmt.Errorf("get object %s: %w", key, err))
	}

	object := &Object{
		Body:        out.Body,
		ContentType: aws.ToString(out.ContentType),
		Size:        aws.ToInt64(out.ContentLength),
	}
	return object, nil
}

func (c *Client) DeleteObject(ctx context.Context, key string) error {
	_, err := c.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return apperrors.Here(fmt.Errorf("delete object %s: %w", key, err))
	}
	return nil
}

func (c *Client) PresignedURL(ctx context.Context, key string, ttl time.Duration) (string, error) {
	presigner := s3.NewPresignClient(c.presignClient)
	req, err := presigner.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", apperrors.Here(fmt.Errorf("presign object %s: %w", key, err))
	}
	return req.URL, nil
}

func (c *Client) ensureBucket(ctx context.Context) error {
	_, err := c.client.HeadBucket(ctx, &s3.HeadBucketInput{
		Bucket: aws.String(c.bucket),
	})
	if err == nil {
		return nil
	}
	if !isNotFound(err) {
		return apperrors.Here(fmt.Errorf("head bucket %s: %w", c.bucket, err))
	}

	_, err = c.client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(c.bucket),
	})
	if err != nil {
		return apperrors.Here(fmt.Errorf("create bucket %s: %w", c.bucket, err))
	}
	return nil
}

func isNotFound(err error) bool {
	var notFound *types.NotFound
	if errors.As(err, &notFound) {
		return true
	}
	var respErr *smithyhttp.ResponseError
	if errors.As(err, &respErr) {
		return respErr.HTTPStatusCode() == http.StatusNotFound
	}
	return false
}
