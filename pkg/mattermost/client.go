package mattermost

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
)

const (
	defaultDryRunBaseURL    = "https://mattermost.example.com"
	defaultDryRunWebhookURL = "https://mattermost.example.com/hooks/<webhook-id>"
	maxResponseBodyBytes    = 10 << 20 // 10 MiB safety cap on API response reads
)

var defaultHTTPClient = &http.Client{
	Timeout: 30 * time.Second,
}

// Client sends files, posts, and Incoming Webhook messages to a Mattermost
// server using Go stdlib net/http. It is safe for concurrent use once
// configured.
type Client struct {
	BaseURL    string
	Token      string
	WebhookURL string
	HTTPClient *http.Client
}

func (c *Client) httpClient() *http.Client {
	if c != nil && c.HTTPClient != nil {
		return c.HTTPClient
	}
	return defaultHTTPClient
}

func (c *Client) apiEndpoint(path string) (string, error) {
	if c == nil || strings.TrimSpace(c.BaseURL) == "" {
		return "", ErrEmptyBaseURL
	}
	return strings.TrimRight(strings.TrimSpace(c.BaseURL), "/") + path, nil
}

func (c *Client) bearerToken() (string, error) {
	if c == nil || strings.TrimSpace(c.Token) == "" {
		return "", ErrEmptyToken
	}
	return strings.TrimSpace(c.Token), nil
}

// UploadFile uploads a binary asset (PNG, GIF, etc.) to Mattermost via
// POST /api/v4/files using a multipart/form-data body containing channel_id
// and files, authenticated with Authorization: Bearer <Token>.
func (c *Client) UploadFile(ctx context.Context, channelID, filename string, data []byte) (*FileInfo, error) {
	endpoint, err := c.apiEndpoint("/api/v4/files")
	if err != nil {
		return nil, err
	}
	token, err := c.bearerToken()
	if err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return nil, ErrEmptyChannelID
	}
	if len(data) == 0 {
		return nil, ErrEmptyFileData
	}
	if strings.TrimSpace(filename) == "" {
		filename = "artwork.png"
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)

	if err := mw.WriteField("channel_id", channelID); err != nil {
		return nil, fmt.Errorf("mattermost: write channel_id field: %w", err)
	}

	contentType := detectUploadContentType(filename, data)
	partHeader := make(textproto.MIMEHeader)
	partHeader.Set("Content-Disposition", fmt.Sprintf(`form-data; name="files"; filename="%s"`, escapeMultipartQuotes(filename)))
	partHeader.Set("Content-Type", contentType)

	part, err := mw.CreatePart(partHeader)
	if err != nil {
		return nil, fmt.Errorf("mattermost: create multipart file part: %w", err)
	}
	if _, err := part.Write(data); err != nil {
		return nil, fmt.Errorf("mattermost: write multipart file bytes: %w", err)
	}
	if err := mw.Close(); err != nil {
		return nil, fmt.Errorf("mattermost: finalize multipart body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return nil, fmt.Errorf("mattermost: build upload request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("mattermost: upload file request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("mattermost: read upload response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, parseAPIError(resp.StatusCode, respBody)
	}

	var parsed FileUploadResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("mattermost: decode upload response: %w", err)
	}
	if len(parsed.FileInfos) == 0 || parsed.FileInfos[0].ID == "" {
		return nil, fmt.Errorf("mattermost: upload response contained no file_infos")
	}
	fi := parsed.FileInfos[0]
	return &fi, nil
}

