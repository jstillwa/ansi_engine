package mattermost

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{
		color.RGBA{0, 0, 0, 255},
		color.RGBA{0x55, 0xFF, 0xFF, 255},
	})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func makeTestGIF(t *testing.T, w, h, frames int) []byte {
	t.Helper()
	pal := color.Palette{
		color.RGBA{0, 0, 0, 255},
		color.RGBA{0xFF, 0xFF, 0x55, 255},
	}
	g := &gif.GIF{
		Image: make([]*image.Paletted, frames),
		Delay: make([]int, frames),
	}
	for i := 0; i < frames; i++ {
		frame := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		frame.SetColorIndex(0, 0, uint8(i%2))
		g.Image[i] = frame
		g.Delay[i] = 45
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatalf("gif.EncodeAll: %v", err)
	}
	return buf.Bytes()
}

// makeMinimalOverBudgetGIF constructs a valid GIF89a header + N tiny 1x1
// image descriptors declaring a large logical screen (w x h) so inspectGIFHeader
// counts frames cleanly without allocating giant pixel arrays.
func makeMinimalOverBudgetGIF(w, h, frames int) []byte {
	var buf bytes.Buffer
	buf.WriteString("GIF89a")
	var lsd [7]byte
	binary.LittleEndian.PutUint16(lsd[0:2], uint16(w))
	binary.LittleEndian.PutUint16(lsd[2:4], uint16(h))
	lsd[4] = 0x80 // GCT present, 2 colors (6 bytes)
	buf.Write(lsd[:])
	buf.Write([]byte{0, 0, 0, 255, 255, 255}) // 2-entry GCT

	for i := 0; i < frames; i++ {
		// Graphic Control Extension (0x21 0xF9 0x04 ... 0x00)
		buf.Write([]byte{0x21, 0xF9, 0x04, 0x00, 0x05, 0x00, 0x00, 0x00})
		// Image Descriptor (0x2C + 9 bytes) + LZW min code size (2) + 1 subblock + terminator
		buf.Write([]byte{0x2C, 0, 0, 0, 0, 1, 0, 1, 0, 0x00, 0x02, 0x02, 0x4C, 0x01, 0x00})
	}
	buf.WriteByte(0x3B) // Trailer
	return buf.Bytes()
}

func TestClient_UploadFile(t *testing.T) {
	pngBytes := makeTestPNG(t, 64, 32)
	var gotAuth, gotChannel, gotFilename, gotPartCT string
	var gotBytes []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v4/files" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			t.Errorf("ParseMultipartForm: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		gotChannel = r.FormValue("channel_id")
		f, fh, err := r.FormFile("files")
		if err != nil {
			t.Errorf("FormFile(files): %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer f.Close()
		gotFilename = fh.Filename
		gotPartCT = fh.Header.Get("Content-Type")
		gotBytes, _ = io.ReadAll(f)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(FileUploadResponse{
			FileInfos: []FileInfo{
				{
					ID:              "fileid26chars0000000000001",
					Name:            fh.Filename,
					Extension:       "png",
					Size:            int64(len(gotBytes)),
					MimeType:        "image/png",
					Width:           64,
					Height:          32,
					HasPreviewImage: true,
				},
			},
		})
	}))
	defer srv.Close()

	cl := &Client{
		BaseURL:    srv.URL + "/",
		Token:      "secret-bot-token",
		HTTPClient: srv.Client(),
	}

	fi, err := cl.UploadFile(context.Background(), "chan-42", "cybernet.png", pngBytes)
	if err != nil {
		t.Fatalf("UploadFile error: %v", err)
	}
	if gotAuth != "Bearer secret-bot-token" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if gotChannel != "chan-42" || gotFilename != "cybernet.png" {
		t.Fatalf("channel=%q filename=%q", gotChannel, gotFilename)
	}
	if !strings.HasPrefix(gotPartCT, "image/png") {
		t.Fatalf("part Content-Type = %q, want image/png", gotPartCT)
	}
	if !bytes.Equal(gotBytes, pngBytes) {
		t.Fatalf("uploaded bytes did not match original PNG")
	}
	if fi.ID != "fileid26chars0000000000001" || fi.Width != 64 || fi.Height != 32 {
		t.Fatalf("unexpected FileInfo: %+v", fi)
	}

	// Validation errors (never hit network).
	if _, err := (&Client{}).UploadFile(context.Background(), "ch", "a.png", pngBytes); !errors.Is(err, ErrEmptyBaseURL) {
		t.Fatalf("expected ErrEmptyBaseURL, got %v", err)
	}
	if _, err := (&Client{BaseURL: srv.URL}).UploadFile(context.Background(), "ch", "a.png", pngBytes); !errors.Is(err, ErrEmptyToken) {
		t.Fatalf("expected ErrEmptyToken, got %v", err)
	}
	if _, err := cl.UploadFile(context.Background(), "", "a.png", pngBytes); !errors.Is(err, ErrEmptyChannelID) {
		t.Fatalf("expected ErrEmptyChannelID, got %v", err)
	}
	if _, err := cl.UploadFile(context.Background(), "ch", "a.png", nil); !errors.Is(err, ErrEmptyFileData) {
		t.Fatalf("expected ErrEmptyFileData, got %v", err)
	}
}

