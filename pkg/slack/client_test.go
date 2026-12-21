package slack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/sauce"
)

func TestClientUploadAndShareThreeStepWithBlocksNeverSetsInitialComment(t *testing.T) {
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x01, 0x02, 0x03, 0x04}

	var mu sync.Mutex
	var steps []string
	var receivedBinary []byte
	var binaryAuthHeader string
	var binaryContentType string
	var completeRaw map[string]any

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		steps = append(steps, r.Method+" "+r.URL.Path)
		mu.Unlock()

		switch r.URL.Path {
		case "/files.getUploadURLExternal":
			if got := r.Header.Get("Authorization"); got != "Bearer xoxb-test-token" {
				t.Errorf("step 1 Authorization = %q, want Bearer xoxb-test-token", got)
			}
			if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
				t.Errorf("step 1 Content-Type = %q, want application/x-www-form-urlencoded", ct)
			}
			if err := r.ParseForm(); err != nil {
				t.Fatalf("step 1 ParseForm error: %v", err)
			}
			if r.Form.Get("filename") != "cyber-bbs.png" {
				t.Errorf("filename = %q, want cyber-bbs.png", r.Form.Get("filename"))
			}
			if r.Form.Get("length") != fmt.Sprintf("%d", len(pngBytes)) {
				t.Errorf("length = %q, want %d", r.Form.Get("length"), len(pngBytes))
			}
			if r.Form.Get("alt_txt") != "ANSI art banner" {
				t.Errorf("alt_txt = %q, want ANSI art banner", r.Form.Get("alt_txt"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":         true,
				"upload_url": srv.URL + "/upload/F_PNG_1",
				"file_id":    "F_PNG_1",
			})

		case "/upload/F_PNG_1":
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			receivedBinary = body
			binaryAuthHeader = r.Header.Get("Authorization")
			binaryContentType = r.Header.Get("Content-Type")
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("OK"))

		case "/files.completeUploadExternal":
			if got := r.Header.Get("Authorization"); got != "Bearer xoxb-test-token" {
				t.Errorf("step 3 Authorization = %q, want Bearer xoxb-test-token", got)
			}
			if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Errorf("step 3 Content-Type = %q, want application/json", ct)
			}
			var m map[string]any
			if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
				t.Fatalf("step 3 decode JSON: %v", err)
			}
			mu.Lock()
			completeRaw = m
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"files": []map[string]any{
					{"id": "F_PNG_1", "title": "CYBER-BBS.ANS", "permalink": "https://slack.example/files/F_PNG_1"},
				},
			})

		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	canvas := makeTestCanvas(80, 25, ansi.VGA(ansi.VGACyan), ansi.VGA(ansi.VGABlack), &sauce.Record{
		Title:    "CYBER-BBS.ANS",
		Author:   "RadMan",
		Group:    "ACiD",
		Date:     "19950704",
		DataType: sauce.DataTypeCharacter,
		FileType: sauce.FileTypeANSi,
		TInfoS:   "IBM VGA",
	})
	mediaBlocks, _ := BuildMediaBlocks(canvas, MessageOptions{MediaFormat: "PNG"})

	client := &Client{
		Token:      "xoxb-test-token",
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	}

	res, err := client.UploadAndShare(context.Background(), UploadRequest{
		ChannelID:      "C01234567",
		ThreadTS:       "1700000000.000100",
		Filename:       "cyber-bbs.png",
		Title:          "CYBER-BBS.ANS",
		AltText:        "ANSI art banner",
		Data:           pngBytes,
		Blocks:         mediaBlocks,
		InitialComment: "MUST BE OMITTED WHEN BLOCKS ARE PRESENT",
	})
	if err != nil {
		t.Fatalf("UploadAndShare error: %v", err)
	}

	wantSteps := []string{
		"POST /files.getUploadURLExternal",
		"POST /upload/F_PNG_1",
		"POST /files.completeUploadExternal",
	}
	if strings.Join(steps, ",") != strings.Join(wantSteps, ",") {
		t.Fatalf("steps = %v, want %v", steps, wantSteps)
	}
	if !bytes.Equal(receivedBinary, pngBytes) {
		t.Errorf("uploaded binary mismatch")
	}
	if binaryAuthHeader != "" {
		t.Errorf("presigned upload URL should not receive Authorization header, got %q", binaryAuthHeader)
	}
	if binaryContentType != "image/png" {
		t.Errorf("step 2 Content-Type = %q, want image/png", binaryContentType)
	}
	if _, hasInitialComment := completeRaw["initial_comment"]; hasInitialComment {
		t.Fatalf("CRITICAL Slack violation: initial_comment must NEVER be sent when blocks is non-empty! payload=%v", completeRaw)
	}
	if _, hasBlocks := completeRaw["blocks"]; !hasBlocks {
		t.Fatalf("expected blocks in completeUploadExternal payload")
	}
	if completeRaw["channel_id"] != "C01234567" || completeRaw["thread_ts"] != "1700000000.000100" {
		t.Errorf("channel_id/thread_ts mismatch: %v", completeRaw)
	}
	if res.FileID != "F_PNG_1" || len(res.Files) != 1 || len(res.Warnings) == 0 {
		t.Errorf("unexpected UploadResult: %+v", res)
	}
}

