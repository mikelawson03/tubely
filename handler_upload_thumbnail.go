package main

import (
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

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
	mediaType := header.Header.Get("Content-Type")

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

	//
	fileName, err := rand.Read(make([]byte, 32))
	fileExt := strings.TrimPrefix(mediaType, "image/")
	path := filepath.Join(cfg.assetsRoot, fmt.Sprintf("%v.%v", fileName, fileExt))
	dest, err := os.Create(path)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Error writing file to file system: ", err)
	}
	io.Copy(dest, file)

	// update thumbnail url in video struct and update in db
	thumbURL := fmt.Sprintf("http://localhost:%v/assets/%v.%v", cfg.port, videoID, fileExt)
	vidData.ThumbnailURL = &thumbURL
	err = cfg.db.UpdateVideo(vidData)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Error updating video thumbnail: ", err)
		return
	}

	respondWithJSON(w, http.StatusOK, vidData)
}
