package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/bootdotdev/learn-file-storage-s3-golang-starter/internal/database"
)

func (cfg apiConfig) ensureAssetsDir() error {
	if _, err := os.Stat(cfg.assetsRoot); os.IsNotExist(err) {
		return os.Mkdir(cfg.assetsRoot, 0755)
	}
	return nil
}

func getAssetPath(mediaType string) string {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	if err != nil {
		panic("Error generating random filename")
	}
	randStr := base64.RawURLEncoding.EncodeToString(b)
	fileExt := mediaTypeToExt(mediaType)
	return fmt.Sprintf("%v%v", randStr, fileExt)
}

func (cfg apiConfig) getAssetDiskPath(assetPath string) string {
	return filepath.Join(cfg.assetsRoot, assetPath)
}

func (cfg apiConfig) getObjectURL(key string) string {
	return fmt.Sprintf("https://%v.s3.%v.amazonaws.com/%v", cfg.s3Bucket, cfg.s3Region, key)
}

func (cfg apiConfig) getAssetURL(key string) string {
	return fmt.Sprintf("http://localhost:%v/assets/%v", cfg.port, key)
}

func mediaTypeToExt(mediaType string) string {
	parts := strings.Split(mediaType, "/")
	if len(parts) != 2 {
		return ".bin"
	}
	return "." + parts[1]
}

func getVideoAspectRatio(filePath string) (string, error) {
	dat := exec.Command("ffprobe", "-v", "error", "-print_format", "json", "-show_streams", filePath)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	dat.Stdout = &stdout
	dat.Stderr = &stderr
	if err := dat.Run(); err != nil {
		return "", fmt.Errorf("ffprobe failed: %w: %s", err, stderr.String())
	}

	type Stream struct {
		Width  int `json:"width"`
		Height int `json:"height"`
	}

	type VidMetadata struct {
		Streams []Stream `json:"streams"`
	}

	var stream VidMetadata
	json.Unmarshal(stdout.Bytes(), &stream)

	height := stream.Streams[0].Height
	width := stream.Streams[0].Width
	aspect := float64(width) / float64(height)

	if aspect < 1.8 && aspect > 1.7 {
		return "16:9", nil
	}
	if aspect < 0.6 && aspect > 0.5 {
		return "9:16", nil
	}
	return "other", nil
}

func generatePresignedURL(s3Client *s3.Client, bucket, key string, expireTime time.Duration) (string, error) {
	pClient := s3.NewPresignClient(s3Client)
	req, err := pClient.PresignGetObject(
		context.Background(),
		&s3.GetObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(key),
		},
		s3.WithPresignExpires(expireTime),
	)
	if err != nil {
		return "", err
	}
	return req.URL, err
}

func (cfg *apiConfig) dbVideoToSignedVideo(video database.Video) (database.Video, error) {
	if video.VideoURL == nil {
		return video, nil
	}
	s := strings.Split(*video.VideoURL, ",")
	bucket := s[0]
	key := s[1]

	pURL, err := generatePresignedURL(cfg.s3Client, bucket, key, time.Hour)
	if err != nil {
		return database.Video{}, err
	}
	video.VideoURL = &pURL
	return video, nil
}
