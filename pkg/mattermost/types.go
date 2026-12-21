// Package mattermost translates parsed ANSI/ASCII/BBS canvases, Unicode text,
// rendered media, and interactive BBS menus into Mattermost REST API, Incoming
// Webhook, and interactive message action payloads while enforcing verified
// Mattermost server and client constraints.
package mattermost

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Verified Mattermost platform limits and rendering constants.
const (
	// MaxPostRunes is Mattermost's safe cross-server ceiling for post.message
	// (PostMessageMaxRunesV2 = 65535 / 4). POST /api/v4/posts rejects overflow
	// with HTTP 400; Incoming Webhooks auto-split naively across code fences.
	MaxPostRunes = 16383

	// MaxPostPropsRunes is Mattermost's ceiling for JSON-serialized post.props
	// (PostPropsMaxUserRunes), which stores props.attachments.
	MaxPostPropsRunes = 760_000

	// MaxImageResolution is Mattermost's default pixel/pixel-frame limit
	// (7680 * 4320 = 33,177,600) enforced on static images (w * h) and
	// animated GIFs (w * h * frames) by server/channels/app/imaging.
	MaxImageResolution int64 = 33_177_600

	// MaxUntouchedWidth is the maximum PNG width in pixels that Mattermost's
	// preview generator leaves at 1:1 native resolution without resizing.
	MaxUntouchedWidth = 1920

	// SingleImageMaxWidth and SingleImageMaxHeight are the inline preview bounds
	// of Mattermost's SingleImageView (active when file_ids has 1 image).
	SingleImageMaxWidth  = 700
	SingleImageMaxHeight = 350

	// AttachmentImageMaxWidth and AttachmentImageMaxHeight are the inline bounds
	// of Message Attachment image_url previews (.attachment__image-container).
	AttachmentImageMaxWidth  = 500
	AttachmentImageMaxHeight = 300

	// WebCollapseLines is the approximate code-block line count (~600px at 13px
	// font * 1.5 line-height) beyond which Mattermost Web/Desktop collapses a
	// post behind a "Show more" toggle.
	WebCollapseLines = 30

	// MobileCodePreviewLines is the inline preview line cap (MAX_LINES = 4)
	// applied by mattermost-mobile MarkdownCodeBlock before tap-to-open.
	MobileCodePreviewLines = 4

	// MobileLatexPreviewLines is the inline preview line cap (MAX_LINES = 2)
	// applied by mattermost-mobile RaTeX for ```latex blocks.
	MobileLatexPreviewLines = 2

	// DisproportionateHeightRatio is Mattermost SingleImageView's aspect-ratio
	// threshold (height / width > 20) where inline preview sizing degrades.
	DisproportionateHeightRatio = 20

	// MaxUploadFiles is Mattermost's per-post file upload cap (10 files).
	// Single-image posts (1 file) should be preferred for SingleImageView.
	MaxUploadFiles = 10

	// DefaultMaxUploadBytes is Mattermost's default per-file upload cap (100 MiB).
	DefaultMaxUploadBytes int64 = 100 * 1024 * 1024

	// CodeFenceTag is an unrecognized non-empty fenced code block info string.
	// In Mattermost's code_block.tsx, an unrecognized non-empty tag disables
	// .post-code--wrap (giving horizontal scroll via white-space: pre), hides
	// highlight.js line numbers and language badge, and skips isLikelyMarkdown.
	// NEVER use bare ``` or ```text for ASCII/CP437 art.
	CodeFenceTag = "ascii"

	// LatexFenceTag is the fenced code block info string that triggers
	// Mattermost KaTeX display math rendering. Mattermost does NOT support
	// $$...$$ display math delimiters.
	LatexFenceTag = "latex"

	// DefaultAccentColor is the fallback classic BBS cyan sidebar color when no
	// canvas or explicit hex color is provided.
	DefaultAccentColor = "#00AAAA"

	// Action styles recognized by Mattermost interactive message buttons.
	ActionStyleDefault = "default"
	ActionStylePrimary = "primary"
	ActionStyleSuccess = "success"
	ActionStyleGood    = "good"
	ActionStyleWarning = "warning"
	ActionStyleDanger  = "danger"
)