func TestClientUploadAndShareWithCompanionTextSnippet(t *testing.T) {
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x00, 0x01}
	companionText := "+-----------+\n| RAW ASCII |\n+-----------+"

	var callNum int32
	var gotSnippetType string
	var gotCompleteFiles []any

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/files.getUploadURLExternal":
			_ = r.ParseForm()
			n := atomic.AddInt32(&callNum, 1)
			if n == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok":         true,
					"upload_url": srv.URL + "/upload/primary",
					"file_id":    "F_PRIMARY",
				})
			} else {
				gotSnippetType = r.Form.Get("snippet_type")
				if r.Form.Get("filename") != "art.txt" {
					t.Errorf("companion filename = %q, want art.txt", r.Form.Get("filename"))
				}
				if r.Form.Get("length") != fmt.Sprintf("%d", len(companionText)) {
					t.Errorf("companion length = %q, want %d", r.Form.Get("length"), len(companionText))
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok":         true,
					"upload_url": srv.URL + "/upload/companion",
					"file_id":    "F_SNIPPET",
				})
			}

		case "/upload/primary", "/upload/companion":
			w.WriteHeader(http.StatusOK)

		case "/files.completeUploadExternal":
			var m map[string]any
			_ = json.NewDecoder(r.Body).Decode(&m)
			gotCompleteFiles, _ = m["files"].([]any)
			if m["initial_comment"] != "Raw + PNG attached" {
				t.Errorf("expected initial_comment when blocks empty, got %v", m["initial_comment"])
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"files": []map[string]any{
					{"id": "F_PRIMARY", "title": "Art"},
					{"id": "F_SNIPPET", "title": "Art (Raw Text)"},
				},
			})
		}
	}))
	defer srv.Close()

	client := &Client{Token: "xoxb-test", BaseURL: srv.URL, HTTPClient: srv.Client()}
	res, err := client.UploadAndShare(context.Background(), UploadRequest{
		ChannelID:      "C999",
		Filename:       "art.png",
		Title:          "Art",
		Data:           pngBytes,
		InitialComment: "Raw + PNG attached",
		CompanionText:  companionText,
	})
	if err != nil {
		t.Fatalf("UploadAndShare companion error: %v", err)
	}
	if gotSnippetType != "text" {
		t.Errorf("companion snippet_type = %q, want text", gotSnippetType)
	}
	if len(gotCompleteFiles) != 2 {
		t.Fatalf("expected 2 files in atomic completeUploadExternal call, got %d", len(gotCompleteFiles))
	}
	if res.FileID != "F_PRIMARY" || res.CompanionFileID != "F_SNIPPET" {
		t.Errorf("unexpected IDs: %+v", res)
	}

	// Verify > 1 MiB companion text snippet fails before any HTTP request.
	oversized := strings.Repeat("A", MaxSnippetBytes+1)
	_, err = client.UploadAndShare(context.Background(), UploadRequest{
		ChannelID:     "C999",
		Filename:      "art.png",
		Data:          pngBytes,
		CompanionText: oversized,
	})
	if !errors.Is(err, ErrSnippetTooLarge) {
		t.Errorf("expected ErrSnippetTooLarge, got %v", err)
	}
}