func TestClient_CreatePost_And_APIError(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/api/v4/posts" || r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok-123" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(APIError{
				StatusCode: 401,
				ID:         "api.context.session_expired.app_error",
				Message:    "Invalid or expired session",
			})
			return
		}
		var payload PostPayload
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if payload.ChannelID == "fail-chan" {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(APIError{
				StatusCode:    400,
				ID:            "model.post.is_valid.message_length.app_error",
				Message:       "Invalid message parameter.",
				DetailedError: "message too long",
				RequestID:     "req-1",
			})
			return
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(PostResponse{
			ID:        "postid-001",
			ChannelID: payload.ChannelID,
			Message:   payload.Message,
			FileIDs:   payload.FileIDs,
			Props:     payload.Props,
		})
	}))
	defer srv.Close()

	cl := &Client{BaseURL: srv.URL, Token: "tok-123", HTTPClient: srv.Client()}

	// Client-side MaxPostRunes guard must reject without hitting the server!
	_, err := cl.CreatePost(context.Background(), &PostPayload{
		ChannelID: "ch1",
		Message:   strings.Repeat("█", MaxPostRunes+1),
	})
	if !errors.Is(err, ErrPostTooLong) {
		t.Fatalf("expected ErrPostTooLong, got %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 server hits on client-side overflow, got %d", hits.Load())
	}

	// Valid card post succeeds.
	c := makeTestCanvasWithSAUCE()
	card, _, err := BuildCardPost(c, "WELCOME TO CYBERNET", PostOptions{ChannelID: "ch1"})
	if err != nil {
		t.Fatalf("BuildCardPost: %v", err)
	}
	resp, err := cl.CreatePost(context.Background(), card)
	if err != nil {
		t.Fatalf("CreatePost error: %v", err)
	}
	if resp.ID != "postid-001" || resp.Props == nil || len(resp.Props.Attachments) != 1 {
		t.Fatalf("unexpected PostResponse: %+v", resp)
	}

	// Structured Mattermost APIError decoding.
	_, err = cl.CreatePost(context.Background(), &PostPayload{ChannelID: "fail-chan", Message: "hi"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *APIError, got %T (%v)", err, err)
	}
	if apiErr.StatusCode != 400 || apiErr.ID != "model.post.is_valid.message_length.app_error" || !strings.Contains(apiErr.Error(), "message too long") {
		t.Fatalf("unexpected APIError: %+v (%s)", apiErr, apiErr.Error())
	}

	// Concurrent CreatePost calls under -race.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := cl.CreatePost(context.Background(), &PostPayload{ChannelID: "ch1", Message: "```ascii\nRACE OK\n```"})
			if err != nil {
				t.Errorf("concurrent CreatePost failed: %v", err)
			}
		}()
	}
	wg.Wait()
}

