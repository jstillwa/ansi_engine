package slack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

const (
	defaultHTTPTimeout = 30 * time.Second
	defaultMaxRetries  = 2
	maxResponseBytes   = 4 * 1024 * 1024 // 4 MiB safeguard for Slack API JSON responses
)

var defaultHTTPClient = &http.Client{Timeout: defaultHTTPTimeout}

// Client sends Block Kit messages, Incoming Webhook payloads, interactive
// modals, and 3-step external file uploads to Slack.
type Client struct {
	Token      string
	WebhookURL string
	BaseURL    string       // Defaults to DefaultBaseURL ("https://slack.com/api")
	HTTPClient *http.Client // Defaults to a 30s timeout client
	MaxRetries int          // Retries on HTTP 429; 0 defaults to 2, negative disables retries
}

// APIError describes a structured failure returned by Slack's Web API or webhook.
type APIError struct {
	Method           string
	Code             string
	StatusCode       int
	Message          string
	ResponseMessages []string
}

func (e *APIError) Error() string {
	var parts []string
	if e.Method != "" {
		parts = append(parts, "slack "+e.Method)
	} else {
		parts = append(parts, "slack api")
	}
	if e.Code != "" {
		parts = append(parts, e.Code)
	}
	if e.StatusCode != 0 && (e.StatusCode < 200 || e.StatusCode >= 300) {
		parts = append(parts, fmt.Sprintf("HTTP %d", e.StatusCode))
	}
	if e.Message != "" {
		parts = append(parts, e.Message)
	}
	if len(e.ResponseMessages) > 0 {
		parts = append(parts, strings.Join(e.ResponseMessages, "; "))
	}
	return strings.Join(parts, ": ")
}

// Unwrap maps known Slack API error codes to sentinel errors for errors.Is.
func (e *APIError) Unwrap() error {
	if e.Code == "not_in_channel" {
		return ErrNotInChannel
	}
	if e.StatusCode == http.StatusTooManyRequests || e.Code == "ratelimited" {
		return ErrRateLimited
	}
	return nil
}

// UploadRequest configures the modern 3-step Slack file upload flow
// (files.getUploadURLExternal -> binary POST -> files.completeUploadExternal).
type UploadRequest struct {
	ChannelID      string
	ThreadTS       string
	Filename       string
	Title          string
	AltText        string
	Data           []byte
	ContentType    string // Optional; auto-detected from filename/content or application/octet-stream
	SnippetType    string // Optional for primary file (e.g. "text", <= 1 MiB)
	Blocks         []Block
	InitialComment string // ONLY sent when len(Blocks) == 0 (Slack ignores blocks if initial_comment is set)
	AutoJoin       bool   // On not_in_channel, call conversations.join (channels:join) and retry step 3

	// Optional companion raw text snippet (snippet_type=text, <= 1 MiB) uploaded
	// and finalized atomically alongside the primary PNG/GIF media file.
	CompanionText     string
	CompanionFilename string // Defaults to <base>.txt
	CompanionTitle    string // Defaults to "<Title> (Raw Text)" or CompanionFilename
}

// UploadedFile summarizes a file finalized by files.completeUploadExternal.
type UploadedFile struct {
	ID        string `json:"id"`
	Title     string `json:"title,omitempty"`
	Name      string `json:"name,omitempty"`
	Permalink string `json:"permalink,omitempty"`
}

// UploadResult reports the finalized file ID(s) and operational metadata from UploadAndShare.
type UploadResult struct {
	FileID          string         `json:"file_id"`
	CompanionFileID string         `json:"companion_file_id,omitempty"`
	Files           []UploadedFile `json:"files,omitempty"`
	JoinedChannel   bool           `json:"joined_channel,omitempty"`
	Warnings        []string       `json:"warnings,omitempty"`
}

// PostResult reports the channel and message timestamp returned by chat.postMessage.
type PostResult struct {
	Channel string `json:"channel"`
	TS      string `json:"ts"`
	Warning string `json:"warning,omitempty"`
}

// ViewResult reports the view ID and hash returned by views.open or views.update.
type ViewResult struct {
	ViewID string `json:"view_id"`
	Hash   string `json:"hash,omitempty"`
}

func (c *Client) baseURL() string {
	base := strings.TrimSpace(c.BaseURL)
	if base == "" {
		base = DefaultBaseURL
	}
	return strings.TrimRight(base, "/")
}