func TestClientUploadAndShareNotInChannelAutoJoinAndError(t *testing.T) {
	t.Run("auto_join_false_returns_clear_error", func(t *testing.T) {
		joinCalled := false
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/files.getUploadURLExternal":
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "upload_url": srv.URL + "/bin", "file_id": "F1"})
			case "/bin":
				w.WriteHeader(http.StatusOK)
			case "/files.completeUploadExternal":
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "not_in_channel"})
			case "/conversations.join":
				joinCalled = true
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
			}
		}))
		defer srv.Close()

		c := &Client{Token: "xoxb-1", BaseURL: srv.URL, HTTPClient: srv.Client()}
		_, err := c.UploadAndShare(context.Background(), UploadRequest{
			ChannelID: "C_NOJOIN",
			Filename:  "art.png",
			Data:      []byte{1, 2, 3},
			AutoJoin:  false,
		})
		if !errors.Is(err, ErrNotInChannel) {
			t.Fatalf("expected ErrNotInChannel, got %v", err)
		}
		if joinCalled {
			t.Errorf("conversations.join should NOT be called when AutoJoin is false")
		}
		if !strings.Contains(err.Error(), "/invite @bot") || !strings.Contains(err.Error(), "channels:join") {
			t.Errorf("error should give actionable instructions, got: %v", err)
		}
	})

	t.Run("auto_join_true_joins_and_retries_step3", func(t *testing.T) {
		var completeAttempts int32
		var joinChannel string

		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/files.getUploadURLExternal":
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "upload_url": srv.URL + "/bin", "file_id": "F_JOIN"})
			case "/bin":
				w.WriteHeader(http.StatusOK)
			case "/conversations.join":
				var req struct {
					Channel string `json:"channel"`
				}
				_ = json.NewDecoder(r.Body).Decode(&req)
				joinChannel = req.Channel
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
			case "/files.completeUploadExternal":
				if atomic.AddInt32(&completeAttempts, 1) == 1 {
					_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "not_in_channel"})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok":    true,
					"files": []map[string]any{{"id": "F_JOIN"}},
				})
			}
		}))
		defer srv.Close()

		c := &Client{Token: "xoxb-1", BaseURL: srv.URL, HTTPClient: srv.Client()}
		res, err := c.UploadAndShare(context.Background(), UploadRequest{
			ChannelID: "C_PUBLIC",
			Filename:  "art.png",
			Data:      []byte{1, 2, 3},
			AutoJoin:  true,
		})
		if err != nil {
			t.Fatalf("expected retry after AutoJoin to succeed, got %v", err)
		}
		if joinChannel != "C_PUBLIC" || !res.JoinedChannel || atomic.LoadInt32(&completeAttempts) != 2 {
			t.Errorf("unexpected join/retry state: joinChannel=%q joined=%v attempts=%d", joinChannel, res.JoinedChannel, completeAttempts)
		}
	})

	t.Run("auto_join_private_channel_failure_reports_invite_hint", func(t *testing.T) {
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/files.getUploadURLExternal":
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "upload_url": srv.URL + "/bin", "file_id": "F_PRIV"})
			case "/bin":
				w.WriteHeader(http.StatusOK)
			case "/files.completeUploadExternal":
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "not_in_channel"})
			case "/conversations.join":
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "method_not_supported_for_channel_type"})
			}
		}))
		defer srv.Close()

		c := &Client{Token: "xoxb-1", BaseURL: srv.URL, HTTPClient: srv.Client()}
		_, err := c.UploadAndShare(context.Background(), UploadRequest{
			ChannelID: "G_PRIVATE",
			Filename:  "art.png",
			Data:      []byte{1, 2, 3},
			AutoJoin:  true,
		})
		if !errors.Is(err, ErrNotInChannel) || !strings.Contains(err.Error(), "/invite @bot") {
			t.Fatalf("expected wrapped ErrNotInChannel with invite hint, got %v", err)
		}
	})
}

