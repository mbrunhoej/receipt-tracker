package main

import (
	"bytes"
	"context"
	"fmt"
	"io"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type objectStorageConfig struct {
	address   string
	accessKey string
	secretKey string
	bucket    string
	secure    bool
}

// objectStorage keeps file contents in RustFS, or any other S3-compatible server.
type objectStorage struct {
	client minio.Core
	bucket string
}

// newObjectStorage does not contact the server, so the service can start before it.
func newObjectStorage(config objectStorageConfig) (*objectStorage, error) {
	client, err := minio.New(config.address, &minio.Options{
		Creds:  credentials.NewStaticV4(config.accessKey, config.secretKey, ""),
		Secure: config.secure,
	})
	if err != nil {
		return nil, fmt.Errorf("configuring the object storage: %w", err)
	}
	return &objectStorage{client: minio.Core{Client: client}, bucket: config.bucket}, nil
}

func (o *objectStorage) Upload(ctx context.Context, name string, content []byte) error {
	_, err := o.client.Client.PutObject(ctx, o.bucket, name, bytes.NewReader(content),
		int64(len(content)), minio.PutObjectOptions{ContentType: defaultContentType})
	return err
}

// Download returns the object's content and size. The caller must close the content.
func (o *objectStorage) Download(ctx context.Context, name string) (io.ReadCloser, int64, error) {
	content, info, _, err := o.client.GetObject(ctx, o.bucket, name, minio.GetObjectOptions{})
	if err != nil {
		return nil, 0, err
	}
	return content, info.Size, nil
}

// Delete removes an object. Removing one that does not exist is not an error.
func (o *objectStorage) Delete(ctx context.Context, name string) error {
	return o.client.RemoveObject(ctx, o.bucket, name, minio.RemoveObjectOptions{})
}
