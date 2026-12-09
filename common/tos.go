package common

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	tos "github.com/volcengine/ve-tos-golang-sdk/v2/tos"
)

// TOS (Volcengine Object Storage) shared upload helpers.
//
// Configuration is read from environment variables:
//   - TOS_ACCESS_KEY:  TOS access key
//   - TOS_SECRET_KEY:  TOS secret key
//   - TOS_ENDPOINT:    TOS endpoint (e.g., https://tos-cn-beijing.volces.com)
//   - TOS_REGION:      TOS region (e.g., cn-beijing)
//   - TOS_BUCKET:      TOS bucket name

// TOSUploadConfig holds the resolved TOS upload configuration.
type TOSUploadConfig struct {
	Endpoint  string
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
}

// GetTOSUploadConfig resolves the TOS upload configuration from the
// environment. Returns ok=false when any required value is missing.
func GetTOSUploadConfig() (cfg TOSUploadConfig, ok bool) {
	cfg.AccessKey = GetEnvOrDefaultString("TOS_ACCESS_KEY", "")
	cfg.SecretKey = GetEnvOrDefaultString("TOS_SECRET_KEY", "")
	cfg.Endpoint = GetEnvOrDefaultString("TOS_ENDPOINT", "https://tos-cn-beijing.volces.com")
	cfg.Region = GetEnvOrDefaultString("TOS_REGION", "cn-beijing")
	cfg.Bucket = GetEnvOrDefaultString("TOS_BUCKET", "")
	ok = cfg.AccessKey != "" && cfg.SecretKey != "" && cfg.Bucket != ""
	return cfg, ok
}

// UploadReaderToTOS uploads a file to Volcengine TOS (Object Storage) and
// returns the publicly accessible URL and the object key.
// The object key is structured as {date}/{userId}_{batchId}/{filename} so
// that all resources sharing the same batchID are grouped in one folder.
// If batchID is empty, a new UUID is generated.
func UploadReaderToTOS(file io.Reader, filename string, userId int, batchID string) (publicURL, objectKey string, err error) {
	if _, ok := GetTOSUploadConfig(); !ok {
		return "", "", fmt.Errorf("TOS not configured; set TOS_ACCESS_KEY/TOS_SECRET_KEY/TOS_BUCKET")
	}
	stream, ok := file.(io.ReadSeeker)
	if !ok {
		// The TOS request needs a content length. Spool non-seekable sources
		// to a temporary file instead of retaining the complete object in memory.
		tmp, err := os.CreateTemp("", "tos-upload-*")
		if err != nil {
			return "", "", err
		}
		defer os.Remove(tmp.Name())
		defer tmp.Close()
		if _, err := io.Copy(tmp, file); err != nil {
			return "", "", fmt.Errorf("read upload body: %w", err)
		}
		if _, err := tmp.Seek(0, io.SeekStart); err != nil {
			return "", "", err
		}
		stream = tmp
	}
	start, err := stream.Seek(0, io.SeekCurrent)
	if err != nil {
		return "", "", err
	}
	end, err := stream.Seek(0, io.SeekEnd)
	if err != nil {
		return "", "", err
	}
	if _, err = stream.Seek(start, io.SeekStart); err != nil {
		return "", "", err
	}
	return uploadTOS(stream, end-start, filename, userId, batchID)
}

// UploadBytesToTOS uploads raw bytes under the standard shared object key layout.
func UploadBytesToTOS(content []byte, filename string, userId int, batchID string) (publicURL, objectKey string, err error) {
	return uploadTOS(bytes.NewReader(content), int64(len(content)), filename, userId, batchID)
}

// uploadTOS sends a sized media stream through the existing TOS client and object layout.
func uploadTOS(content io.Reader, size int64, filename string, userId int, batchID string) (publicURL, objectKey string, err error) {
	cfg, ok := GetTOSUploadConfig()
	if !ok {
		return "", "", fmt.Errorf("TOS not configured; set TOS_ACCESS_KEY/TOS_SECRET_KEY/TOS_BUCKET")
	}

	client, err := tos.NewClientV2(cfg.Endpoint, tos.WithRegion(cfg.Region), tos.WithCredentials(tos.NewStaticCredentials(cfg.AccessKey, cfg.SecretKey)))
	if err != nil {
		return "", "", fmt.Errorf("create TOS client: %w", err)
	}

	defer client.Close()

	if batchID == "" {
		batchID = uuid.New().String()
	}
	date := time.Now().Format("2006-01-02")
	objectKey = fmt.Sprintf("%s/%d_%s/%s", date, userId, batchID, filename)

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	_, err = client.PutObjectV2(ctx, &tos.PutObjectV2Input{
		PutObjectBasicInput: tos.PutObjectBasicInput{
			Bucket:        cfg.Bucket,
			Key:           objectKey,
			ContentLength: size,
		},
		Content: content,
	})
	if err != nil {
		return "", "", fmt.Errorf("upload to TOS: %w", err)
	}

	// Construct public URL: https://{bucket}.{endpoint-host}/{object-key}
	endpointHost := strings.TrimPrefix(cfg.Endpoint, "https://")
	endpointHost = strings.TrimPrefix(endpointHost, "http://")
	publicURL = fmt.Sprintf("https://%s.%s/%s", cfg.Bucket, endpointHost, objectKey)

	return publicURL, objectKey, nil
}