func TestClientPostMessageAndPostWebhookAndModals(t *testing.T) {
	var gotPostBody map[string]any
	var gotWebhookBody map[string]any
	var gotOpenBody map[string]any
	var gotUpdateBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/chat.postMessage":
			_ = json.NewDecoder(r.Body).Decode(&gotPostBody)
			if gotPostBody["channel"] == "C_ERR" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok":    false,
					"error": "invalid_blocks",
					"response_metadata": map[string]any{
						"messages": []string{"[ERROR] block 0 failed"},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":      true,
				"channel": gotPostBody["channel"],
				"ts":      "1700000123.456789",
			})

		case "/webhook/ok":
			_ = json.NewDecoder(r.Body).Decode(&gotWebhookBody)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))

		case "/webhook/fail":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte("invalid_blocks"))

		case "/views.open":
			_ = json.NewDecoder(r.Body).Decode(&gotOpenBody)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":   true,
				"view": map[string]any{"id": "V123", "hash": "H1"},
			})

		case "/views.update":
			_ = json.NewDecoder(r.Body).Decode(&gotUpdateBody)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":   true,
				"view": map[string]any{"id": "V123", "hash": "H2"},
			})
		}
	}))
	defer srv.Close()

	payload, _, err := BuildTextMessage(nil, "Hello BBS", MessageOptions{
		Username:  "SYSOP // NODE 01",
		IconEmoji: ":floppy_disk:",
	})
	if err != nil {
		t.Fatalf("BuildTextMessage error: %v", err)
	}

	c := &Client{
		Token:      "xoxb-secret",
		WebhookURL: srv.URL + "/webhook/ok",
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	}

	res, err := c.PostMessage(context.Background(), "C_BBS", payload)
	if err != nil {
		t.Fatalf("PostMessage error: %v", err)
	}
	if res.Channel != "C_BBS" || res.TS != "1700000123.456789" {
		t.Errorf("unexpected PostResult: %+v", res)
	}
	if payload.Channel != "" {
		t.Errorf("PostMessage should not mutate caller's payload.Channel")
	}
	if gotPostBody["username"] != "SYSOP // NODE 01" || gotPostBody["icon_emoji"] != ":floppy_disk:" {
		t.Errorf("persona fields missing in chat.postMessage body: %v", gotPostBody)
	}

	// APIError with response_metadata.messages.
	_, err = c.PostMessage(context.Background(), "C_ERR", payload)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "invalid_blocks" || len(apiErr.ResponseMessages) != 1 {
		t.Fatalf("expected structured APIError with response_metadata, got %v", err)
	}

	// Webhook success.
	if err := c.PostWebhook(context.Background(), payload); err != nil {
		t.Fatalf("PostWebhook error: %v", err)
	}
	if gotWebhookBody["text"] != payload.Text {
		t.Errorf("webhook payload mismatch: %v", gotWebhookBody)
	}

	// Webhook HTTP 400 failure.
	badClient := &Client{WebhookURL: srv.URL + "/webhook/fail", HTTPClient: srv.Client()}
	err = badClient.PostWebhook(context.Background(), payload)
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest || apiErr.Code != "invalid_blocks" {
		t.Fatalf("expected webhook APIError 400 invalid_blocks, got %v", err)
	}

	// Modal open & update.
	view, err := BuildModalView(MenuOptions{
		Mode:     MenuModeFullScreen,
		Title:    "BBS MENU",
		ImageURL: "https://example.com/menu.png",
		Items:    []MenuItem{{Key: "M", Label: "Messages"}},
	})
	if err != nil {
		t.Fatalf("BuildModalView error: %v", err)
	}
	vr, err := c.OpenModal(context.Background(), "TRIG_1", view)
	if err != nil || vr.ViewID != "V123" || gotOpenBody["trigger_id"] != "TRIG_1" {
		t.Fatalf("OpenModal failed: vr=%+v err=%v body=%v", vr, err, gotOpenBody)
	}
	vr2, err := c.UpdateModal(context.Background(), vr.ViewID, vr.Hash, view)
	if err != nil || vr2.Hash != "H2" || gotUpdateBody["view_id"] != "V123" {
		t.Fatalf("UpdateModal failed: vr=%+v err=%v body=%v", vr2, err, gotUpdateBody)
	}
}