func (c *Client) httpClient() *http.Client {
	if c != nil && c.HTTPClient != nil {
		return c.HTTPClient
	}
	return defaultHTTPClient
}

func (c *Client) maxRetries() int {
	if c == nil || c.MaxRetries == 0 {
		return defaultMaxRetries
	}
	if c.MaxRetries < 0 {
		return 0
	}
	return c.MaxRetries
}

type slackBaseResp struct {
	OK               bool   `json:"ok"`
	Error            string `json:"error"`
	Warning          string `json:"warning"`
	ResponseMetadata struct {
		Messages []string `json:"messages"`
	} `json:"response_metadata"`
}

type getUploadURLResp struct {
	slackBaseResp
	UploadURL string `json:"upload_url"`
	FileID    string `json:"file_id"`
}

type completeUploadFile struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
}

type completeUploadPayload struct {
	Files          []completeUploadFile `json:"files"`
	ChannelID      string               `json:"channel_id,omitempty"`
	ThreadTS       string               `json:"thread_ts,omitempty"`
	Blocks         []Block              `json:"blocks,omitempty"`
	InitialComment string               `json:"initial_comment,omitempty"`
}

type completeUploadResp struct {
	slackBaseResp
	Files []UploadedFile `json:"files"`
}

type postMessageResp struct {
	slackBaseResp
	Channel string `json:"channel"`
	TS      string `json:"ts"`
}

type viewResp struct {
	slackBaseResp
	View struct {
		ID   string `json:"id"`
		Hash string `json:"hash"`
	} `json:"view"`
}

// UploadAndShare implements Slack's modern 3-step external file upload flow:
//  1. POST /files.getUploadURLExternal (application/x-www-form-urlencoded)
//  2. Binary POST to returned upload_url
//  3. POST /files.completeUploadExternal (JSON, strictly omitting initial_comment
//     whenever blocks is non-empty)
//
// When req.CompanionText is non-empty, a companion raw text snippet
// (snippet_type=text, <= 1 MiB) is uploaded and shared atomically alongside the
// primary file in the same files.completeUploadExternal call.
func (c *Client) UploadAndShare(ctx context.Context, req UploadRequest) (*UploadResult, error) {
	if c == nil || strings.TrimSpace(c.Token) == "" {
		return nil, ErrMissingToken
	}
	if strings.TrimSpace(req.Filename) == "" {
		return nil, fmt.Errorf("%w: upload filename is required", ErrInvalidPayload)
	}
	if len(req.Data) == 0 {
		return nil, fmt.Errorf("%w: upload data is empty", ErrInvalidPayload)
	}
	if req.SnippetType != "" && len(req.Data) > MaxSnippetBytes {
		return nil, fmt.Errorf("%w: primary snippet is %d bytes (max %d)", ErrSnippetTooLarge, len(req.Data), MaxSnippetBytes)
	}
	if len(req.CompanionText) > MaxSnippetBytes {
		return nil, fmt.Errorf("%w: companion text snippet is %d bytes (max %d)", ErrSnippetTooLarge, len(req.CompanionText), MaxSnippetBytes)
	}
	if len(req.Blocks) > 0 {
		if err := ValidateBlocks(req.Blocks, MaxBlocksPerMessage); err != nil {
			return nil, err
		}
	}

	var warnings []string

	// Step 1 & 2 for primary media file.
	primaryTitle := strings.TrimSpace(req.Title)
	if primaryTitle == "" {
		primaryTitle = req.Filename
	}
	primaryContentType := strings.TrimSpace(req.ContentType)
	if primaryContentType == "" {
		primaryContentType = detectUploadContentType(req.Filename, req.Data)
	}
	primaryID, err := c.uploadExternalBinary(ctx, externalFileSpec{
		filename:    req.Filename,
		data:        req.Data,
		contentType: primaryContentType,
		altText:     req.AltText,
		snippetType: req.SnippetType,
	})
	if err != nil {
		return nil, err
	}

	files := []completeUploadFile{
		{ID: primaryID, Title: primaryTitle},
	}

	// Optional companion raw text snippet (snippet_type=text, <= 1 MiB).
	var companionID string
	if req.CompanionText != "" {
		compName, compTitle := resolveCompanionMeta(req)
		compData := []byte(req.CompanionText)
		companionID, err = c.uploadExternalBinary(ctx, externalFileSpec{
			filename:    compName,
			data:        compData,
			contentType: "text/plain; charset=utf-8",
			snippetType: "text",
		})
		if err != nil {
			return nil, fmt.Errorf("companion snippet upload: %w", err)
		}
		files = append(files, completeUploadFile{
			ID:    companionID,
			Title: compTitle,
		})
	}

	// Step 3: Finalize and share atomically via files.completeUploadExternal.
	completePayload, completeWarnings := buildCompleteUploadPayload(files, req)
	warnings = append(warnings, completeWarnings...)

	joined := false
	resp, err := c.completeUploadExternal(ctx, completePayload)
	if err != nil {
		if errors.Is(err, ErrNotInChannel) {
			if req.AutoJoin && strings.TrimSpace(req.ChannelID) != "" {
				if joinErr := c.JoinConversation(ctx, req.ChannelID); joinErr != nil {
					return nil, fmt.Errorf(
						"slack files.completeUploadExternal returned not_in_channel for %q and auto-join via conversations.join failed (%v): invite the bot to the channel (/invite @bot) or ensure the channels:join scope is granted for public channels: %w",
						req.ChannelID, joinErr, ErrNotInChannel,
					)
				}
				joined = true
				resp, err = c.completeUploadExternal(ctx, completePayload)
				if err != nil {
					return nil, err
				}
			} else {
				return nil, fmt.Errorf(
					"slack files.completeUploadExternal: %w for channel %q: invite the bot to the channel (/invite @bot) or set AutoJoin=true with the channels:join scope",
					ErrNotInChannel, req.ChannelID,
				)
			}
		} else {
			return nil, err
		}
	}

	return &UploadResult{
		FileID:          primaryID,
		CompanionFileID: companionID,
		Files:           resp.Files,
		JoinedChannel:   joined,
		Warnings:        warnings,
	}, nil
}