// Sentinel errors returned by payload builders and API client methods.
var (
	ErrEmptyChannelID     = errors.New("mattermost: channel_id is required")
	ErrEmptyFileID        = errors.New("mattermost: file_id is required")
	ErrEmptyFileData      = errors.New("mattermost: file data is empty")
	ErrEmptyContent       = errors.New("mattermost: text or canvas is required")
	ErrEmptyBaseURL       = errors.New("mattermost: base URL is required")
	ErrEmptyToken         = errors.New("mattermost: bearer token is required")
	ErrEmptyWebhookURL    = errors.New("mattermost: webhook URL is required")
	ErrPostTooLong        = errors.New("mattermost: post message exceeds 16383 rune limit")
	ErrPropsTooLong       = errors.New("mattermost: post props exceed 760000 rune limit")
	ErrResolutionExceeded = errors.New("mattermost: image pixel-frame resolution exceeds Mattermost 33177600 limit")
	ErrUnsupportedFormat  = errors.New("mattermost: image format should not be used on Mattermost")
	ErrNilCanvas          = errors.New("mattermost: canvas is nil")
	ErrNilPayload         = errors.New("mattermost: payload is nil")
	ErrEmptyMenu          = errors.New("mattermost: menu requires image_url, body text, or items")
	ErrInvalidMenuMode    = errors.New("mattermost: invalid menu mode")
	ErrMissingCallbackURL = errors.New("mattermost: callback URL is required for interactive menu buttons")
	ErrInvalidMenuItem    = errors.New("mattermost: menu item requires a key or label")
)

// PostPayload represents a Mattermost REST API post creation payload
// (POST /api/v4/posts).
type PostPayload struct {
	ChannelID string     `json:"channel_id,omitempty"`
	Message   string     `json:"message"`
	RootID    string     `json:"root_id,omitempty"`
	FileIDs   []string   `json:"file_ids,omitempty"`
	Type      string     `json:"type,omitempty"`
	Props     *PostProps `json:"props,omitempty"`
}

// PostProps holds structured properties attached to a Mattermost post,
// including Slack-compatible Message Attachments.
type PostProps struct {
	Attachments       []Attachment `json:"attachments,omitempty"`
	OverrideUsername  string       `json:"override_username,omitempty"`
	OverrideIconURL   string       `json:"override_icon_url,omitempty"`
	OverrideIconEmoji string       `json:"override_icon_emoji,omitempty"`
}

// Attachment represents a Mattermost Message Attachment rendered inside
// post.props.attachments or webhook attachments.
type Attachment struct {
	Fallback   string             `json:"fallback,omitempty"`
	Color      string             `json:"color,omitempty"`
	Pretext    string             `json:"pretext,omitempty"`
	AuthorName string             `json:"author_name,omitempty"`
	AuthorLink string             `json:"author_link,omitempty"`
	AuthorIcon string             `json:"author_icon,omitempty"`
	Title      string             `json:"title,omitempty"`
	TitleLink  string             `json:"title_link,omitempty"`
	Text       string             `json:"text,omitempty"`
	Fields     []AttachmentField  `json:"fields,omitempty"`
	ImageURL   string             `json:"image_url,omitempty"`
	ThumbURL   string             `json:"thumb_url,omitempty"`
	Footer     string             `json:"footer,omitempty"`
	FooterIcon string             `json:"footer_icon,omitempty"`
	Timestamp  int64              `json:"ts,omitempty"`
	Actions    []AttachmentAction `json:"actions,omitempty"`
}

// AttachmentField represents a key-value metadata cell in a Message Attachment.
type AttachmentField struct {
	Title string `json:"title"`
	Value string `json:"value"`
	Short bool   `json:"short"`
}