func TestClientRetryAfter429AndContextCancel(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "ratelimited"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "channel": "C1", "ts": "123.456"})
	}))
	defer srv.Close()

	c := &Client{Token: "xoxb-1", BaseURL: srv.URL, HTTPClient: srv.Client(), MaxRetries: 2}
	payload, _, _ := BuildTextMessage(nil, "Rate limit test", MessageOptions{})
	res, err := c.PostMessage(context.Background(), "C1", payload)
	if err != nil || res.TS != "123.456" || atomic.LoadInt32(&attempts) != 2 {
		t.Fatalf("expected 429 retry recovery on attempt 2: res=%+v err=%v attempts=%d", res, err, attempts)
	}

	// Context cancellation during long Retry-After returns promptly.
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "ratelimited"})
	}))
	defer slowSrv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	cSlow := &Client{Token: "xoxb-1", BaseURL: slowSrv.URL, HTTPClient: slowSrv.Client(), MaxRetries: 2}
	_, err = cSlow.PostMessage(ctx, "C1", payload)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded on long Retry-After, got %v", err)
	}

	// Disabled retries surfaces ErrRateLimited immediately.
	cNoRetry := &Client{Token: "xoxb-1", BaseURL: slowSrv.URL, HTTPClient: slowSrv.Client(), MaxRetries: -1}
	_, err = cNoRetry.PostMessage(context.Background(), "C1", payload)
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited when retries disabled, got %v", err)
	}
}