func TestClient_UploadAndPost_EndToEndAndPreUploadGuards(t *testing.T) {
	var uploadHits, postHits atomic.Int32
	var receivedPost PostPayload

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v4/files":
			uploadHits.Add(1)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(FileUploadResponse{
				FileInfos: []FileInfo{{ID: "uploaded-file-99"}},
			})
		case "/api/v4/posts":
			postHits.Add(1)
			_ = json.NewDecoder(r.Body).Decode(&receivedPost)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(PostResponse{
				ID:        "post-99",
				ChannelID: receivedPost.ChannelID,
				FileIDs:   receivedPost.FileIDs,
				Props:     receivedPost.Props,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cl := &Client{BaseURL: srv.URL, Token: "bot-tok", HTTPClient: srv.Client()}
	c := makeTestCanvasWithSAUCE()

	// 1) Pre-upload GIF budget check rejects over-budget GIF with ZERO HTTP requests!
	overGIF := makeMinimalOverBudgetGIF(640, 800, 70) // 640*800*70 = 35,840,000 > 33,177,600
	_, _, err := cl.UploadAndPost(context.Background(), "ch1", "baud.gif", overGIF, c, MediaInfo{}, PostOptions{})
	if !errors.Is(err, ErrResolutionExceeded) {
		t.Fatalf("expected ErrResolutionExceeded from auto-inspected GIF, got %v", err)
	}
	if uploadHits.Load() != 0 || postHits.Load() != 0 {
		t.Fatalf("over-budget GIF must NOT hit network: uploads=%d posts=%d", uploadHits.Load(), postHits.Load())
	}

	// 2) Pre-upload WebP rejection via magic bytes with empty MediaInfo!
	fakeWebP := append([]byte("RIFF\x10\x00\x00\x00WEBP"), make([]byte, 16)...)
	_, _, err = cl.UploadAndPost(context.Background(), "ch1", "art.bin", fakeWebP, c, MediaInfo{}, PostOptions{})
	if !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("expected ErrUnsupportedFormat for WebP magic bytes, got %v", err)
	}
	if uploadHits.Load() != 0 {
		t.Fatalf("WebP must NOT hit network")
	}

	// 3) Happy path: real PNG + SAUCE BBS card!
	pngData := makeTestPNG(t, 640, 350)
	resp, warnings, err := cl.UploadAndPost(context.Background(), "ch-art", "cybernet.png", pngData, c, MediaInfo{}, PostOptions{
		IncludeCard: true,
		Footer:      "Rendered by ansi_engine",
	})
	if err != nil {
		t.Fatalf("UploadAndPost(PNG) error: %v", err)
	}
	if uploadHits.Load() != 1 || postHits.Load() != 1 {
		t.Fatalf("expected 1 upload + 1 post, got %d/%d", uploadHits.Load(), postHits.Load())
	}
	if resp.ID != "post-99" || len(receivedPost.FileIDs) != 1 || receivedPost.FileIDs[0] != "uploaded-file-99" {
		t.Fatalf("unexpected post response / file_ids: resp=%+v post=%+v", resp, receivedPost)
	}
	if receivedPost.Props == nil || len(receivedPost.Props.Attachments) != 1 || receivedPost.Props.Attachments[0].Color != "#55FFFF" {
		t.Fatalf("missing SAUCE card attachment: %+v", receivedPost.Props)
	}
	if len(warnings) != 0 {
		t.Fatalf("640x350 PNG should produce zero warnings, got %v", warnings)
	}

	// 4) Happy path: real 2-frame blink GIF within budget!
	blinkGIF := makeTestGIF(t, 64, 32, 2)
	_, _, err = cl.UploadAndPost(context.Background(), "ch-art", "blink.gif", blinkGIF, c, MediaInfo{}, PostOptions{})
	if err != nil {
		t.Fatalf("UploadAndPost(2-frame GIF) error: %v", err)
	}
	if uploadHits.Load() != 2 || postHits.Load() != 2 {
		t.Fatalf("expected 2 uploads + 2 posts, got %d/%d", uploadHits.Load(), postHits.Load())
	}

	// 5) Context cancellation returns cleanly.
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := cl.UploadAndPost(cancelCtx, "ch-art", "cybernet.png", pngData, c, MediaInfo{}, PostOptions{}); err == nil {
		t.Fatalf("expected error on canceled context")
	}
}

func TestClient_PostWebhook(t *testing.T) {
	var hits atomic.Int32
	var received WebhookPayload

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if received.Channel == "missing" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"id":"web.incoming_webhook.channel.app_error","message":"Couldn't find the channel.","status_code":404}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	cl := &Client{WebhookURL: srv.URL + "/hooks/abc123", HTTPClient: srv.Client()}

	// Client-side overflow guard prevents Mattermost naive webhook splitting.
	err := cl.PostWebhook(context.Background(), &WebhookPayload{
		Text: strings.Repeat("A", MaxPostRunes+1),
	})
	if !errors.Is(err, ErrPostTooLong) || hits.Load() != 0 {
		t.Fatalf("expected client-side ErrPostTooLong with 0 hits, got err=%v hits=%d", err, hits.Load())
	}

	// Valid BBS card webhook payload.
	c := makeTestCanvasWithSAUCE()
	card, _, err := BuildCardPost(c, "BULLETIN #42", PostOptions{OverrideUsername: "SYSOP", OverrideIconEmoji: "pager"})
	if err != nil {
		t.Fatalf("BuildCardPost: %v", err)
	}
	wp, _, err := BuildWebhookPayload(card, "bbs-general")
	if err != nil {
		t.Fatalf("BuildWebhookPayload: %v", err)
	}
	if err := cl.PostWebhook(context.Background(), wp); err != nil {
		t.Fatalf("PostWebhook error: %v", err)
	}
	if received.Channel != "bbs-general" || received.Username != "SYSOP" || len(received.Attachments) != 1 {
		t.Fatalf("unexpected webhook received: %+v", received)
	}

	// Webhook HTTP 404 error decoding.
	err = cl.PostWebhook(context.Background(), &WebhookPayload{Channel: "missing", Text: "hi"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 404 {
		t.Fatalf("expected 404 *APIError, got %v", err)
	}

	// Empty webhook URL error.
	if err := (&Client{}).PostWebhook(context.Background(), &WebhookPayload{}); !errors.Is(err, ErrEmptyWebhookURL) {
		t.Fatalf("expected ErrEmptyWebhookURL, got %v", err)
	}
}

func TestBuildDryRunPlan(t *testing.T) {
	c := makeTestCanvasWithSAUCE()

	// 1) Media dry-run plan (upload_file + create_post).
	mediaInfo := MediaInfo{Format: "png", Filename: "cybernet.png", Width: 640, Height: 400, Frames: 1, ByteSize: 12345}
	post, warnings, err := BuildMediaPost(c, "<uploaded-file-id>", mediaInfo, PostOptions{
		ChannelID:   "ch-demo",
		IncludeCard: true,
	})
	if err != nil {
		t.Fatalf("BuildMediaPost: %v", err)
	}

	cl := &Client{BaseURL: "https://mm.bbs.local"}
	plan := cl.BuildDryRunPlan(DryRunOptions{
		Mode:      "media",
		ChannelID: "ch-demo",
		Filename:  "cybernet.png",
		Media:     &mediaInfo,
		Posts:     []*PostPayload{post},
		Warnings:  warnings,
	})
	if plan.Mode != "media" || len(plan.Steps) != 2 || plan.TotalPosts != 1 {
		t.Fatalf("unexpected media dry-run plan: %+v", plan)
	}
	if plan.Steps[0].Action != "upload_file" || plan.Steps[0].URL != "https://mm.bbs.local/api/v4/files" {
		t.Fatalf("unexpected step 0: %+v", plan.Steps[0])
	}
	if plan.Steps[1].Action != "create_post" || plan.Steps[1].URL != "https://mm.bbs.local/api/v4/posts" {
		t.Fatalf("unexpected step 1: %+v", plan.Steps[1])
	}
	rawJSON, err := plan.JSON()
	if err != nil || !strings.Contains(string(rawJSON), "/api/v4/files") || !strings.Contains(string(rawJSON), "#55FFFF") {
		t.Fatalf("unexpected dry-run JSON (err=%v): %s", err, string(rawJSON))
	}

	// 2) Webhook dry-run plan.
	wp := &WebhookPayload{Channel: "general", Text: "```ascii\nHI\n```"}
	wPlan := (&Client{WebhookURL: "https://mm.bbs.local/hooks/xyz"}).BuildDryRunPlan(DryRunOptions{
		Webhook: wp,
	})
	if wPlan.Mode != "webhook" || len(wPlan.Steps) != 1 || wPlan.Steps[0].Action != "post_webhook" || wPlan.Steps[0].URL != "https://mm.bbs.local/hooks/xyz" {
		t.Fatalf("unexpected webhook dry-run plan: %+v", wPlan)
	}

	// 3) Over-budget GIF dry-run surfaces validation error cleanly in Warnings.
	badGIF := MediaInfo{Format: "gif", Filename: "huge.gif", Width: 640, Height: 800, Frames: 100}
	badPlan := BuildDryRunPlan(DryRunOptions{
		Media: &badGIF,
	})
	foundErrWarn := false
	for _, w := range badPlan.Warnings {
		if strings.Contains(w, "VALIDATION ERROR") && strings.Contains(w, "33177600") {
			foundErrWarn = true
		}
	}
	if !foundErrWarn {
		t.Fatalf("expected validation error warning in dry-run plan, got %v", badPlan.Warnings)
	}
}

func TestClient_ErrorPaths(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/api/v4/files":
			if r.Header.Get("Authorization") == "Bearer empty-resp" {
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"file_infos":[]}`))
				return
			}
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			_, _ = w.Write([]byte(`{"id":"api.file.upload_file.too_large.app_error","message":"File too large","status_code":413}`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	cl := &Client{BaseURL: srv.URL, Token: "tok", HTTPClient: srv.Client()}
	pngBytes := makeTestPNG(t, 16, 16)

	// UploadFile HTTP 413 APIError.
	_, err := cl.UploadFile(context.Background(), "ch1", "", pngBytes)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 413 {
		t.Fatalf("expected 413 *APIError, got %v", err)
	}

	// UploadFile empty file_infos response.
	clEmpty := &Client{BaseURL: srv.URL, Token: "empty-resp", HTTPClient: srv.Client()}
	if _, err := clEmpty.UploadFile(context.Background(), "ch1", "a.bin", pngBytes); err == nil {
		t.Fatalf("expected error on empty file_infos")
	}

	// CreatePost nil payload & missing channel.
	if _, err := cl.CreatePost(context.Background(), nil); !errors.Is(err, ErrNilPayload) {
		t.Fatalf("expected ErrNilPayload, got %v", err)
	}
	if _, err := cl.CreatePost(context.Background(), &PostPayload{}); !errors.Is(err, ErrEmptyChannelID) {
		t.Fatalf("expected ErrEmptyChannelID, got %v", err)
	}

	// UploadAndPost oversized companion message rejects BEFORE uploading.
	beforeHits := hits.Load()
	_, _, err = cl.UploadAndPost(context.Background(), "ch1", "a.png", pngBytes, nil, MediaInfo{}, PostOptions{
		Message: strings.Repeat("x", MaxPostRunes+1),
	})
	if !errors.Is(err, ErrPostTooLong) {
		t.Fatalf("expected ErrPostTooLong, got %v", err)
	}
	if hits.Load() != beforeHits {
		t.Fatalf("oversized companion message should reject before uploading")
	}
}