// AttachmentAction represents an interactive button or select menu inside a
// Message Attachment.
type AttachmentAction struct {
	ID            string             `json:"id,omitempty"`
	Type          string             `json:"type,omitempty"`
	Name          string             `json:"name"`
	Disabled      bool               `json:"disabled,omitempty"`
	Style         string             `json:"style,omitempty"`
	DataSource    string             `json:"data_source,omitempty"`
	Options       []ActionOption     `json:"options,omitempty"`
	DefaultOption string             `json:"default_option,omitempty"`
	Integration   *ActionIntegration `json:"integration,omitempty"`
}

// ActionOption represents an option in an interactive select menu action.
type ActionOption struct {
	Text  string `json:"text"`
	Value string `json:"value"`
}

// ActionIntegration specifies the callback endpoint and context payload sent
// when a user clicks an interactive AttachmentAction.
type ActionIntegration struct {
	URL     string         `json:"url"`
	Context map[string]any `json:"context,omitempty"`
}

// PostUpdate describes the in-place post replacement object inside an
// ActionUpdateResponse.
type PostUpdate struct {
	Message string     `json:"message,omitempty"`
	Props   *PostProps `json:"props,omitempty"`
}

// ActionUpdateResponse is Mattermost's single-round-trip HTTP response payload
// for interactive message callbacks, redrawing the post in place via
// {"update": {"props": {"attachments": [...]}}}.
type ActionUpdateResponse struct {
	Update           *PostUpdate `json:"update,omitempty"`
	EphemeralText    string      `json:"ephemeral_text,omitempty"`
	SkipSlackParsing bool        `json:"skip_slack_parsing,omitempty"`
}

// WebhookPayload represents a Mattermost Incoming Webhook JSON payload.
type WebhookPayload struct {
	Channel     string         `json:"channel,omitempty"`
	Username    string         `json:"username,omitempty"`
	IconURL     string         `json:"icon_url,omitempty"`
	IconEmoji   string         `json:"icon_emoji,omitempty"`
	Text        string         `json:"text,omitempty"`
	Type        string         `json:"type,omitempty"`
	Attachments []Attachment   `json:"attachments,omitempty"`
	Props       map[string]any `json:"props,omitempty"`
}

// MediaInfo describes a rendered PNG, GIF, or other image asset so Mattermost
// platform constraints (1920px untouched width, 33,177,600 pixel-frame GIF cap,
// and WebP avoidance) can be validated prior to upload and posting.
type MediaInfo struct {
	Format   string `json:"format,omitempty"`
	Filename string `json:"filename,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	Frames   int    `json:"frames,omitempty"`
	ByteSize int64  `json:"byte_size,omitempty"`
}

// EffectiveFrames returns Frames when > 1, or 1 for static images.
func (m MediaInfo) EffectiveFrames() int {
	if m.Frames <= 1 {
		return 1
	}
	return m.Frames
}

// PixelFrames returns width * height * EffectiveFrames() using int64
// arithmetic, or 0 if width or height is non-positive.
func (m MediaInfo) PixelFrames() int64 {
	if m.Width <= 0 || m.Height <= 0 {
		return 0
	}
	return int64(m.Width) * int64(m.Height) * int64(m.EffectiveFrames())
}

// PostOptions configures BuildTextPosts, BuildCardPost, BuildMediaPost,
// BuildKaTeXPost, and UploadAndPost.
type PostOptions struct {
	ChannelID         string // Target Mattermost channel ID
	RootID            string // Optional thread root post ID
	Message           string // Optional message text placed above the code block/card/image
	Title             string // Optional attachment title (defaults to SAUCE Title when empty)
	TitleLink         string // Optional URL for attachment title
	Pretext           string // Optional pretext above attachment
	AuthorName        string // Optional attachment author_name
	Footer            string // Optional attachment footer
	Color             string // Optional sidebar hex color (defaults to c.DominantColorHex())
	IncludeCard       bool   // For BuildMediaPost: attach a SAUCE/BBS props.attachments card
	IncludeSAUCE      *bool  // Optional override to enable/disable SAUCE metadata fields (nil = auto)
	OverrideUsername  string // Optional props.override_username
	OverrideIconURL   string // Optional props.override_icon_url
	OverrideIconEmoji string // Optional props.override_icon_emoji

	// KaTeX-specific options for BuildKaTeXPost:
	KaTeXBackground    string // Optional uniform banner hex color for \colorbox (empty = \textcolor only)
	KaTeXRowSpacing    string // Optional array line-break spacing override, e.g. "-0.15em"
	KaTeXReplaceGlyphs *bool  // Replace CP437 box/block glyphs unsupported by KaTeX_Typewriter (nil = true)

	// AllowWebP permits WebP media with a strong warning instead of returning
	// ErrUnsupportedFormat. Keep false (default) for Mattermost.
	AllowWebP bool
}

// MenuMode selects the Mattermost interactive BBS menu layout.
type MenuMode string

const (
	// MenuModeAuto selects MenuModeHybrid when Body is set (or no ImageURL is
	// given) and MenuModeFullImage when only ImageURL + Items are provided.
	MenuModeAuto MenuMode = ""
	// MenuModeFullImage displays a full-screen ANSI menu PNG in
	// props.attachments[0].image_url paired with interactive action buttons.
	MenuModeFullImage MenuMode = "full-image"
	// MenuModeHybrid displays an optional compact banner image_url alongside a
	// ```ascii (or Markdown) body and interactive action buttons.
	MenuModeHybrid MenuMode = "hybrid"
)

