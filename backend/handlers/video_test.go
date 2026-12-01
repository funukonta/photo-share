package handlers_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/photo-share/backend/storage"
)

// fakeVideo returns bytes that start with an ISO base media "ftyp" box of the given brand, padded to size.
func fakeVideo(brand string, size int) []byte {
	head := append([]byte{0, 0, 0, 0x18}, []byte("ftyp"+brand+"\x00\x00\x02\x00isomiso2")...)
	out := make([]byte, size)
	copy(out, head)
	return out
}

func uploadFiles(t *testing.T, base, room string, files map[string][]byte, names map[string]string) (*http.Response, []byte) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("nickname", "Rio")
	_ = w.WriteField("caption", "Road trip")
	for field, data := range files {
		part, err := w.CreateFormFile(field, names[field])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write(data)
	}
	_ = w.Close()

	req, _ := http.NewRequest(http.MethodPost, roomURL(base, room, "/photos"), &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

type uploadResp struct {
	Photo storage.Photo `json:"photo"`
}

func TestVideoUploadWithPosterAndRangeRequests(t *testing.T) {
	ts, _, _, room := setupTestServer(t, nil)

	video := fakeVideo("qt  ", 64*1024)
	resp, body := uploadFiles(t, ts.URL, room,
		map[string][]byte{"photo": video, "poster": makeSampleJPEG(t)},
		map[string]string{"photo": "IMG_0001.MOV", "poster": "poster.jpg"},
	)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload status %d: %s", resp.StatusCode, body)
	}
	var up uploadResp
	if err := json.Unmarshal(body, &up); err != nil {
		t.Fatal(err)
	}
	if up.Photo.MediaType != "video" || up.Photo.ContentType != "video/quicktime" || up.Photo.PosterURL == "" {
		t.Fatalf("unexpected photo: %+v", up.Photo)
	}

	// Range request: browsers need 206 to seek, and Safari to play at all.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+up.Photo.ImageURL, nil)
	req.Header.Set("Range", "bytes=0-99")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	part, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusPartialContent || len(part) != 100 || !bytes.Equal(part, video[:100]) {
		t.Fatalf("range: status %d, %d bytes", r.StatusCode, len(part))
	}
	if ct := r.Header.Get("Content-Type"); ct != "video/mp4" {
		t.Fatalf("QuickTime should be served as video/mp4, got %q", ct)
	}

	pr, err := http.Get(ts.URL + up.Photo.PosterURL)
	if err != nil {
		t.Fatal(err)
	}
	pr.Body.Close()
	if pr.StatusCode != http.StatusOK || pr.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("poster: status %d, type %q", pr.StatusCode, pr.Header.Get("Content-Type"))
	}
}

func TestVideoUploadWithoutPoster(t *testing.T) {
	ts, _, _, room := setupTestServer(t, nil)
	resp, body := uploadFiles(t, ts.URL, room,
		map[string][]byte{"photo": fakeVideo("mp42", 4096)},
		map[string]string{"photo": "clip.mp4"},
	)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload status %d: %s", resp.StatusCode, body)
	}
	var up uploadResp
	_ = json.Unmarshal(body, &up)
	if up.Photo.ContentType != "video/mp4" || up.Photo.PosterURL != "" {
		t.Fatalf("unexpected photo: %+v", up.Photo)
	}
	r, _ := http.Get(ts.URL + "/api/photos/" + up.Photo.ID + "/poster")
	r.Body.Close()
	if r.StatusCode != http.StatusNotFound {
		t.Fatalf("poster without one: status %d", r.StatusCode)
	}
}

func TestUploadSizeLimits(t *testing.T) {
	ts, _, _, room := setupTestServer(t, nil)

	// A 20 MB video is fine.
	resp, body := uploadFiles(t, ts.URL, room, map[string][]byte{"photo": fakeVideo("isom", 20<<20)}, map[string]string{"photo": "a.mp4"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("20 MB video: status %d: %s", resp.StatusCode, body)
	}

	// A 31 MB video is not.
	resp, body = uploadFiles(t, ts.URL, room, map[string][]byte{"photo": fakeVideo("isom", 31<<20)}, map[string]string{"photo": "b.mp4"})
	if resp.StatusCode != http.StatusRequestEntityTooLarge || !strings.Contains(string(body), "FILE_TOO_LARGE") {
		t.Fatalf("31 MB video: status %d: %s", resp.StatusCode, body)
	}

	// A 16 MB photo is over the photo limit even though it is under the video limit.
	big := append(makeSampleJPEG(t), make([]byte, 16<<20)...)
	resp, body = uploadFiles(t, ts.URL, room, map[string][]byte{"photo": big}, map[string]string{"photo": "c.jpg"})
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("16 MB photo: status %d: %s", resp.StatusCode, body)
	}
}

func TestUploadRejectsUnknownFiles(t *testing.T) {
	ts, _, _, room := setupTestServer(t, nil)
	resp, body := uploadFiles(t, ts.URL, room, map[string][]byte{"photo": []byte("just some text, not media")}, map[string]string{"photo": "notes.txt"})
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "UNSUPPORTED_MEDIA") {
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
	// HEIC stills share the ftyp box with MP4 but are not videos.
	resp, _ = uploadFiles(t, ts.URL, room, map[string][]byte{"photo": fakeVideo("heic", 2048)}, map[string]string{"photo": "x.heic"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("heic: status %d", resp.StatusCode)
	}
}