func TestBuildDryRunPlanAllModes(t *testing.T) {
	// 1. Upload + Companion snippet + Blocks (verifying initial_comment omitted).
	mediaBlocks, _ := BuildMediaBlocks(makeTestCanvas(80, 25, ansi.VGA(ansi.VGABrightGreen), ansi.VGA(ansi.VGABlack), &sauce.Record{
		Title: "DRYRUN.ANS",
	}), MessageOptions{MediaFormat: "PNG"})

	uploadPlan := BuildDryRunPlan(DryRunOptions{
		ChannelID: "C_DRY",
		Upload: &UploadRequest{
			Filename:       "dryrun.png",
			Title:          "DRYRUN.ANS",
			Data:           []byte{0x89, 'P', 'N', 'G'},
			Blocks:         mediaBlocks,
			InitialComment: "should be dropped",
			AutoJoin:       true,
			CompanionText:  "raw ascii companion",
		},
	})
	if uploadPlan.Mode != "upload_and_share" || len(uploadPlan.Steps) != 5 {
		t.Fatalf("expected 5-step upload+companion dry-run plan, got mode=%q steps=%d", uploadPlan.Mode, len(uploadPlan.Steps))
	}
	rawJSON, err := uploadPlan.JSON()
	if err != nil {
		t.Fatalf("uploadPlan.JSON() error: %v", err)
	}
	jsonStr := string(rawJSON)
	step5JSON, err := json.Marshal(uploadPlan.Steps[4].JSONPayload)
	if err != nil {
		t.Fatalf("marshal step 5 payload: %v", err)
	}
	if strings.Contains(string(step5JSON), "initial_comment") {
		t.Errorf("step 5 JSON payload must NOT include initial_comment when blocks are present:\n%s", step5JSON)
	}
	if !strings.Contains(jsonStr, "<SLACK_TOKEN>") || !strings.Contains(jsonStr, "snippet_type") {
		t.Errorf("dry-run JSON missing expected token placeholder or companion snippet_type:\n%s", jsonStr)
	}
	if len(uploadPlan.Warnings) == 0 {
		t.Errorf("expected warning when initial_comment was omitted")
	}

	// 2. chat.postMessage via Client.BuildDryRunPlan.
	msgPayload, _, _ := BuildTextMessage(nil, "Dry run text", MessageOptions{})
	c := &Client{Token: "xoxb-never-leak-this-secret"}
	postPlan := c.BuildDryRunPlan(DryRunOptions{ChannelID: "C_POST", Payload: msgPayload})
	postJSON, _ := postPlan.JSON()
	if postPlan.Mode != "chat.postMessage" || strings.Contains(string(postJSON), "xoxb-never-leak-this-secret") {
		t.Fatalf("post dry-run plan leaked token or wrong mode: mode=%q json=%s", postPlan.Mode, postJSON)
	}

	// 3. Incoming Webhook dry-run.
	whClient := &Client{WebhookURL: "https://hooks.slack.com/services/T00/B00/XXX"}
	whPlan := whClient.BuildDryRunPlan(DryRunOptions{Payload: msgPayload})
	if whPlan.Mode != "webhook" || len(whPlan.Steps) != 1 || whPlan.Steps[0].URL != whClient.WebhookURL {
		t.Fatalf("unexpected webhook dry-run plan: %+v", whPlan)
	}

	// 4. Modal views.open dry-run.
	view, _ := BuildModalView(MenuOptions{
		Mode:     MenuModeFullScreen,
		Title:    "MODAL",
		ImageURL: "https://example.com/m.png",
	})
	modalPlan := BuildDryRunPlan(DryRunOptions{TriggerID: "TRIG_DRY", Modal: view})
	if modalPlan.Mode != "views.open" || len(modalPlan.Steps) != 1 || !strings.HasSuffix(modalPlan.Steps[0].URL, "/views.open") {
		t.Fatalf("unexpected modal dry-run plan: %+v", modalPlan)
	}

	var nilPlan *DryRunPlan
	if b, err := nilPlan.JSON(); err != nil || string(b) != "null" {
		t.Errorf("nil DryRunPlan.JSON() = %q, %v; want null, nil", string(b), err)
	}
}