// CreatePost creates a Mattermost post via POST /api/v4/posts after enforcing
// Mattermost's 16,383-rune post.message limit and 760,000-rune post.props
// limit client-side.
func (c *Client) CreatePost(ctx context.Context, post *PostPayload) (*PostResponse, error) {
	endpoint, err := c.apiEndpoint("/api/v4/posts")
	if err != nil {
		return nil, err
	}
	token, err := c.bearerToken()
	if err != nil {
		return nil, err
	}
	if post == nil {
		return nil, ErrNilPayload
	}
	if strings.TrimSpace(post.ChannelID) == "" {
		return nil, ErrEmptyChannelID
	}
	if n := utf8.RuneCountInString(post.Message); n > MaxPostRunes {
		return nil, fmt.Errorf("%w: message is %d runes (max %d)", ErrPostTooLong, n, MaxPostRunes)
	}
	if err := validatePropsSize(post.Props); err != nil {
		return nil, err
	}

	encoded, err := json.Marshal(post)
	if err != nil {
		return nil, fmt.Errorf("mattermost: marshal post payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("mattermost: build create post request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("mattermost: create post request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("mattermost: read create post response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, parseAPIError(resp.StatusCode, respBody)
	}

	var out PostResponse
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, fmt.Errorf("mattermost: decode create post response: %w", err)
	}
	return &out, nil
}

// UploadAndPost performs pre-upload media validation (enforcing Mattermost's
// GIF w*h*frames <= 33,177,600 pixel-frame budget and WebP avoidance BEFORE
// uploading bytes), uploads the image via UploadFile, builds a single-image
// post (+ optional SAUCE BBS card) via BuildMediaPost, and publishes it via
// CreatePost.
func (c *Client) UploadAndPost(
	ctx context.Context,
	channelID, filename string,
	data []byte,
	canvas *ansi.Canvas,
	mediaInfo MediaInfo,
	opts PostOptions,
) (*PostResponse, []string, error) {
	ch := strings.TrimSpace(channelID)
	if ch == "" {
		ch = strings.TrimSpace(opts.ChannelID)
	}
	if ch == "" {
		return nil, nil, ErrEmptyChannelID
	}
	if len(data) == 0 {
		return nil, nil, ErrEmptyFileData
	}

	opts.ChannelID = ch
	enriched := enrichMediaInfo(mediaInfo, filename, data)

	// Pre-upload validation: reject over-budget GIFs, WebP, or oversized
	// companion messages BEFORE uploading so no orphaned files are left behind.
	preWarnings, err := ValidateMedia(enriched, opts.AllowWebP)
	if err != nil {
		return nil, preWarnings, err
	}
	if n := utf8.RuneCountInString(StripANSI(normalizeNewlines(opts.Message))); n > MaxPostRunes {
		return nil, preWarnings, fmt.Errorf("%w: companion message is %d runes (max %d)", ErrPostTooLong, n, MaxPostRunes)
	}

	fi, err := c.UploadFile(ctx, ch, filename, data)
	if err != nil {
		return nil, preWarnings, err
	}

	post, warnings, err := BuildMediaPost(canvas, fi.ID, enriched, opts)
	if err != nil {
		return nil, warnings, err
	}

	resp, err := c.CreatePost(ctx, post)
	if err != nil {
		return nil, warnings, err
	}
	return resp, warnings, nil
}

// PostWebhook sends a JSON payload to Client.WebhookURL (Mattermost Incoming
// Webhook). It enforces MaxPostRunes (16,383) client-side so Mattermost's
// webhook handler never naively auto-splits across ```ascii code fences.
func (c *Client) PostWebhook(ctx context.Context, payload *WebhookPayload) error {
	if c == nil || strings.TrimSpace(c.WebhookURL) == "" {
		return ErrEmptyWebhookURL
	}
	if payload == nil {
		return ErrNilPayload
	}
	if n := utf8.RuneCountInString(payload.Text); n > MaxPostRunes {
		return fmt.Errorf("%w: webhook text is %d runes (max %d)", ErrPostTooLong, n, MaxPostRunes)
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("mattermost: marshal webhook payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(c.WebhookURL), bytes.NewReader(encoded))
	if err != nil {
		return fmt.Errorf("mattermost: build webhook request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("mattermost: webhook request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if err != nil {
		return fmt.Errorf("mattermost: read webhook response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseAPIError(resp.StatusCode, respBody)
	}
	return nil
}

// BuildDryRunPlan constructs an offline DryRunPlan using this Client's BaseURL
// and WebhookURL as defaults.
func (c *Client) BuildDryRunPlan(opts DryRunOptions) *DryRunPlan {
	if c != nil {
		if strings.TrimSpace(opts.BaseURL) == "" {
			opts.BaseURL = c.BaseURL
		}
		if strings.TrimSpace(opts.WebhookURL) == "" {
			opts.WebhookURL = c.WebhookURL
		}
	}
	return BuildDryRunPlan(opts)
}

// BuildDryRunPlan constructs an offline DryRunPlan detailing the exact
// Mattermost HTTP API steps, payloads, and platform advisories without making
// any network requests (for CLI --dry-run inspection).
func BuildDryRunPlan(opts DryRunOptions) *DryRunPlan {
	plan := &DryRunPlan{
		Mode: opts.Mode,
	}
	seenWarnings := make(map[string]struct{}, len(opts.Warnings)+4)
	addWarning := func(w string) {
		if w == "" {
			return
		}
		if _, exists := seenWarnings[w]; !exists {
			seenWarnings[w] = struct{}{}
			plan.Warnings = append(plan.Warnings, w)
		}
	}
	for _, w := range opts.Warnings {
		addWarning(w)
	}

	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultDryRunBaseURL
	}
	webhookURL := strings.TrimSpace(opts.WebhookURL)
	if webhookURL == "" {
		webhookURL = defaultDryRunWebhookURL
	}

	stepNum := 1
	if opts.Webhook != nil {
		if plan.Mode == "" {
			plan.Mode = "webhook"
		}
		if n := utf8.RuneCountInString(opts.Webhook.Text); n > MaxPostRunes {
			addWarning(fmt.Sprintf("webhook text is %d runes (>%d); Mattermost would naively split across code fences", n, MaxPostRunes))
		}
		plan.Steps = append(plan.Steps, DryRunStep{
			Step:        stepNum,
			Action:      "post_webhook",
			Method:      http.MethodPost,
			URL:         webhookURL,
			ContentType: "application/json",
			Payload:     opts.Webhook,
		})
		plan.TotalPosts = 1
		return plan
	}

	if opts.Media != nil {
		mediaCopy := *opts.Media
		if mediaCopy.Filename == "" {
			mediaCopy.Filename = opts.Filename
		}
		plan.Media = &mediaCopy
		if plan.Mode == "" {
			plan.Mode = "media"
		}

		mediaWarnings, mediaErr := ValidateMedia(mediaCopy, false)
		for _, w := range mediaWarnings {
			addWarning(w)
		}
		if mediaErr != nil {
			addWarning("VALIDATION ERROR: " + mediaErr.Error())
		}

		ch := opts.ChannelID
		if ch == "" && len(opts.Posts) > 0 && opts.Posts[0] != nil {
			ch = opts.Posts[0].ChannelID
		}
		fname := mediaCopy.Filename
		if fname == "" {
			fname = "artwork.png"
		}
		formFields := map[string]any{
			"channel_id": ch,
			"files":      fname,
		}
		if f := normalizeMediaFormat(mediaCopy.Format, fname); f != "" {
			formFields["format"] = f
		}
		if mediaCopy.Width > 0 {
			formFields["width"] = mediaCopy.Width
		}
		if mediaCopy.Height > 0 {
			formFields["height"] = mediaCopy.Height
		}
		if mediaCopy.Frames > 0 {
			formFields["frames"] = mediaCopy.Frames
		}
		if pf := mediaCopy.PixelFrames(); pf > 0 {
			formFields["pixel_frames"] = pf
		}
		if mediaCopy.ByteSize > 0 {
			formFields["byte_size"] = mediaCopy.ByteSize
		}

		plan.Steps = append(plan.Steps, DryRunStep{
			Step:        stepNum,
			Action:      "upload_file",
			Method:      http.MethodPost,
			URL:         baseURL + "/api/v4/files",
			ContentType: "multipart/form-data",
			FormFields:  formFields,
		})
		stepNum++
	}

	for _, p := range opts.Posts {
		if p == nil {
			continue
		}
		if n := utf8.RuneCountInString(p.Message); n > MaxPostRunes {
			addWarning(fmt.Sprintf("post message is %d runes (>%d); POST /api/v4/posts would reject with HTTP 400", n, MaxPostRunes))
		}
		plan.Steps = append(plan.Steps, DryRunStep{
			Step:        stepNum,
			Action:      "create_post",
			Method:      http.MethodPost,
			URL:         baseURL + "/api/v4/posts",
			ContentType: "application/json",
			Payload:     p,
		})
		stepNum++
		plan.TotalPosts++
	}

	if plan.Mode == "" {
		plan.Mode = "post"
	}
	return plan
}

func parseAPIError(statusCode int, body []byte) *APIError {
	apiErr := &APIError{
		StatusCode: statusCode,
		RawBody:    strings.TrimSpace(string(body)),
	}
	if len(body) > 0 {
		var decoded APIError
		if err := json.Unmarshal(body, &decoded); err == nil && (decoded.ID != "" || decoded.Message != "") {
			apiErr.ID = decoded.ID
			apiErr.Message = decoded.Message
			apiErr.DetailedError = decoded.DetailedError
			apiErr.RequestID = decoded.RequestID
			if decoded.StatusCode != 0 {
				apiErr.StatusCode = decoded.StatusCode
			}
		}
	}
	return apiErr
}

func detectUploadContentType(filename string, data []byte) string {
	if ext := filepath.Ext(filename); ext != "" {
		if mt := mime.TypeByExtension(ext); mt != "" {
			return mt
		}
	}
	if len(data) > 0 {
		return http.DetectContentType(data)
	}
	return "application/octet-stream"
}

func escapeMultipartQuotes(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return r.Replace(s)
}

// enrichMediaInfo fills any missing Format, Width, Height, Frames, and ByteSize
// fields in info by inspecting filename and lightweight header parsing of data
// (zero pixel allocation for GIF frame counting).
func enrichMediaInfo(info MediaInfo, filename string, data []byte) MediaInfo {
	if info.Filename == "" {
		info.Filename = filename
	}
	if info.ByteSize == 0 && len(data) > 0 {
		info.ByteSize = int64(len(data))
	}

	// Detect format from magic bytes if not explicitly specified.
	if info.Format == "" && len(data) >= 12 {
		switch {
		case bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}):
			info.Format = "png"
		case bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")):
			info.Format = "gif"
		case bytes.HasPrefix(data, []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
			info.Format = "webp"
		}
	}

	// Parse PNG header dimensions if missing.
	if (info.Width == 0 || info.Height == 0) && bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}) {
		if cfg, err := png.DecodeConfig(bytes.NewReader(data)); err == nil {
			if info.Width == 0 {
				info.Width = cfg.Width
			}
			if info.Height == 0 {
				info.Height = cfg.Height
			}
			if info.Frames == 0 {
				info.Frames = 1
			}
		}
	}

	// Parse GIF dimensions & exact frame count without allocating pixel buffers.
	if (info.Width == 0 || info.Height == 0 || info.Frames == 0) &&
		(bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a"))) {
		w, h, frames, ok := inspectGIFHeader(data)
		if ok {
			if info.Width == 0 {
				info.Width = w
			}
			if info.Height == 0 {
				info.Height = h
			}
			if info.Frames == 0 && frames > 0 {
				info.Frames = frames
			}
		}
	}

	return info
}

// inspectGIFHeader extracts logical screen width, height, and exact image frame
// count from GIF87a/GIF89a bytes in a single O(n) scan with zero pixel
// allocations.
func inspectGIFHeader(data []byte) (width, height, frames int, ok bool) {
	if len(data) < 13 {
		return 0, 0, 0, false
	}
	if !bytes.HasPrefix(data, []byte("GIF87a")) && !bytes.HasPrefix(data, []byte("GIF89a")) {
		return 0, 0, 0, false
	}
	width = int(binary.LittleEndian.Uint16(data[6:8]))
	height = int(binary.LittleEndian.Uint16(data[8:10]))
	packed := data[10]

	pos := 13
	if packed&0x80 != 0 {
		gctSize := 3 * (1 << ((packed & 0x07) + 1))
		pos += gctSize
	}

	skipSubBlocks := func() bool {
		for pos < len(data) {
			subLen := int(data[pos])
			pos++
			if subLen == 0 {
				return true
			}
			if pos+subLen > len(data) {
				pos = len(data)
				return false
			}
			pos += subLen
		}
		return false
	}

	for pos < len(data) {
		b := data[pos]
		pos++
		switch b {
		case 0x3B: // GIF Trailer
			return width, height, frames, true
		case 0x21: // Extension Introducer
			if pos >= len(data) {
				return width, height, frames, true
			}
			pos++ // skip extension label
			if !skipSubBlocks() {
				return width, height, frames, true
			}
		case 0x2C: // Image Descriptor
			frames++
			if pos+9 > len(data) {
				return width, height, frames, true
			}
			imgPacked := data[pos+8]
			pos += 9
			if imgPacked&0x80 != 0 {
				lctSize := 3 * (1 << ((imgPacked & 0x07) + 1))
				pos += lctSize
			}
			if pos >= len(data) {
				return width, height, frames, true
			}
			pos++ // skip LZW minimum code size
			if !skipSubBlocks() {
				return width, height, frames, true
			}
		default:
			return width, height, frames, true
		}
	}
	return width, height, frames, true
}