type externalFileSpec struct {
	filename    string
	data        []byte
	contentType string
	altText     string
	snippetType string
}

func (c *Client) uploadExternalBinary(ctx context.Context, spec externalFileSpec) (string, error) {
	// Step 1: POST /files.getUploadURLExternal (application/x-www-form-urlencoded).
	form := url.Values{}
	form.Set("filename", spec.filename)
	form.Set("length", strconv.Itoa(len(spec.data)))
	if spec.altText != "" {
		alt, _ := truncateSlackChars(spec.altText, MaxAltTxtUploadChars, true)
		form.Set("alt_txt", alt)
	}
	if spec.snippetType != "" {
		form.Set("snippet_type", spec.snippetType)
	}

	step1URL := c.baseURL() + "/files.getUploadURLExternal"
	var step1Resp getUploadURLResp
	if err := c.doSlackAPI(ctx, "files.getUploadURLExternal", step1URL, "application/x-www-form-urlencoded", []byte(form.Encode()), &step1Resp); err != nil {
		return "", err
	}
	if step1Resp.UploadURL == "" || step1Resp.FileID == "" {
		return "", fmt.Errorf("slack files.getUploadURLExternal: missing upload_url or file_id in response")
	}

	// Step 2: Binary POST to returned presigned upload_url (no Authorization header).
	contentType := spec.contentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	status, body, err := c.doHTTPWithRetry(ctx, func() (*http.Request, error) {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, step1Resp.UploadURL, bytes.NewReader(spec.data))
		if err != nil {
			return nil, err
		}
		r.Header.Set("Content-Type", contentType)
		r.ContentLength = int64(len(spec.data))
		return r, nil
	})
	if err != nil {
		return "", fmt.Errorf("slack binary upload to %s: %w", step1Resp.UploadURL, err)
	}
	if status < 200 || status >= 300 {
		return "", &APIError{
			Method:     "files.uploadExternalBinary",
			StatusCode: status,
			Message:    strings.TrimSpace(string(body)),
		}
	}

	return step1Resp.FileID, nil
}

