package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/bootdotdev/learn-file-storage-s3-golang-starter/internal/auth"
	"github.com/google/uuid"
)

func (cfg *apiConfig) handlerUploadVideo(w http.ResponseWriter, r *http.Request) {
	// set limit on r.Body reader
	r.Body = http.MaxBytesReader(w, r.Body, 1<<30)

	// parse videoID from URL params
	videoID, err := uuid.Parse(r.PathValue("videoID"))
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Invalid vide ID: ", err)
		return
	}

	// get access token from header
	token, err := auth.GetBearerToken(r.Header)
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "Couldn't find JWT", err)
		return
	}

	// validate token
	uid, err := auth.ValidateJWT(token, cfg.jwtSecret)
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "Couldn't validate JWT", err)
		return
	}

	// get video metadata from table
	vidData, err := cfg.db.GetVideo(videoID)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Video not found: ", err)
		return
	}

	// validate that user owns video
	if vidData.UserID != uid {
		respondWithError(w, http.StatusUnauthorized, "Only video owner may upload video: ", err)
		return
	}

	// retrieve video from request
	srcFile, header, err := r.FormFile("video")
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Error retrieving video: ", err)
		return
	}
	defer srcFile.Close()

	// retrieve and parse media type from header; validate it is video/mp4
	contentType := header.Header.Get("Content-Type")
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Error parsing media type: ", err)
		return
	}
	if mediaType != "video/mp4" {
		respondWithError(w, http.StatusInternalServerError, "Invalid file type", nil)
		return
	}

	// create temp file
	tempFile, err := os.CreateTemp("", "tubely-upload.mp4")
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Error creating temp file: ", err)
		return
	}

	defer os.Remove(tempFile.Name())
	defer tempFile.Close()

	//copy source file to temp file; reset temp pointer to beginning of file
	if _, err := io.Copy(tempFile, srcFile); err != nil {
		respondWithError(w, http.StatusInternalServerError, "Error writing file to disk: ", err)
		return
	}
	_, err = tempFile.Seek(0, io.SeekStart)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Could not reset file pointer: ", err)
		return
	}

	// create filename
	key := getAssetPath(mediaType)

	// find aspect ratio
	aspectRatio, err := getVideoAspectRatio(tempFile.Name())
	var aspect string
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Error retrieving metadata: ", err)
		return
	}
	switch aspectRatio {
	case "16:9":
		aspect = "landscape"
	case "9:16":
		aspect = "portrait"
	default:
		aspect = "other"
	}

	key = fmt.Sprintf("%v/%v", aspect, key)

	// pre-process video
	processedPath, err := processVideoForFastStart(tempFile.Name())
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "", err)
		return
	}

	//open the file
	file, err := os.Open(processedPath)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Failed to open processed file: ", err)
	}
	defer os.Remove(processedPath)
	defer file.Close()

	//set params put object in s3 bucket
	params := s3.PutObjectInput{
		Bucket:      &cfg.s3Bucket,
		Key:         &key,
		ContentType: &mediaType,
		Body:        file,
	}
	_, err = cfg.s3Client.PutObject(context.Background(), &params)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Error uploading video: ", err)
		return
	}

	// update video URL in SQL table
	videoURL := fmt.Sprintf("%v,%v", cfg.s3Bucket, key)
	vidData.VideoURL = &videoURL
	fmt.Println(vidData)
	err = cfg.db.UpdateVideo(vidData)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Error updating video location: ", err)
		return
	}

	// update videoURL
	vidData, err = cfg.dbVideoToSignedVideo(vidData)
	respondWithJSON(w, http.StatusCreated, vidData)
}

func processVideoForFastStart(filePath string) (string, error) {
	outputPath := filePath + ".processing"
	processVideo := exec.Command("ffmpeg", "-i", filePath, "-c", "copy", "-movflags", "faststart", "-f", "mp4", outputPath)
	var stderr bytes.Buffer
	processVideo.Stderr = &stderr

	if err := processVideo.Run(); err != nil {
		return "", fmt.Errorf("Error processing video: %v", stderr.String())
	}

	return outputPath, nil
}