func TestClientValidationAndErrorEdgeCases(t *testing.T) {
	ctx := context.Background()
	validPayload, _, _ := BuildTextMessage(nil, "hi", MessageOptions{})
	validView, _ := BuildModalView(MenuOptions{Mode: MenuModeFullScreen, ImageURL: "https://example.com/x.png"})

	// Missing credentials and required args.
	emptyClient := &Client{}
	if _, err := emptyClient.PostMessage(ctx, "C1", validPayload); !errors.Is(err, ErrMissingToken) {
		t.Errorf("expected ErrMissingToken, got %v", err)
	}
	if err := emptyClient.PostWebhook(ctx, validPayload); !errors.Is(err, ErrMissingWebhook) {
		t.Errorf("expected ErrMissingWebhook, got %v", err)
	}
	if _, err := emptyClient.UploadAndShare(ctx, UploadRequest{Filename: "a.png", Data: []byte{1}}); !errors.Is(err, ErrMissingToken) {
		t.Errorf("expected ErrMissingToken, got %v", err)
	}
	if err := emptyClient.JoinConversation(ctx, "C1"); !errors.Is(err, ErrMissingToken) {
		t.Errorf("expected ErrMissingToken, got %v", err)
	}
	if _, err := emptyClient.OpenModal(ctx, "T1", validView); !errors.Is(err, ErrMissingToken) {
		t.Errorf("expected ErrMissingToken, got %v", err)
	}
	if _, err := emptyClient.UpdateModal(ctx, "V1", "H1", validView); !errors.Is(err, ErrMissingToken) {
		t.Errorf("expected ErrMissingToken, got %v", err)
	}

	tokClient := &Client{Token: "xoxb-1", WebhookURL: "http://127.0.0.1:0"}
	if _, err := tokClient.PostMessage(ctx, "", validPayload); !errors.Is(err, ErrMissingChannel) {
		t.Errorf("expected ErrMissingChannel, got %v", err)
	}
	if _, err := tokClient.PostMessage(ctx, "C1", nil); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected ErrInvalidPayload for nil payload, got %v", err)
	}
	if err := tokClient.PostWebhook(ctx, nil); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected ErrInvalidPayload for nil webhook payload, got %v", err)
	}
	if err := tokClient.JoinConversation(ctx, ""); !errors.Is(err, ErrMissingChannel) {
		t.Errorf("expected ErrMissingChannel on JoinConversation, got %v", err)
	}
	if _, err := tokClient.OpenModal(ctx, "", validView); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected ErrInvalidPayload for missing trigger_id, got %v", err)
	}
	if _, err := tokClient.UpdateModal(ctx, "", "", validView); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected ErrInvalidPayload for missing view_id, got %v", err)
	}
	if _, err := tokClient.UploadAndShare(ctx, UploadRequest{Data: []byte{1}}); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected ErrInvalidPayload for empty filename, got %v", err)
	}
	if _, err := tokClient.UploadAndShare(ctx, UploadRequest{Filename: "a.png"}); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected ErrInvalidPayload for empty data, got %v", err)
	}
	if _, err := tokClient.UploadAndShare(ctx, UploadRequest{
		Filename:    "big.txt",
		SnippetType: "text",
		Data:        bytes.Repeat([]byte("a"), MaxSnippetBytes+1),
	}); !errors.Is(err, ErrSnippetTooLarge) {
		t.Errorf("expected ErrSnippetTooLarge for primary snippet > 1 MiB, got %v", err)
	}

	// Binary upload HTTP 500 error & webhook JSON error body.
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/files.getUploadURLExternal":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "upload_url": srv.URL + "/failbin", "file_id": "F1"})
		case "/failbin":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("upload failed"))
		case "/wh-json-err":
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "channel_is_archived"})
		case "/wh-json-ok":
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		}
	}))
	defer srv.Close()

	c := &Client{Token: "xoxb-1", BaseURL: srv.URL, HTTPClient: srv.Client()}
	_, err := c.UploadAndShare(ctx, UploadRequest{
		ChannelID: "C1",
		Filename:  "test.gif",
		Data:      []byte("GIF89a"),
	})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 APIError from binary upload, got %v", err)
	}
	if apiErr.Error() == "" {
		t.Errorf("APIError.Error() should not be empty")
	}

	c.WebhookURL = srv.URL + "/wh-json-err"
	if err := c.PostWebhook(ctx, validPayload); !errors.As(err, &apiErr) || apiErr.Code != "channel_is_archived" {
		t.Fatalf("expected channel_is_archived APIError, got %v", err)
	}
	c.WebhookURL = srv.URL + "/wh-json-ok"
	if err := c.PostWebhook(ctx, validPayload); err != nil {
		t.Fatalf("expected ok JSON webhook response to succeed, got %v", err)
	}

	// Verify Retry-After parser handles HTTP-date, empty, and negative values.
	if d := parseRetryAfter(""); d != time.Second {
		t.Errorf("parseRetryAfter('') = %v, want 1s", d)
	}
	if d := parseRetryAfter("0"); d != 0 {
		t.Errorf("parseRetryAfter('0') = %v, want 0", d)
	}
	pastDate := time.Now().Add(-time.Minute).UTC().Format(http.TimeFormat)
	if d := parseRetryAfter(pastDate); d != 0 {
		t.Errorf("parseRetryAfter(pastDate) = %v, want 0", d)
	}
	if ct := detectUploadContentType("file.gif", nil); ct != "image/gif" {
		t.Errorf("detectUploadContentType(file.gif) = %q, want image/gif", ct)
	}
	if ct := detectUploadContentType("file.bin", []byte{0x00, 0x01, 0x02}); ct != "application/octet-stream" {
		t.Errorf("detectUploadContentType(file.bin) = %q, want application/octet-stream", ct)
	}
}