func (c *Client) completeUploadExternal(ctx context.Context, payload completeUploadPayload) (*completeUploadResp, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal files.completeUploadExternal payload: %w", err)
	}
	endpoint := c.baseURL() + "/files.completeUploadExternal"
	var resp completeUploadResp
	if err := c.doSlackAPI(ctx, "files.completeUploadExternal", endpoint, "application/json; charset=utf-8", body, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func buildCompleteUploadPayload(files []completeUploadFile, req UploadRequest) (completeUploadPayload, []string) {
	var warnings []string
	payload := completeUploadPayload{
		Files:     files,
		ChannelID: strings.TrimSpace(req.ChannelID),
		ThreadTS:  strings.TrimSpace(req.ThreadTS),
	}
	// CRITICAL Slack invariant: if initial_comment is present, Slack silently
	// ignores blocks. Never send initial_comment whenever blocks is non-empty.
	if len(req.Blocks) > 0 {
		payload.Blocks = req.Blocks
		if strings.TrimSpace(req.InitialComment) != "" {
			warnings = append(warnings, "initial_comment omitted because Slack ignores blocks when initial_comment is set")
		}
	} else if comment := strings.TrimSpace(req.InitialComment); comment != "" {
		payload.InitialComment = comment
	}
	return payload, warnings
}

func resolveCompanionMeta(req UploadRequest) (filename, title string) {
	filename = strings.TrimSpace(req.CompanionFilename)
	if filename == "" {
		ext := path.Ext(req.Filename)
		base := strings.TrimSuffix(req.Filename, ext)
		if base == "" {
			base = "artwork"
		}
		if strings.EqualFold(ext, ".txt") {
			filename = base + "_raw.txt"
		} else {
			filename = base + ".txt"
		}
	}
	title = strings.TrimSpace(req.CompanionTitle)
	if title == "" {
		if t := strings.TrimSpace(req.Title); t != "" {
			title = t + " (Raw Text)"
		} else {
			title = filename
		}
	}
	return filename, title
}

func detectUploadContentType(filename string, data []byte) string {
	switch strings.ToLower(path.Ext(filename)) {
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".txt", ".nfo", ".asc", ".ascii", ".diz":
		return "text/plain; charset=utf-8"
	}
	if len(data) > 0 {
		detected := http.DetectContentType(data)
		if strings.HasPrefix(detected, "image/") {
			return detected
		}
	}
	return "application/octet-stream"
}

// JoinConversation joins a public channel via POST /conversations.join
// (requires the channels:join bot scope).
func (c *Client) JoinConversation(ctx context.Context, channelID string) error {
	if c == nil || strings.TrimSpace(c.Token) == "" {
		return ErrMissingToken
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return ErrMissingChannel
	}
	body, err := json.Marshal(struct {
		Channel string `json:"channel"`
	}{Channel: channelID})
	if err != nil {
		return err
	}
	endpoint := c.baseURL() + "/conversations.join"
	var resp slackBaseResp
	return c.doSlackAPI(ctx, "conversations.join", endpoint, "application/json; charset=utf-8", body, &resp)
}

// PostMessage delivers a MessagePayload via POST /chat.postMessage, supporting
// optional persona customization (username, icon_emoji, icon_url) and threads.
func (c *Client) PostMessage(ctx context.Context, channelID string, payload *MessagePayload) (*PostResult, error) {
	if c == nil || strings.TrimSpace(c.Token) == "" {
		return nil, ErrMissingToken
	}
	if payload == nil {
		return nil, fmt.Errorf("%w: payload is nil", ErrInvalidPayload)
	}

	// Copy top-level struct so caller's payload is never mutated.
	reqPayload := *payload
	if ch := strings.TrimSpace(channelID); ch != "" {
		reqPayload.Channel = ch
	}
	if strings.TrimSpace(reqPayload.Channel) == "" {
		return nil, ErrMissingChannel
	}
	if err := ValidateMessagePayload(&reqPayload); err != nil {
		return nil, err
	}

	body, err := json.Marshal(&reqPayload)
	if err != nil {
		return nil, fmt.Errorf("marshal chat.postMessage payload: %w", err)
	}
	endpoint := c.baseURL() + "/chat.postMessage"
	var resp postMessageResp
	if err := c.doSlackAPI(ctx, "chat.postMessage", endpoint, "application/json; charset=utf-8", body, &resp); err != nil {
		return nil, err
	}
	return &PostResult{
		Channel: resp.Channel,
		TS:      resp.TS,
		Warning: resp.Warning,
	}, nil
}

// PostWebhook sends a MessagePayload JSON body directly to c.WebhookURL.
func (c *Client) PostWebhook(ctx context.Context, payload *MessagePayload) error {
	if c == nil || strings.TrimSpace(c.WebhookURL) == "" {
		return ErrMissingWebhook
	}
	if payload == nil {
		return fmt.Errorf("%w: payload is nil", ErrInvalidPayload)
	}
	if err := ValidateMessagePayload(payload); err != nil {
		return err
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal webhook payload: %w", err)
	}

	status, respBody, err := c.doHTTPWithRetry(ctx, func() (*http.Request, error) {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.WebhookURL, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		r.Header.Set("Content-Type", "application/json; charset=utf-8")
		return r, nil
	})
	if err != nil {
		return fmt.Errorf("slack webhook post: %w", err)
	}

	trimmed := strings.TrimSpace(string(respBody))
	if status < 200 || status >= 300 {
		return &APIError{
			Method:     "webhook",
			Code:       trimmed,
			StatusCode: status,
		}
	}
	if trimmed != "" && trimmed != "ok" {
		// Accept JSON {"ok": true} from custom mocks, reject explicit error payloads.
		var js slackBaseResp
		if json.Unmarshal(respBody, &js) == nil {
			if js.OK {
				return nil
			}
			return &APIError{
				Method:           "webhook",
				Code:             js.Error,
				StatusCode:       status,
				ResponseMessages: js.ResponseMetadata.Messages,
			}
		}
		return &APIError{
			Method:     "webhook",
			Code:       trimmed,
			StatusCode: status,
		}
	}
	return nil
}

// OpenModal opens a ModalView via POST /views.open using an interactive trigger_id.
func (c *Client) OpenModal(ctx context.Context, triggerID string, view *ModalView) (*ViewResult, error) {
	if c == nil || strings.TrimSpace(c.Token) == "" {
		return nil, ErrMissingToken
	}
	if strings.TrimSpace(triggerID) == "" {
		return nil, fmt.Errorf("%w: trigger_id is required", ErrInvalidPayload)
	}
	if err := ValidateModalView(view); err != nil {
		return nil, err
	}
	body, err := json.Marshal(struct {
		TriggerID string     `json:"trigger_id"`
		View      *ModalView `json:"view"`
	}{
		TriggerID: triggerID,
		View:      view,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal views.open payload: %w", err)
	}
	endpoint := c.baseURL() + "/views.open"
	var resp viewResp
	if err := c.doSlackAPI(ctx, "views.open", endpoint, "application/json; charset=utf-8", body, &resp); err != nil {
		return nil, err
	}
	return &ViewResult{
		ViewID: resp.View.ID,
		Hash:   resp.View.Hash,
	}, nil
}

// UpdateModal replaces an open ModalView in-place via POST /views.update.
func (c *Client) UpdateModal(ctx context.Context, viewID, hash string, view *ModalView) (*ViewResult, error) {
	if c == nil || strings.TrimSpace(c.Token) == "" {
		return nil, ErrMissingToken
	}
	if strings.TrimSpace(viewID) == "" {
		return nil, fmt.Errorf("%w: view_id is required", ErrInvalidPayload)
	}
	if err := ValidateModalView(view); err != nil {
		return nil, err
	}
	body, err := json.Marshal(struct {
		ViewID string     `json:"view_id"`
		Hash   string     `json:"hash,omitempty"`
		View   *ModalView `json:"view"`
	}{
		ViewID: viewID,
		Hash:   hash,
		View:   view,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal views.update payload: %w", err)
	}
	endpoint := c.baseURL() + "/views.update"
	var resp viewResp
	if err := c.doSlackAPI(ctx, "views.update", endpoint, "application/json; charset=utf-8", body, &resp); err != nil {
		return nil, err
	}
	return &ViewResult{
		ViewID: resp.View.ID,
		Hash:   resp.View.Hash,
	}, nil
}

type slackRespEnvelope interface {
	baseResp() slackBaseResp
}

func (r *slackBaseResp) baseResp() slackBaseResp { return *r }

func (c *Client) doSlackAPI(ctx context.Context, method, endpoint, contentType string, body []byte, out slackRespEnvelope) error {
	status, respBody, err := c.doHTTPWithRetry(ctx, func() (*http.Request, error) {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		r.Header.Set("Authorization", "Bearer "+c.Token)
		r.Header.Set("Content-Type", contentType)
		return r, nil
	})
	if err != nil {
		return fmt.Errorf("slack %s: %w", method, err)
	}

	if err := json.Unmarshal(respBody, out); err != nil {
		if status < 200 || status >= 300 {
			return &APIError{
				Method:     method,
				StatusCode: status,
				Message:    strings.TrimSpace(string(respBody)),
			}
		}
		return fmt.Errorf("slack %s: decode JSON response: %w", method, err)
	}

	base := out.baseResp()
	if !base.OK || status < 200 || status >= 300 {
		code := base.Error
		if code == "" && status == http.StatusTooManyRequests {
			code = "ratelimited"
		}
		return &APIError{
			Method:           method,
			Code:             code,
			StatusCode:       status,
			ResponseMessages: base.ResponseMetadata.Messages,
		}
	}
	return nil
}

func (c *Client) doHTTPWithRetry(ctx context.Context, makeReq func() (*http.Request, error)) (int, []byte, error) {
	retries := c.maxRetries()
	httpClient := c.httpClient()

	for attempt := 0; ; attempt++ {
		req, err := makeReq()
		if err != nil {
			return 0, nil, err
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			return 0, nil, err
		}
		respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
		resp.Body.Close()
		if readErr != nil {
			return resp.StatusCode, nil, readErr
		}

		if resp.StatusCode == http.StatusTooManyRequests && attempt < retries {
			wait := parseRetryAfter(resp.Header.Get("Retry-After"))
			if wait > 0 {
				timer := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					timer.Stop()
					return 0, nil, ctx.Err()
				case <-timer.C:
				}
			} else if ctx.Err() != nil {
				return 0, nil, ctx.Err()
			}
			continue
		}

		return resp.StatusCode, respBody, nil
	}
}

func parseRetryAfter(val string) time.Duration {
	val = strings.TrimSpace(val)
	if val == "" {
		return time.Second
	}
	if secs, err := strconv.Atoi(val); err == nil {
		if secs <= 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(val); err == nil {
		d := time.Until(t)
		if d < 0 {
			return 0
		}
		return d
	}
	return time.Second
}

// BuildDryRunPlan constructs an inspectable DryRunPlan describing the exact
// Slack HTTP requests and JSON payloads that would be sent, without performing
// any network calls.
func BuildDryRunPlan(opts DryRunOptions) *DryRunPlan {
	base := strings.TrimSpace(opts.BaseURL)
	if base == "" {
		base = DefaultBaseURL
	}
	base = strings.TrimRight(base, "/")

	warnings := append([]string(nil), opts.Warnings...)
	authHeaders := map[string]string{
		"Authorization": "Bearer <SLACK_TOKEN>",
	}

	plan := &DryRunPlan{
		Target: "slack",
	}

	// Case 1: 3-step external file upload (+ optional companion raw text snippet).
	if opts.Upload != nil {
		req := *opts.Upload
		if req.ChannelID == "" && opts.ChannelID != "" {
			req.ChannelID = opts.ChannelID
		}
		plan.Mode = "upload_and_share"

		primaryName := req.Filename
		if primaryName == "" {
			primaryName = "artwork.png"
		}
		primaryTitle := req.Title
		if primaryTitle == "" {
			primaryTitle = primaryName
		}
		primaryMIME := req.ContentType
		if primaryMIME == "" {
			primaryMIME = detectUploadContentType(primaryName, req.Data)
		}

		form1 := map[string]string{
			"filename": primaryName,
			"length":   strconv.Itoa(len(req.Data)),
		}
		if req.AltText != "" {
			alt, _ := truncateSlackChars(req.AltText, MaxAltTxtUploadChars, true)
			form1["alt_txt"] = alt
		}
		if req.SnippetType != "" {
			form1["snippet_type"] = req.SnippetType
		}

		stepNum := 1
		plan.Steps = append(plan.Steps,
			DryRunStep{
				Step:        stepNum,
				Description: "Request presigned upload URL for primary file",
				Method:      http.MethodPost,
				URL:         base + "/files.getUploadURLExternal",
				ContentType: "application/x-www-form-urlencoded",
				Headers:     authHeaders,
				FormParams:  form1,
			},
			DryRunStep{
				Step:        stepNum + 1,
				Description: "Upload primary binary file to presigned upload_url",
				Method:      http.MethodPost,
				URL:         "<upload_url returned by step 1>",
				ContentType: primaryMIME,
				BodyBytes:   len(req.Data),
			},
		)
		stepNum += 2

		completeFiles := []completeUploadFile{
			{ID: "<file_id returned by step 1>", Title: primaryTitle},
		}

		if req.CompanionText != "" {
			compName, compTitle := resolveCompanionMeta(req)
			compBytes := len(req.CompanionText)
			if compBytes > MaxSnippetBytes {
				warnings = append(warnings, fmt.Sprintf("companion text snippet (%d bytes) exceeds Slack's %d-byte limit", compBytes, MaxSnippetBytes))
			}
			plan.Steps = append(plan.Steps,
				DryRunStep{
					Step:        stepNum,
					Description: "Request presigned upload URL for companion raw text snippet",
					Method:      http.MethodPost,
					URL:         base + "/files.getUploadURLExternal",
					ContentType: "application/x-www-form-urlencoded",
					Headers:     authHeaders,
					FormParams: map[string]string{
						"filename":     compName,
						"length":       strconv.Itoa(compBytes),
						"snippet_type": "text",
					},
				},
				DryRunStep{
					Step:        stepNum + 1,
					Description: "Upload companion raw text snippet bytes",
					Method:      http.MethodPost,
					URL:         fmt.Sprintf("<upload_url returned by step %d>", stepNum),
					ContentType: "text/plain; charset=utf-8",
					BodyBytes:   compBytes,
				},
			)
			completeFiles = append(completeFiles, completeUploadFile{
				ID:    fmt.Sprintf("<file_id returned by step %d>", stepNum),
				Title: compTitle,
			})
			stepNum += 2
		}

		completePayload, completeWarnings := buildCompleteUploadPayload(completeFiles, req)
		warnings = append(warnings, completeWarnings...)

		desc := "Finalize upload and share atomically with Block Kit metadata"
		if req.AutoJoin {
			desc += " (auto-joins via conversations.join on not_in_channel)"
		}
		plan.Steps = append(plan.Steps, DryRunStep{
			Step:        stepNum,
			Description: desc,
			Method:      http.MethodPost,
			URL:         base + "/files.completeUploadExternal",
			ContentType: "application/json; charset=utf-8",
			Headers:     authHeaders,
			JSONPayload: completePayload,
		})
		plan.Warnings = warnings
		return plan
	}

	// Case 2: Interactive modal via views.open.
	if opts.Modal != nil {
		plan.Mode = "views.open"
		trig := strings.TrimSpace(opts.TriggerID)
		if trig == "" {
			trig = "<TRIGGER_ID>"
		}
		plan.Steps = []DryRunStep{
			{
				Step:        1,
				Description: "Open interactive BBS menu modal",
				Method:      http.MethodPost,
				URL:         base + "/views.open",
				ContentType: "application/json; charset=utf-8",
				Headers:     authHeaders,
				JSONPayload: map[string]any{
					"trigger_id": trig,
					"view":       opts.Modal,
				},
			},
		}
		plan.Warnings = warnings
		return plan
	}

	// Case 3: Incoming Webhook delivery.
	if wh := strings.TrimSpace(opts.WebhookURL); wh != "" {
		plan.Mode = "webhook"
		plan.Steps = []DryRunStep{
			{
				Step:        1,
				Description: "Post Block Kit message to Slack Incoming Webhook",
				Method:      http.MethodPost,
				URL:         wh,
				ContentType: "application/json; charset=utf-8",
				JSONPayload: opts.Payload,
			},
		}
		plan.Warnings = warnings
		return plan
	}

	// Case 4: Standard Bot Token chat.postMessage delivery.
	plan.Mode = "chat.postMessage"
	var msgCopy *MessagePayload
	if opts.Payload != nil {
		cp := *opts.Payload
		if cp.Channel == "" && opts.ChannelID != "" {
			cp.Channel = opts.ChannelID
		}
		msgCopy = &cp
	}
	plan.Steps = []DryRunStep{
		{
			Step:        1,
			Description: "Post Block Kit message via Slack chat.postMessage",
			Method:      http.MethodPost,
			URL:         base + "/chat.postMessage",
			ContentType: "application/json; charset=utf-8",
			Headers:     authHeaders,
			JSONPayload: msgCopy,
		},
	}
	plan.Warnings = warnings
	return plan
}

// BuildDryRunPlan delegates to package-level BuildDryRunPlan, defaulting
// BaseURL and WebhookURL from the Client when unset in opts.
func (c *Client) BuildDryRunPlan(opts DryRunOptions) *DryRunPlan {
	if c != nil {
		if opts.BaseURL == "" {
			opts.BaseURL = c.baseURL()
		}
		if opts.WebhookURL == "" && opts.Upload == nil && opts.Modal == nil && c.Token == "" && c.WebhookURL != "" {
			opts.WebhookURL = c.WebhookURL
		}
	}
	return BuildDryRunPlan(opts)
}
