package handlers

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/photo-share/backend/storage"
)

const (
	MaxImageSizeBytes  = 15 << 20 // 15 MB per photo
	MaxVideoSizeBytes  = 30 << 20 // 30 MB per video
	MaxPosterSizeBytes = 2 << 20  // still frame the phone sends with a video
	// MaxUploadSizeBytes caps the whole multipart request: the largest file plus its poster and form fields.
	MaxUploadSizeBytes = MaxVideoSizeBytes + MaxPosterSizeBytes + 1<<20
	// Parts beyond this many bytes are spooled to a temp file instead of held in memory.
	multipartMemoryBytes = 4 << 20
)

// errUnsupportedMedia means the bytes are neither a supported image nor a supported video.
var errUnsupportedMedia = errors.New("unsupported media type")

// sniffUpload reads the head of an uploaded file and returns its content type and file extension.
// The file is rewound afterwards so it can be streamed to storage.
func sniffUpload(file multipart.File, filename string) (contentType, ext string, err error) {
	head := make([]byte, 512)
	n, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", "", err
	}
	head = head[:n]
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", "", err
	}
	if n == 0 {
		return "", "", errUnsupportedMedia
	}

	if ct, ext, ok := videoTypeFor(head); ok {
		return ct, ext, nil
	}
	detected := http.DetectContentType(head)
	if ext, ok := imageExtensionForMIME(detected, filename); ok {
		if !strings.HasPrefix(detected, "image/") {
			detected = imageTypeForExt(ext)
		}
		return detected, ext, nil
	}
	return "", "", errUnsupportedMedia
}

// videoTypeFor recognises MP4 / QuickTime (ISO base media "ftyp" box) and WebM from the first bytes.
func videoTypeFor(head []byte) (contentType, ext string, ok bool) {
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		brand := string(head[8:12])
		switch {
		case brand == "qt  ":
			return "video/quicktime", ".mov", true
		case strings.HasPrefix(brand, "heic"), strings.HasPrefix(brand, "heix"), strings.HasPrefix(brand, "mif1"),
			strings.HasPrefix(brand, "msf1"), strings.HasPrefix(brand, "avif"):
			return "", "", false // HEIF/AVIF still images share the ftyp box
		default:
			return "video/mp4", ".mp4", true
		}
	}
	if len(head) >= 4 && bytes.Equal(head[:4], []byte{0x1A, 0x45, 0xDF, 0xA3}) && bytes.Contains(head, []byte("webm")) {
		return "video/webm", ".webm", true
	}
	return "", "", false
}

func imageTypeForExt(ext string) string {
	switch ext {
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	}
	return "image/jpeg"
}

// readPoster reads the optional "poster" part sent with a video: a small JPEG/PNG/WebP still frame.
// A missing or invalid poster is not an error; the wall then shows the video's first frame instead.
func readPoster(r *http.Request) ([]byte, string, string) {
	file, header, err := r.FormFile("poster")
	if err != nil {
		return nil, "", ""
	}
	defer file.Close()
	if header.Size <= 0 || header.Size > MaxPosterSizeBytes {
		return nil, "", ""
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxPosterSizeBytes+1))
	if err != nil || len(data) == 0 || len(data) > MaxPosterSizeBytes {
		return nil, "", ""
	}
	ct := http.DetectContentType(data)
	switch ct {
	case "image/jpeg", "image/png", "image/webp":
		ext, _ := imageExtensionForMIME(ct, "")
		return data, ct, ext
	}
	return nil, "", ""
}

// servedContentType is the Content-Type sent to browsers. QuickTime files from iPhones are ISO base media
// like MP4, and browsers that refuse "video/quicktime" play them fine when labelled as MP4.
func servedContentType(stored string) string {
	if stored == "video/quicktime" {
		return "video/mp4"
	}
	return stored
}

// deleteStoredFiles removes a photo's file and, for videos, its poster. Errors are logged, not returned:
// the database row is already gone and a leftover file only costs disk space.
func (a *API) deleteStoredFiles(ctx context.Context, p storage.Photo) {
	if err := a.Objects.DeletePhoto(ctx, p.ObjectKey); err != nil {
		log.Printf("delete file %q for photo %s: %v", p.ObjectKey, p.ID, err)
	}
	if p.PosterKey != "" {
		if err := a.Objects.DeletePhoto(ctx, p.PosterKey); err != nil {
			log.Printf("delete poster %q for photo %s: %v", p.PosterKey, p.ID, err)
		}
	}
}
