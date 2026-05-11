package main

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"

	"github.com/bootdotdev/learn-file-storage-s3-golang-starter/internal/auth"
	"github.com/google/uuid"
)

func (cfg *apiConfig) handlerUploadThumbnail(w http.ResponseWriter, r *http.Request) {
	videoIDString := r.PathValue("videoID")
	videoID, err := uuid.Parse(videoIDString)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid ID", err)
		return
	}

	token, err := auth.GetBearerToken(r.Header)
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "Couldn't find JWT", err)
		return
	}

	userID, err := auth.ValidateJWT(token, cfg.jwtSecret)
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "Couldn't validate JWT", err)
		return
	}

	fmt.Println("uploading thumbnail for video", videoID, "by user", userID)

	// parse form data
	const maxMemory = 10 << 20
	r.ParseMultipartForm(maxMemory)

	// get image data and content type
	file, header, err := r.FormFile("thumbnail")
	mediaType, _, err := mime.ParseMediaType(header.Header.Get("Content-Type"))
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "Invalid Content-Type: ", err)
		return
	}

	if mediaType != "image/jpeg" && mediaType != "image/png" {
		respondWithError(w, http.StatusBadRequest, "Invalid file type", nil)
		return
	}

	// get image metadata
	vidData, err := cfg.db.GetVideo(videoID)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Error retrieving metadata: ", err)
		return
	}

	// authorize user
	if userID != vidData.UserID {
		respondWithError(w, http.StatusUnauthorized, "Only video author may perform this task", nil)
		return
	}

	// Create filename and get file extension
	fileExt := mediaTypeToExt(mediaType)
	b := make([]byte, 32)
	_, err = rand.Read(b)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Error generating random filename: ", err)
	}
	randStr := base64.RawURLEncoding.EncodeToString(b)
	fileName := randStr + fileExt

	// Build filepath and copy file to path
	path := filepath.Join(cfg.assetsRoot, fileName)
	dest, err := os.Create(path)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Error writing file to file system: ", err)
	}
	io.Copy(dest, file)

	// update thumbnail url in video struct and update in db
	thumbURL := fmt.Sprintf("http://localhost:%v/assets/%v", cfg.port, fileName)
	vidData.ThumbnailURL = &thumbURL
	err = cfg.db.UpdateVideo(vidData)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Error updating video thumbnail: ", err)
		return
	}

	respondWithJSON(w, http.StatusOK, vidData)
}
