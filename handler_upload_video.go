package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"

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
	io.Copy(tempFile, srcFile)
	tempFile.Seek(0, io.SeekStart)

	// create filename
	fileExt := mediaTypeToExt(mediaType)
	b := make([]byte, 32)
	_, err = rand.Read(b)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Error generating random filename: ", err)
	}
	randStr := base64.RawURLEncoding.EncodeToString(b)
	fileName := fmt.Sprintf("%v%v", randStr, fileExt)

	//set params put object in s3 bucket
	params := s3.PutObjectInput{
		Bucket:      &cfg.s3Bucket,
		Key:         &fileName,
		ContentType: &mediaType,
		Body:        tempFile,
	}
	_, err = cfg.s3Client.PutObject(context.Background(), &params)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Error uploading video: ", err)
		return
	}

	// update video URL in SQL table
	videoURL := fmt.Sprintf("https://%v.s3.%v.amazonaws.com/%v", cfg.s3Bucket, cfg.s3Region, fileName)
	vidData.VideoURL = &videoURL
	err = cfg.db.UpdateVideo(vidData)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Error updating video location: ", err)
		return
	}

	respondWithJSON(w, http.StatusCreated, vidData)
}