// MenuItem defines a single BBS menu option rendered as an interactive
// Mattermost AttachmentAction button.
type MenuItem struct {
	Key         string         // Hotkey prefix, e.g. "M", "F", "1" -> "[M] Label"
	Label       string         // Button label text
	Description string         // Optional item description (used if synthesizing hybrid body)
	ActionID    string         // Optional action identifier (sanitized to alphanumeric for Mattermost)
	Value       string         // Value placed into integration.context["value"]
	Style       string         // Optional button style ("primary", "good", "danger", "#RRGGBB", etc.)
	Selected    bool           // Highlights button as the active selection ("primary" if Style empty)
	Disabled    bool           // Disables the interactive button
	CallbackURL string         // Optional per-item override for MenuOptions.CallbackURL
	Context     map[string]any // Optional extra context merged into integration.context
}

// MenuOptions configures BuildMenuPost and BuildActionUpdateResponse.
type MenuOptions struct {
	ChannelID         string            // Target channel ID (used by BuildMenuPost)
	RootID            string            // Optional thread root post ID
	Mode              MenuMode          // MenuModeAuto, MenuModeFullImage, or MenuModeHybrid
	Title             string            // Optional attachment title
	Fallback          string            // Optional fallback text (defaults to Title or "BBS Interactive Menu")
	Color             string            // Sidebar hex color (defaults to DefaultAccentColor)
	AuthorName        string            // Optional attachment author_name
	Footer            string            // Optional attachment footer
	Message           string            // Optional post.message
	ImageURL          string            // Full-screen menu PNG URL or compact hybrid banner URL
	ThumbURL          string            // Optional attachment thumb_url
	Body              string            // Hybrid mode menu body text
	BodyIsMarkdown    bool              // When true, Body is embedded as Mattermost Markdown instead of ```ascii
	Fields            []AttachmentField // Optional metadata fields
	Items             []MenuItem        // Interactive menu buttons
	SelectedKey       string            // Optional hotkey or value identifying the selected item
	CallbackURL       string            // Default integration.url for action buttons
	BaseContext       map[string]any    // Default key-value pairs merged into each button's integration.context
	EphemeralText     string            // Optional ephemeral text returned by BuildActionUpdateResponse
	SkipSlackParsing  bool              // Optional skip_slack_parsing flag for BuildActionUpdateResponse
	OverrideUsername  string
	OverrideIconURL   string
	OverrideIconEmoji string
}

// DryRunStep describes a single HTTP request in an offline DryRunPlan.
type DryRunStep struct {
	Step        int            `json:"step"`
	Action      string         `json:"action"`
	Method      string         `json:"method"`
	URL         string         `json:"url"`
	ContentType string         `json:"content_type"`
	FormFields  map[string]any `json:"form_fields,omitempty"`
	Payload     any            `json:"payload,omitempty"`
}

// DryRunPlan captures the complete offline execution plan for CLI --dry-run.
type DryRunPlan struct {
	Mode       string       `json:"mode"`
	Steps      []DryRunStep `json:"steps"`
	Warnings   []string     `json:"warnings,omitempty"`
	TotalPosts int          `json:"total_posts"`
	Media      *MediaInfo   `json:"media,omitempty"`
}

// JSON returns the pretty-printed JSON encoding of the DryRunPlan.
func (p *DryRunPlan) JSON() ([]byte, error) {
	if p == nil {
		return nil, ErrNilPayload
	}
	return json.MarshalIndent(p, "", "  ")
}

// DryRunOptions configures BuildDryRunPlan.
type DryRunOptions struct {
	Mode       string
	BaseURL    string
	WebhookURL string
	ChannelID  string
	Filename   string
	Media      *MediaInfo
	Posts      []*PostPayload
	Webhook    *WebhookPayload
	Warnings   []string
}

// FileInfo models a single uploaded file entry returned by POST /api/v4/files.
type FileInfo struct {
	ID              string `json:"id"`
	UserID          string `json:"user_id,omitempty"`
	PostID          string `json:"post_id,omitempty"`
	CreateAt        int64  `json:"create_at,omitempty"`
	UpdateAt        int64  `json:"update_at,omitempty"`
	Name            string `json:"name,omitempty"`
	Extension       string `json:"extension,omitempty"`
	Size            int64  `json:"size,omitempty"`
	MimeType        string `json:"mime_type,omitempty"`
	Width           int    `json:"width,omitempty"`
	Height          int    `json:"height,omitempty"`
	HasPreviewImage bool   `json:"has_preview_image,omitempty"`
}

// FileUploadResponse models the JSON body returned by POST /api/v4/files.
type FileUploadResponse struct {
	FileInfos []FileInfo `json:"file_infos"`
	ClientIDs []string   `json:"client_ids,omitempty"`
}

// PostResponse models the JSON body returned by POST /api/v4/posts.
type PostResponse struct {
	ID        string     `json:"id"`
	CreateAt  int64      `json:"create_at,omitempty"`
	UpdateAt  int64      `json:"update_at,omitempty"`
	ChannelID string     `json:"channel_id,omitempty"`
	RootID    string     `json:"root_id,omitempty"`
	Message   string     `json:"message,omitempty"`
	Type      string     `json:"type,omitempty"`
	FileIDs   []string   `json:"file_ids,omitempty"`
	Props     *PostProps `json:"props,omitempty"`
}

// APIError represents an HTTP error response from the Mattermost server.
type APIError struct {
	StatusCode    int    `json:"status_code"`
	ID            string `json:"id,omitempty"`
	Message       string `json:"message,omitempty"`
	DetailedError string `json:"detailed_error,omitempty"`
	RequestID     string `json:"request_id,omitempty"`
	RawBody       string `json:"-"`
}

// Error implements the error interface with concise diagnostic detail.
func (e *APIError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.ID != "" && e.Message != "" {
		if e.DetailedError != "" {
			return fmt.Sprintf("mattermost API error (HTTP %d, %s): %s (%s)", e.StatusCode, e.ID, e.Message, e.DetailedError)
		}
		return fmt.Sprintf("mattermost API error (HTTP %d, %s): %s", e.StatusCode, e.ID, e.Message)
	}
	if e.Message != "" {
		return fmt.Sprintf("mattermost API error (HTTP %d): %s", e.StatusCode, e.Message)
	}
	if e.RawBody != "" {
		return fmt.Sprintf("mattermost API error (HTTP %d): %s", e.StatusCode, e.RawBody)
	}
	return fmt.Sprintf("mattermost API error (HTTP %d)", e.StatusCode)
}
