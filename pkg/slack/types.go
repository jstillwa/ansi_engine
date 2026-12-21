// Package slack translates ANSI/CP437/SAUCE artwork, BBS bulletins, and
// interactive BBS menus into Slack Block Kit payloads and delivers them via
// Slack's Web API (including the modern 3-step external file upload flow) and
// Incoming Webhooks.
package slack

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
)

// Documented Slack API endpoints, Block Kit caps, and rendering thresholds.
// See docs/research/slack.md for primary sources and empirical viewport measurements.
const (
	DefaultBaseURL = "https://slack.com/api"

	// Block Kit & message structural hard limits.
	MaxBlocksPerMessage      = 50
	MaxBlocksPerModal        = 100
	MaxAttachmentsPerMessage = 100
	MaxMessageTextChars      = 40000
	MaxPreformattedChars     = 3000
	MaxSectionTextChars      = 3000
	MaxSectionFields         = 10
	MaxSectionFieldChars     = 2000
	MaxHeaderChars           = 150
	MaxContextElements       = 10
	MaxActionsElements       = 25
	MaxImageURLChars         = 3000
	MaxImageAltTextChars     = 2000
	MaxImageTitleChars       = 2000
	MaxButtonTextChars       = 75
	MaxButtonValueChars      = 2000
	MaxActionIDChars         = 255
	MaxBlockIDChars          = 255
	MaxModalTitleChars       = 24
	MaxModalPrivateMetadata  = 3000
	MaxCallbackIDChars       = 255

	// File upload & inline preview limits.
	MaxAltTxtUploadChars = 1000
	MaxSnippetBytes      = 1024 * 1024 // 1 MiB for snippet_type=text
	MaxImageLongestSide  = 25000
	MaxImageTotalPixels  = 45_000_000

	// Empirical Slack monospace viewport column thresholds before wrap/clip.
	SafeMobileCols  = 44
	SafeThreadCols  = 60
	SafeDesktopCols = 80
)

// Block type identifiers.
const (
	BlockTypeHeader   = "header"
	BlockTypeSection  = "section"
	BlockTypeDivider  = "divider"
	BlockTypeContext  = "context"
	BlockTypeImage    = "image"
	BlockTypeActions  = "actions"
	BlockTypeRichText = "rich_text"
)

// Text object type identifiers.
const (
	TextTypePlain  = "plain_text"
	TextTypeMrkdwn = "mrkdwn"
)

// Rich text element type identifiers.
const (
	RichTextTypeSection      = "rich_text_section"
	RichTextTypePreformatted = "rich_text_preformatted"
	RichTextTypeQuote        = "rich_text_quote"
)

// Rich text inline node type identifiers.
const (
	InlineTypeText  = "text"
	InlineTypeTag   = "tag"
	InlineTypeColor = "color"
	InlineTypeEmoji = "emoji"
	InlineTypeLink  = "link"
)

// Interactive element type and style identifiers.
const (
	ElementTypeButton  = "button"
	ButtonStylePrimary = "primary"
	ButtonStyleDanger  = "danger"
)

// ValidTagColors lists the documented Slack rich_text tag color enum values.
var ValidTagColors = []string{
	"gray",
	"brown",
	"purple",
	"indigo",
	"blue",
	"green",
	"yellow",
	"orange",
	"red",
}

var validTagColorSet = map[string]struct{}{
	"gray":   {},
	"brown":  {},
	"purple": {},
	"indigo": {},
	"blue":   {},
	"green":  {},
	"yellow": {},
	"orange": {},
	"red":    {},
}

// Sentinel errors returned by builders, validators, and the Slack client.
var (
	ErrEmptyContent    = errors.New("slack: content is empty")
	ErrInvalidPayload  = errors.New("slack: invalid payload")
	ErrMissingToken    = errors.New("slack: bot token is required")
	ErrMissingWebhook  = errors.New("slack: webhook URL is required")
	ErrMissingChannel  = errors.New("slack: channel ID is required")
	ErrNotInChannel    = errors.New("slack: bot is not in channel (not_in_channel)")
	ErrRateLimited     = errors.New("slack: rate limited by API")
	ErrSnippetTooLarge = errors.New("slack: text snippet exceeds 1 MiB limit")
)

// IsValidTagColor reports whether color is an accepted Slack rich_text tag color.
func IsValidTagColor(color string) bool {
	_, ok := validTagColorSet[color]
	return ok
}

// NormalizeTagColor returns color if it is a valid Slack tag color, or "gray" otherwise.
func NormalizeTagColor(color string) string {
	c := strings.ToLower(strings.TrimSpace(color))
	if IsValidTagColor(c) {
		return c
	}
	return "gray"
}

// TagColorFromVGA maps a 4-bit IBM DOS/VGA palette index (0..15) to the closest
// valid Slack rich_text tag color.
func TagColorFromVGA(index uint8) string {
	rgb := ansi.VGAPalette[index&0x0F]
	return TagColorFromRGB(rgb[0], rgb[1], rgb[2])
}

// TagColorFromHex maps a "#RRGGBB" (or "RRGGBB") hex string to the closest valid
// Slack rich_text tag color. Invalid hex strings fall back to "gray".
func TagColorFromHex(hex string) string {
	r, g, b, ok := parseHexColor(hex)
	if !ok {
		return "gray"
	}
	return TagColorFromRGB(r, g, b)
}

// TagColorFromRGB maps an 8-bit RGB triple to the closest valid Slack rich_text
// tag color using HSV hue/saturation/value classification.
func TagColorFromRGB(r, g, b uint8) string {
	rf := float64(r) / 255.0
	gf := float64(g) / 255.0
	bf := float64(b) / 255.0

	maxC := math.Max(rf, math.Max(gf, bf))
	minC := math.Min(rf, math.Min(gf, bf))
	delta := maxC - minC

	// Low saturation or near-black maps to neutral gray.
	if maxC < 0.12 || delta < 0.12 || (maxC > 0 && delta/maxC < 0.18) {
		return "gray"
	}

	var hue float64
	switch maxC {
	case rf:
		hue = 60.0 * math.Mod((gf-bf)/delta, 6.0)
	case gf:
		hue = 60.0 * (((bf - rf) / delta) + 2.0)
	default:
		hue = 60.0 * (((rf - gf) / delta) + 4.0)
	}
	if hue < 0 {
		hue += 360.0
	}

	switch {
	case hue < 15 || hue >= 340:
		return "red"
	case hue < 45:
		// Authentic VGA brown (#AA5500, v=0.67) -> "brown"; brighter oranges -> "orange".
		if maxC < 0.75 {
			return "brown"
		}
		return "orange"
	case hue < 75:
		return "yellow"
	case hue < 165:
		return "green"
	case hue < 225:
		return "blue"
	case hue < 260:
		return "indigo"
	default:
		return "purple"
	}
}

func parseHexColor(s string) (r, g, b uint8, ok bool) {
	s = strings.TrimSpace(strings.TrimPrefix(s, "#"))
	if len(s) != 6 {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return uint8((v >> 16) & 0xFF), uint8((v >> 8) & 0xFF), uint8(v & 0xFF), true
}

func isValidHexColor(s string) bool {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "#") || len(s) != 7 {
		return false
	}
	_, _, _, ok := parseHexColor(s)
	return ok
}

// Block represents any Slack Block Kit layout block.
// Implemented by HeaderBlock, SectionBlock, DividerBlock, ContextBlock,
// ImageBlock, ActionsBlock, RichTextBlock, and RawBlock.
type Block interface {
	BlockType() string
}

// TextObject represents a Slack Block Kit plain_text or mrkdwn text object.
type TextObject struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Emoji    *bool  `json:"emoji,omitempty"`
	Verbatim *bool  `json:"verbatim,omitempty"`
}

// NewPlainText constructs a plain_text TextObject.
func NewPlainText(text string, emoji bool) *TextObject {
	e := emoji
	return &TextObject{
		Type:  TextTypePlain,
		Text:  text,
		Emoji: &e,
	}
}

// NewMrkdwn constructs a mrkdwn TextObject.
func NewMrkdwn(text string) *TextObject {
	return &TextObject{
		Type: TextTypeMrkdwn,
		Text: text,
	}
}

// HeaderBlock renders a large bold plain_text heading (max 150 chars).
type HeaderBlock struct {
	Type    string      `json:"type"`
	BlockID string      `json:"block_id,omitempty"`
	Text    *TextObject `json:"text"`
}

// BlockType returns "header".
func (b HeaderBlock) BlockType() string { return BlockTypeHeader }

// MarshalJSON ensures "type": "header" is always emitted.
func (b HeaderBlock) MarshalJSON() ([]byte, error) {
	type alias HeaderBlock
	a := alias(b)
	if a.Type == "" {
		a.Type = BlockTypeHeader
	}
	return json.Marshal(a)
}

// SectionBlock renders a mrkdwn/plain_text section and/or up to 10 fields.
type SectionBlock struct {
	Type    string        `json:"type"`
	BlockID string        `json:"block_id,omitempty"`
	Text    *TextObject   `json:"text,omitempty"`
	Fields  []*TextObject `json:"fields,omitempty"`
}

// BlockType returns "section".
func (b SectionBlock) BlockType() string { return BlockTypeSection }

// MarshalJSON ensures "type": "section" is always emitted.
func (b SectionBlock) MarshalJSON() ([]byte, error) {
	type alias SectionBlock
	a := alias(b)
	if a.Type == "" {
		a.Type = BlockTypeSection
	}
	return json.Marshal(a)
}

// DividerBlock renders a horizontal rule between blocks.
type DividerBlock struct {
	Type    string `json:"type"`
	BlockID string `json:"block_id,omitempty"`
}

// BlockType returns "divider".
func (b DividerBlock) BlockType() string { return BlockTypeDivider }

// MarshalJSON ensures "type": "divider" is always emitted.
func (b DividerBlock) MarshalJSON() ([]byte, error) {
	type alias DividerBlock
	a := alias(b)
	if a.Type == "" {
		a.Type = BlockTypeDivider
	}
	return json.Marshal(a)
}

// ContextElement represents a single item inside a ContextBlock (mrkdwn,
// plain_text, or inline image).
type ContextElement struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Emoji    *bool  `json:"emoji,omitempty"`
	Verbatim *bool  `json:"verbatim,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
	AltText  string `json:"alt_text,omitempty"`
}

// ContextBlock renders up to 10 small muted metadata items.
type ContextBlock struct {
	Type     string           `json:"type"`
	BlockID  string           `json:"block_id,omitempty"`
	Elements []ContextElement `json:"elements"`
}

// BlockType returns "context".
func (b ContextBlock) BlockType() string { return BlockTypeContext }

// MarshalJSON ensures "type": "context" is always emitted.
func (b ContextBlock) MarshalJSON() ([]byte, error) {
	type alias ContextBlock
	a := alias(b)
	if a.Type == "" {
		a.Type = BlockTypeContext
	}
	return json.Marshal(a)
}

// SlackFile identifies an uploaded Slack file inside an ImageBlock.
// Exactly one of ID or URL must be set.
type SlackFile struct {
	ID  string `json:"id,omitempty"`
	URL string `json:"url,omitempty"`
}

// ImageBlock embeds either an external image_url or an uploaded slack_file
// (mutually exclusive).
type ImageBlock struct {
	Type      string      `json:"type"`
	BlockID   string      `json:"block_id,omitempty"`
	ImageURL  string      `json:"image_url,omitempty"`
	SlackFile *SlackFile  `json:"slack_file,omitempty"`
	AltText   string      `json:"alt_text"`
	Title     *TextObject `json:"title,omitempty"`
}

// BlockType returns "image".
func (b ImageBlock) BlockType() string { return BlockTypeImage }

// MarshalJSON ensures "type": "image" is always emitted.
func (b ImageBlock) MarshalJSON() ([]byte, error) {
	type alias ImageBlock
	a := alias(b)
	if a.Type == "" {
		a.Type = BlockTypeImage
	}
	return json.Marshal(a)
}

// ConfirmDialog defines an optional confirmation prompt for interactive elements.
type ConfirmDialog struct {
	Title   *TextObject `json:"title"`
	Text    *TextObject `json:"text"`
	Confirm *TextObject `json:"confirm"`
	Deny    *TextObject `json:"deny"`
	Style   string      `json:"style,omitempty"`
}

// ButtonElement represents a Block Kit interactive button inside an ActionsBlock.
type ButtonElement struct {
	Type     string         `json:"type"`
	Text     *TextObject    `json:"text"`
	ActionID string         `json:"action_id"`
	Value    string         `json:"value,omitempty"`
	URL      string         `json:"url,omitempty"`
	Style    string         `json:"style,omitempty"`
	Confirm  *ConfirmDialog `json:"confirm,omitempty"`
}

// MarshalJSON ensures "type": "button" is always emitted.
func (b ButtonElement) MarshalJSON() ([]byte, error) {
	type alias ButtonElement
	a := alias(b)
	if a.Type == "" {
		a.Type = ElementTypeButton
	}
	return json.Marshal(a)
}

// ActionsBlock holds 1 to 25 interactive ButtonElements.
type ActionsBlock struct {
	Type     string          `json:"type"`
	BlockID  string          `json:"block_id,omitempty"`
	Elements []ButtonElement `json:"elements"`
}

// BlockType returns "actions".
func (b ActionsBlock) BlockType() string { return BlockTypeActions }

// MarshalJSON ensures "type": "actions" is always emitted.
func (b ActionsBlock) MarshalJSON() ([]byte, error) {
	type alias ActionsBlock
	a := alias(b)
	if a.Type == "" {
		a.Type = BlockTypeActions
	}
	return json.Marshal(a)
}

// RichTextStyle configures inline text styling inside rich_text elements.
type RichTextStyle struct {
	Bold      bool `json:"bold,omitempty"`
	Italic    bool `json:"italic,omitempty"`
	Strike    bool `json:"strike,omitempty"`
	Code      bool `json:"code,omitempty"`
	Underline bool `json:"underline,omitempty"`
}

// RichTextInline represents an inline node inside RichTextSection,
// RichTextPreformatted, or RichTextQuote ("text", "tag", "color", "emoji", "link").
type RichTextInline struct {
	Type  string         `json:"type"`
	Text  string         `json:"text,omitempty"`
	Color string         `json:"color,omitempty"`
	Value string         `json:"value,omitempty"`
	Name  string         `json:"name,omitempty"`
	URL   string         `json:"url,omitempty"`
	Style *RichTextStyle `json:"style,omitempty"`
}

// RichTextElement represents a child element inside a RichTextBlock
// (RichTextSection, RichTextPreformatted, RichTextQuote, or RawRichTextElement).
type RichTextElement interface {
	RichTextElementType() string
}

// RichTextSection represents an inline paragraph/status line inside a RichTextBlock.
type RichTextSection struct {
	Type     string           `json:"type"`
	Elements []RichTextInline `json:"elements"`
}

// RichTextElementType returns "rich_text_section".
func (e RichTextSection) RichTextElementType() string { return RichTextTypeSection }

// MarshalJSON ensures "type": "rich_text_section" is always emitted.
func (e RichTextSection) MarshalJSON() ([]byte, error) {
	type alias RichTextSection
	a := alias(e)
	if a.Type == "" {
		a.Type = RichTextTypeSection
	}
	return json.Marshal(a)
}

// RichTextPreformatted represents a literal UTF-8 monospace code block inside a
// RichTextBlock. Unlike mrkdwn code fences, JSON strings require no HTML entity
// escaping (&, <, >) and cannot be broken out of by embedded triple backticks.
type RichTextPreformatted struct {
	Type     string           `json:"type"`
	Border   *int             `json:"border,omitempty"`
	Language string           `json:"language,omitempty"`
	Elements []RichTextInline `json:"elements"`
}

// RichTextElementType returns "rich_text_preformatted".
func (e RichTextPreformatted) RichTextElementType() string { return RichTextTypePreformatted }

// MarshalJSON ensures "type": "rich_text_preformatted" is always emitted.
func (e RichTextPreformatted) MarshalJSON() ([]byte, error) {
	type alias RichTextPreformatted
	a := alias(e)
	if a.Type == "" {
		a.Type = RichTextTypePreformatted
	}
	return json.Marshal(a)
}

// RichTextQuote represents a quoted section inside a RichTextBlock.
type RichTextQuote struct {
	Type     string           `json:"type"`
	Border   *int             `json:"border,omitempty"`
	Elements []RichTextInline `json:"elements"`
}

// RichTextElementType returns "rich_text_quote".
func (e RichTextQuote) RichTextElementType() string { return RichTextTypeQuote }

// MarshalJSON ensures "type": "rich_text_quote" is always emitted.
func (e RichTextQuote) MarshalJSON() ([]byte, error) {
	type alias RichTextQuote
	a := alias(e)
	if a.Type == "" {
		a.Type = RichTextTypeQuote
	}
	return json.Marshal(a)
}

// RawRichTextElement preserves unrecognized rich_text sub-elements during JSON round-trips.
type RawRichTextElement struct {
	Type string
	Raw  json.RawMessage
}

// RichTextElementType returns the preserved element type.
func (e RawRichTextElement) RichTextElementType() string { return e.Type }

// MarshalJSON emits the preserved raw JSON.
func (e RawRichTextElement) MarshalJSON() ([]byte, error) {
	if len(e.Raw) == 0 {
		return []byte("{}"), nil
	}
	return e.Raw, nil
}

// RichTextBlock is a Block Kit "rich_text" container block.
type RichTextBlock struct {
	Type     string            `json:"type"`
	BlockID  string            `json:"block_id,omitempty"`
	Elements []RichTextElement `json:"elements"`
}

// BlockType returns "rich_text".
func (b RichTextBlock) BlockType() string { return BlockTypeRichText }

// MarshalJSON ensures "type": "rich_text" is always emitted.
func (b RichTextBlock) MarshalJSON() ([]byte, error) {
	type alias struct {
		Type     string            `json:"type"`
		BlockID  string            `json:"block_id,omitempty"`
		Elements []RichTextElement `json:"elements"`
	}
	t := b.Type
	if t == "" {
		t = BlockTypeRichText
	}
	return json.Marshal(alias{
		Type:     t,
		BlockID:  b.BlockID,
		Elements: b.Elements,
	})
}

// UnmarshalJSON decodes RichTextBlock elements into typed RichTextElement structs.
func (b *RichTextBlock) UnmarshalJSON(data []byte) error {
	var raw struct {
		Type     string            `json:"type"`
		BlockID  string            `json:"block_id,omitempty"`
		Elements []json.RawMessage `json:"elements"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	b.Type = raw.Type
	if b.Type == "" {
		b.Type = BlockTypeRichText
	}
	b.BlockID = raw.BlockID
	if len(raw.Elements) == 0 {
		b.Elements = nil
		return nil
	}
	elems := make([]RichTextElement, 0, len(raw.Elements))
	for _, item := range raw.Elements {
		var hdr struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(item, &hdr); err != nil {
			return err
		}
		switch hdr.Type {
		case RichTextTypeSection:
			var el RichTextSection
			if err := json.Unmarshal(item, &el); err != nil {
				return err
			}
			elems = append(elems, el)
		case RichTextTypePreformatted:
			var el RichTextPreformatted
			if err := json.Unmarshal(item, &el); err != nil {
				return err
			}
			elems = append(elems, el)
		case RichTextTypeQuote:
			var el RichTextQuote
			if err := json.Unmarshal(item, &el); err != nil {
				return err
			}
			elems = append(elems, el)
		default:
			cp := make(json.RawMessage, len(item))
			copy(cp, item)
			elems = append(elems, RawRichTextElement{Type: hdr.Type, Raw: cp})
		}
	}
	b.Elements = elems
	return nil
}

// RawBlock preserves unrecognized Block Kit blocks during JSON round-trips.
type RawBlock struct {
	Type string
	Raw  json.RawMessage
}

// BlockType returns the preserved block type.
func (b RawBlock) BlockType() string { return b.Type }

// MarshalJSON emits the preserved raw JSON.
func (b RawBlock) MarshalJSON() ([]byte, error) {
	if len(b.Raw) == 0 {
		return []byte("{}"), nil
	}
	return b.Raw, nil
}

// UnmarshalBlock decodes a single JSON Block Kit object into its concrete Block struct.
func UnmarshalBlock(data []byte) (Block, error) {
	var hdr struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &hdr); err != nil {
		return nil, err
	}
	switch hdr.Type {
	case BlockTypeHeader:
		var b HeaderBlock
		if err := json.Unmarshal(data, &b); err != nil {
			return nil, err
		}
		return b, nil
	case BlockTypeSection:
		var b SectionBlock
		if err := json.Unmarshal(data, &b); err != nil {
			return nil, err
		}
		return b, nil
	case BlockTypeDivider:
		var b DividerBlock
		if err := json.Unmarshal(data, &b); err != nil {
			return nil, err
		}
		return b, nil
	case BlockTypeContext:
		var b ContextBlock
		if err := json.Unmarshal(data, &b); err != nil {
			return nil, err
		}
		return b, nil
	case BlockTypeImage:
		var b ImageBlock
		if err := json.Unmarshal(data, &b); err != nil {
			return nil, err
		}
		return b, nil
	case BlockTypeActions:
		var b ActionsBlock
		if err := json.Unmarshal(data, &b); err != nil {
			return nil, err
		}
		return b, nil
	case BlockTypeRichText:
		var b RichTextBlock
		if err := json.Unmarshal(data, &b); err != nil {
			return nil, err
		}
		return b, nil
	default:
		cp := make(json.RawMessage, len(data))
		copy(cp, data)
		return RawBlock{Type: hdr.Type, Raw: cp}, nil
	}
}

// UnmarshalBlocks decodes a slice of raw JSON block objects into typed Blocks.
func UnmarshalBlocks(raw []json.RawMessage) ([]Block, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]Block, 0, len(raw))
	for i, item := range raw {
		b, err := UnmarshalBlock(item)
		if err != nil {
			return nil, fmt.Errorf("block[%d]: %w", i, err)
		}
		out = append(out, b)
	}
	return out, nil
}

// Attachment represents a legacy Slack secondary attachment used to draw a
// dynamic VGA-colored vertical sidebar around nested Block Kit blocks.
type Attachment struct {
	Color      string  `json:"color,omitempty"`
	Fallback   string  `json:"fallback,omitempty"`
	Blocks     []Block `json:"blocks,omitempty"`
	AuthorName string  `json:"author_name,omitempty"`
	Title      string  `json:"title,omitempty"`
	Text       string  `json:"text,omitempty"`
	Footer     string  `json:"footer,omitempty"`
}

// UnmarshalJSON decodes an Attachment including its nested typed Block slice.
func (a *Attachment) UnmarshalJSON(data []byte) error {
	var raw struct {
		Color      string            `json:"color,omitempty"`
		Fallback   string            `json:"fallback,omitempty"`
		Blocks     []json.RawMessage `json:"blocks,omitempty"`
		AuthorName string            `json:"author_name,omitempty"`
		Title      string            `json:"title,omitempty"`
		Text       string            `json:"text,omitempty"`
		Footer     string            `json:"footer,omitempty"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	blocks, err := UnmarshalBlocks(raw.Blocks)
	if err != nil {
		return err
	}
	a.Color = raw.Color
	a.Fallback = raw.Fallback
	a.Blocks = blocks
	a.AuthorName = raw.AuthorName
	a.Title = raw.Title
	a.Text = raw.Text
	a.Footer = raw.Footer
	return nil
}

// MessagePayload represents a Slack chat.postMessage or Incoming Webhook JSON payload.
type MessagePayload struct {
	Channel     string       `json:"channel,omitempty"`
	ThreadTS    string       `json:"thread_ts,omitempty"`
	Text        string       `json:"text,omitempty"`
	Blocks      []Block      `json:"blocks,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
	Username    string       `json:"username,omitempty"`
	IconEmoji   string       `json:"icon_emoji,omitempty"`
	IconURL     string       `json:"icon_url,omitempty"`
	UnfurlLinks *bool        `json:"unfurl_links,omitempty"`
	UnfurlMedia *bool        `json:"unfurl_media,omitempty"`
	Mrkdwn      *bool        `json:"mrkdwn,omitempty"`
}

// UnmarshalJSON decodes a MessagePayload including its typed Block slice.
func (p *MessagePayload) UnmarshalJSON(data []byte) error {
	var raw struct {
		Channel     string            `json:"channel,omitempty"`
		ThreadTS    string            `json:"thread_ts,omitempty"`
		Text        string            `json:"text,omitempty"`
		Blocks      []json.RawMessage `json:"blocks,omitempty"`
		Attachments []Attachment      `json:"attachments,omitempty"`
		Username    string            `json:"username,omitempty"`
		IconEmoji   string            `json:"icon_emoji,omitempty"`
		IconURL     string            `json:"icon_url,omitempty"`
		UnfurlLinks *bool             `json:"unfurl_links,omitempty"`
		UnfurlMedia *bool             `json:"unfurl_media,omitempty"`
		Mrkdwn      *bool             `json:"mrkdwn,omitempty"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	blocks, err := UnmarshalBlocks(raw.Blocks)
	if err != nil {
		return err
	}
	p.Channel = raw.Channel
	p.ThreadTS = raw.ThreadTS
	p.Text = raw.Text
	p.Blocks = blocks
	p.Attachments = raw.Attachments
	p.Username = raw.Username
	p.IconEmoji = raw.IconEmoji
	p.IconURL = raw.IconURL
	p.UnfurlLinks = raw.UnfurlLinks
	p.UnfurlMedia = raw.UnfurlMedia
	p.Mrkdwn = raw.Mrkdwn
	return nil
}

// ModalView represents a Slack views.open / views.update modal surface payload.
// Modal titles, close labels, and submit labels are capped at 24 chars, and up
// to 100 blocks are allowed.
type ModalView struct {
	Type            string      `json:"type"`
	CallbackID      string      `json:"callback_id,omitempty"`
	ExternalID      string      `json:"external_id,omitempty"`
	Title           *TextObject `json:"title"`
	Submit          *TextObject `json:"submit,omitempty"`
	Close           *TextObject `json:"close,omitempty"`
	PrivateMetadata string      `json:"private_metadata,omitempty"`
	Blocks          []Block     `json:"blocks"`
	ClearOnClose    bool        `json:"clear_on_close,omitempty"`
	NotifyOnClose   bool        `json:"notify_on_close,omitempty"`
}

// MarshalJSON ensures "type": "modal" is always emitted.
func (v ModalView) MarshalJSON() ([]byte, error) {
	type alias ModalView
	a := alias(v)
	if a.Type == "" {
		a.Type = "modal"
	}
	return json.Marshal(a)
}

// UnmarshalJSON decodes a ModalView including its typed Block slice.
func (v *ModalView) UnmarshalJSON(data []byte) error {
	var raw struct {
		Type            string            `json:"type"`
		CallbackID      string            `json:"callback_id,omitempty"`
		ExternalID      string            `json:"external_id,omitempty"`
		Title           *TextObject       `json:"title"`
		Submit          *TextObject       `json:"submit,omitempty"`
		Close           *TextObject       `json:"close,omitempty"`
		PrivateMetadata string            `json:"private_metadata,omitempty"`
		Blocks          []json.RawMessage `json:"blocks"`
		ClearOnClose    bool              `json:"clear_on_close,omitempty"`
		NotifyOnClose   bool              `json:"notify_on_close,omitempty"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	blocks, err := UnmarshalBlocks(raw.Blocks)
	if err != nil {
		return err
	}
	v.Type = raw.Type
	if v.Type == "" {
		v.Type = "modal"
	}
	v.CallbackID = raw.CallbackID
	v.ExternalID = raw.ExternalID
	v.Title = raw.Title
	v.Submit = raw.Submit
	v.Close = raw.Close
	v.PrivateMetadata = raw.PrivateMetadata
	v.Blocks = blocks
	v.ClearOnClose = raw.ClearOnClose
	v.NotifyOnClose = raw.NotifyOnClose
	return nil
}

// TagSpec defines a custom metadata tag pill for MessageOptions.
type TagSpec struct {
	Text  string
	Color string
}

// MessageOptions configures BuildTextMessage, BuildCardMessage, and BuildMediaBlocks.
type MessageOptions struct {
	Channel         string
	ThreadTS        string
	Title           string
	Author          string
	Group           string
	Font            string
	Date            string
	Footer          string
	FallbackText    string
	AccentColor     string // Optional "#RRGGBB" override for canvas.DominantColorHex()
	Username        string // Optional persona override (chat:write.customize)
	IconEmoji       string // Optional persona emoji (chat:write.customize)
	IconURL         string // Optional persona icon URL (chat:write.customize)
	Border          *int   // Optional rich_text_preformatted border (0 or 1)
	OmitColorSwatch bool   // If true, suppresses the dominant hex color swatch in tag bars
	MediaFormat     string // Optional badge label for BuildMediaBlocks (e.g. "PNG", "BLINK GIF")
	ExtraTags       []TagSpec
	MaxBlocks       int // Optional custom cap <= MaxBlocksPerMessage
}

// MenuMode selects the layout style for interactive Slack BBS menus.
type MenuMode string

const (
	// MenuModeFullScreen renders a full-screen menu PNG/GIF image block followed
	// by native Slack Block Kit actions buttons.
	MenuModeFullScreen MenuMode = "fullscreen"

	// MenuModeHybrid renders an optional compact ANSI banner image block paired
	// with rich_text_preformatted and/or section text body and native actions buttons.
	MenuModeHybrid MenuMode = "hybrid"
)

// MenuItem represents a single interactive BBS menu choice rendered as a button.
type MenuItem struct {
	Key         string // Hotkey prefix (e.g. "M" -> "[M] Message Bases")
	Label       string // Option label
	Description string // Optional description (shown in hybrid section body if enabled)
	ActionID    string // Unique Slack action_id (auto-generated and deduplicated if empty)
	Value       string // Action value delivered on click (defaults to Key or Label)
	URL         string // Optional link button URL
	Style       string // "", "primary", or "danger"
	Selected    bool   // Highlights the button with "primary" style when Style is empty
}

// MenuOptions configures BuildMenuMessage and BuildModalView.
type MenuOptions struct {
	Mode MenuMode

	// Routing / persona overrides (BuildMenuMessage).
	Channel   string
	ThreadTS  string
	Username  string
	IconEmoji string
	IconURL   string

	// Title / chrome.
	Title        string
	Subtitle     string
	FallbackText string
	AccentColor  string // Optional "#RRGGBB" to wrap BuildMenuMessage in a colored Attachment sidebar
	Footer       string

	// Image block configuration (full-screen PNG/GIF or hybrid banner).
	// ImageURL and SlackFileID/SlackFileURL are strictly mutually exclusive.
	ImageURL     string
	SlackFileID  string
	SlackFileURL string
	ImageAltText string
	ImageTitle   string

	// Hybrid mode text body.
	BodyText    string   // Literal UTF-8 monospace body wrapped in rich_text_preformatted (ANSI stripped)
	SectionText string   // Optional mrkdwn section text body
	BodyFields  []string // Optional section mrkdwn fields (max 10)
	UseSection  bool     // In hybrid mode, render item descriptions in a section block when SectionText is empty

	// Interactive hotkey buttons.
	Items           []MenuItem
	SelectedIndex   *int   // Optional 0-based index highlighted with "primary" button style
	ButtonsPerBlock int    // Buttons per actions block (clamped to 1..25; default 25)
	ActionIDPrefix  string // Prefix for generated action_ids (default "bbs_menu")

	// Modal options (BuildModalView).
	CallbackID      string
	ExternalID      string
	PrivateMetadata string
	CloseText       string // Default "Close" (<= 24 chars)
	SubmitText      string // Optional submit label (<= 24 chars)
	ClearOnClose    bool
	NotifyOnClose   bool
}

// DryRunStep describes a single HTTP API request that would be executed during delivery.
type DryRunStep struct {
	Step        int               `json:"step"`
	Description string            `json:"description"`
	Method      string            `json:"method"`
	URL         string            `json:"url"`
	ContentType string            `json:"content_type"`
	Headers     map[string]string `json:"headers,omitempty"`
	FormParams  map[string]string `json:"form_params,omitempty"`
	BodyBytes   int               `json:"body_bytes,omitempty"`
	JSONPayload any               `json:"json_payload,omitempty"`
}

// DryRunPlan captures the exact Slack API steps and JSON payloads for offline
// CLI --dry-run inspection without performing any network calls.
type DryRunPlan struct {
	Target   string       `json:"target"`
	Mode     string       `json:"mode"`
	Steps    []DryRunStep `json:"steps"`
	Warnings []string     `json:"warnings,omitempty"`
}

// JSON returns the indented JSON representation of the DryRunPlan without HTML
// escaping so placeholders like <SLACK_TOKEN> and CP437/ASCII text stay readable.
func (p *DryRunPlan) JSON() ([]byte, error) {
	if p == nil {
		return []byte("null"), nil
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(p); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// DryRunOptions configures BuildDryRunPlan.
type DryRunOptions struct {
	BaseURL    string
	WebhookURL string
	ChannelID  string
	TriggerID  string
	Payload    *MessagePayload
	Upload     *UploadRequest
	Modal      *ModalView
	Warnings   []string
}

func utf16RuneLen(r rune) int {
	if r >= 0x10000 && r <= 0x10FFFF {
		return 2
	}
	return 1
}

// slackCharLen returns the UTF-16 code-unit length of s, matching JavaScript
// and Slack's character counting (equals rune count for all BMP/CP437 glyphs).
func slackCharLen(s string) int {
	n := 0
	for _, r := range s {
		n += utf16RuneLen(r)
	}
	return n
}

// truncateSlackChars safely truncates s on rune boundaries so its Slack
// character length does not exceed maxChars. If truncated and maxChars >= 1,
// an ellipsis ("…") is appended when addEllipsis is true.
func truncateSlackChars(s string, maxChars int, addEllipsis bool) (string, bool) {
	if maxChars <= 0 {
		return "", s != ""
	}
	if slackCharLen(s) <= maxChars {
		return s, false
	}
	limit := maxChars
	suffix := ""
	if addEllipsis && maxChars >= 1 {
		limit = maxChars - 1
		suffix = "…"
	}
	var b strings.Builder
	used := 0
	for _, r := range s {
		rl := utf16RuneLen(r)
		if used+rl > limit {
			break
		}
		b.WriteRune(r)
		used += rl
	}
	b.WriteString(suffix)
	return b.String(), true
}

// ValidateMessagePayload checks a MessagePayload against documented Slack Block
// Kit and attachment hard limits.
func ValidateMessagePayload(p *MessagePayload) error {
	if p == nil {
		return fmt.Errorf("%w: payload is nil", ErrInvalidPayload)
	}
	if slackCharLen(p.Text) > MaxMessageTextChars {
		return fmt.Errorf("%w: top-level text exceeds %d chars", ErrInvalidPayload, MaxMessageTextChars)
	}
	if len(p.Attachments) > MaxAttachmentsPerMessage {
		return fmt.Errorf("%w: attachments count %d exceeds max %d", ErrInvalidPayload, len(p.Attachments), MaxAttachmentsPerMessage)
	}
	if err := ValidateBlocks(p.Blocks, MaxBlocksPerMessage); err != nil {
		return err
	}
	for i, att := range p.Attachments {
		if err := ValidateBlocks(att.Blocks, MaxBlocksPerMessage); err != nil {
			return fmt.Errorf("attachment[%d]: %w", i, err)
		}
	}
	return nil
}

// ValidateModalView checks a ModalView against Slack's modal surface hard limits
// (24-char title/close/submit, 100-block cap, and block-level constraints).
func ValidateModalView(v *ModalView) error {
	if v == nil {
		return fmt.Errorf("%w: modal view is nil", ErrInvalidPayload)
	}
	if v.Type != "" && v.Type != "modal" {
		return fmt.Errorf("%w: modal type must be %q, got %q", ErrInvalidPayload, "modal", v.Type)
	}
	if v.Title == nil || v.Title.Type != TextTypePlain || slackCharLen(v.Title.Text) == 0 {
		return fmt.Errorf("%w: modal title must be non-empty plain_text", ErrInvalidPayload)
	}
	if slackCharLen(v.Title.Text) > MaxModalTitleChars {
		return fmt.Errorf("%w: modal title exceeds %d chars", ErrInvalidPayload, MaxModalTitleChars)
	}
	if v.Close != nil {
		if v.Close.Type != TextTypePlain || slackCharLen(v.Close.Text) == 0 || slackCharLen(v.Close.Text) > MaxModalTitleChars {
			return fmt.Errorf("%w: modal close must be plain_text within 1..%d chars", ErrInvalidPayload, MaxModalTitleChars)
		}
	}
	if v.Submit != nil {
		if v.Submit.Type != TextTypePlain || slackCharLen(v.Submit.Text) == 0 || slackCharLen(v.Submit.Text) > MaxModalTitleChars {
			return fmt.Errorf("%w: modal submit must be plain_text within 1..%d chars", ErrInvalidPayload, MaxModalTitleChars)
		}
	}
	if slackCharLen(v.CallbackID) > MaxCallbackIDChars {
		return fmt.Errorf("%w: modal callback_id exceeds %d chars", ErrInvalidPayload, MaxCallbackIDChars)
	}
	if slackCharLen(v.PrivateMetadata) > MaxModalPrivateMetadata {
		return fmt.Errorf("%w: modal private_metadata exceeds %d chars", ErrInvalidPayload, MaxModalPrivateMetadata)
	}
	return ValidateBlocks(v.Blocks, MaxBlocksPerModal)
}

// ValidateBlocks checks a slice of Block Kit blocks against Slack's hard caps
// (block count, header length, preformatted/section text length, context count,
// actions element count, unique action_ids, image source exclusivity, and tag colors).
func ValidateBlocks(blocks []Block, maxBlocks int) error {
	if maxBlocks <= 0 {
		maxBlocks = MaxBlocksPerMessage
	}
	if len(blocks) > maxBlocks {
		return fmt.Errorf("%w: block count %d exceeds max %d", ErrInvalidPayload, len(blocks), maxBlocks)
	}
	seenActionIDs := make(map[string]struct{})
	seenBlockIDs := make(map[string]struct{})

	checkBlockID := func(id string) error {
		if id == "" {
			return nil
		}
		if slackCharLen(id) > MaxBlockIDChars {
			return fmt.Errorf("%w: block_id exceeds %d chars", ErrInvalidPayload, MaxBlockIDChars)
		}
		if _, dup := seenBlockIDs[id]; dup {
			return fmt.Errorf("%w: duplicate block_id %q", ErrInvalidPayload, id)
		}
		seenBlockIDs[id] = struct{}{}
		return nil
	}

	for i, blk := range blocks {
		if blk == nil {
			return fmt.Errorf("%w: block[%d] is nil", ErrInvalidPayload, i)
		}
		switch b := blk.(type) {
		case HeaderBlock:
			if err := validateHeaderBlock(b, checkBlockID); err != nil {
				return fmt.Errorf("block[%d] (header): %w", i, err)
			}
		case *HeaderBlock:
			if b == nil {
				return fmt.Errorf("%w: block[%d] is nil *HeaderBlock", ErrInvalidPayload, i)
			}
			if err := validateHeaderBlock(*b, checkBlockID); err != nil {
				return fmt.Errorf("block[%d] (header): %w", i, err)
			}
		case SectionBlock:
			if err := validateSectionBlock(b, checkBlockID); err != nil {
				return fmt.Errorf("block[%d] (section): %w", i, err)
			}
		case *SectionBlock:
			if b == nil {
				return fmt.Errorf("%w: block[%d] is nil *SectionBlock", ErrInvalidPayload, i)
			}
			if err := validateSectionBlock(*b, checkBlockID); err != nil {
				return fmt.Errorf("block[%d] (section): %w", i, err)
			}
		case DividerBlock:
			if err := checkBlockID(b.BlockID); err != nil {
				return fmt.Errorf("block[%d] (divider): %w", i, err)
			}
		case *DividerBlock:
			if b == nil {
				return fmt.Errorf("%w: block[%d] is nil *DividerBlock", ErrInvalidPayload, i)
			}
			if err := checkBlockID(b.BlockID); err != nil {
				return fmt.Errorf("block[%d] (divider): %w", i, err)
			}
		case ContextBlock:
			if err := validateContextBlock(b, checkBlockID); err != nil {
				return fmt.Errorf("block[%d] (context): %w", i, err)
			}
		case *ContextBlock:
			if b == nil {
				return fmt.Errorf("%w: block[%d] is nil *ContextBlock", ErrInvalidPayload, i)
			}
			if err := validateContextBlock(*b, checkBlockID); err != nil {
				return fmt.Errorf("block[%d] (context): %w", i, err)
			}
		case ImageBlock:
			if err := validateImageBlock(b, checkBlockID); err != nil {
				return fmt.Errorf("block[%d] (image): %w", i, err)
			}
		case *ImageBlock:
			if b == nil {
				return fmt.Errorf("%w: block[%d] is nil *ImageBlock", ErrInvalidPayload, i)
			}
			if err := validateImageBlock(*b, checkBlockID); err != nil {
				return fmt.Errorf("block[%d] (image): %w", i, err)
			}
		case ActionsBlock:
			if err := validateActionsBlock(b, checkBlockID, seenActionIDs); err != nil {
				return fmt.Errorf("block[%d] (actions): %w", i, err)
			}
		case *ActionsBlock:
			if b == nil {
				return fmt.Errorf("%w: block[%d] is nil *ActionsBlock", ErrInvalidPayload, i)
			}
			if err := validateActionsBlock(*b, checkBlockID, seenActionIDs); err != nil {
				return fmt.Errorf("block[%d] (actions): %w", i, err)
			}
		case RichTextBlock:
			if err := validateRichTextBlock(b, checkBlockID); err != nil {
				return fmt.Errorf("block[%d] (rich_text): %w", i, err)
			}
		case *RichTextBlock:
			if b == nil {
				return fmt.Errorf("%w: block[%d] is nil *RichTextBlock", ErrInvalidPayload, i)
			}
			if err := validateRichTextBlock(*b, checkBlockID); err != nil {
				return fmt.Errorf("block[%d] (rich_text): %w", i, err)
			}
		}
	}
	return nil
}

func validateHeaderBlock(b HeaderBlock, checkBlockID func(string) error) error {
	if err := checkBlockID(b.BlockID); err != nil {
		return err
	}
	if b.Text == nil || b.Text.Type != TextTypePlain {
		return fmt.Errorf("%w: header text must be plain_text", ErrInvalidPayload)
	}
	n := slackCharLen(b.Text.Text)
	if n == 0 || n > MaxHeaderChars {
		return fmt.Errorf("%w: header text length %d must be in 1..%d", ErrInvalidPayload, n, MaxHeaderChars)
	}
	return nil
}

func validateSectionBlock(b SectionBlock, checkBlockID func(string) error) error {
	if err := checkBlockID(b.BlockID); err != nil {
		return err
	}
	if b.Text == nil && len(b.Fields) == 0 {
		return fmt.Errorf("%w: section must have text or fields", ErrInvalidPayload)
	}
	if b.Text != nil {
		n := slackCharLen(b.Text.Text)
		if n == 0 || n > MaxSectionTextChars {
			return fmt.Errorf("%w: section text length %d must be in 1..%d", ErrInvalidPayload, n, MaxSectionTextChars)
		}
	}
	if len(b.Fields) > MaxSectionFields {
		return fmt.Errorf("%w: section fields count %d exceeds max %d", ErrInvalidPayload, len(b.Fields), MaxSectionFields)
	}
	for i, f := range b.Fields {
		if f == nil || slackCharLen(f.Text) == 0 || slackCharLen(f.Text) > MaxSectionFieldChars {
			return fmt.Errorf("%w: section field[%d] text length must be in 1..%d", ErrInvalidPayload, i, MaxSectionFieldChars)
		}
	}
	return nil
}

func validateContextBlock(b ContextBlock, checkBlockID func(string) error) error {
	if err := checkBlockID(b.BlockID); err != nil {
		return err
	}
	if len(b.Elements) == 0 || len(b.Elements) > MaxContextElements {
		return fmt.Errorf("%w: context elements count %d must be in 1..%d", ErrInvalidPayload, len(b.Elements), MaxContextElements)
	}
	return nil
}

func validateImageBlock(b ImageBlock, checkBlockID func(string) error) error {
	if err := checkBlockID(b.BlockID); err != nil {
		return err
	}
	hasURL := b.ImageURL != ""
	hasFile := b.SlackFile != nil
	if hasURL == hasFile {
		return fmt.Errorf("%w: image block must set exactly one of image_url or slack_file", ErrInvalidPayload)
	}
	if hasURL && slackCharLen(b.ImageURL) > MaxImageURLChars {
		return fmt.Errorf("%w: image_url exceeds %d chars", ErrInvalidPayload, MaxImageURLChars)
	}
	if hasFile {
		hasID := b.SlackFile.ID != ""
		hasFileURL := b.SlackFile.URL != ""
		if hasID == hasFileURL {
			return fmt.Errorf("%w: slack_file must set exactly one of id or url", ErrInvalidPayload)
		}
	}
	altLen := slackCharLen(b.AltText)
	if altLen == 0 || altLen > MaxImageAltTextChars {
		return fmt.Errorf("%w: image alt_text length %d must be in 1..%d", ErrInvalidPayload, altLen, MaxImageAltTextChars)
	}
	if b.Title != nil {
		if b.Title.Type != TextTypePlain || slackCharLen(b.Title.Text) > MaxImageTitleChars {
			return fmt.Errorf("%w: image title must be plain_text <= %d chars", ErrInvalidPayload, MaxImageTitleChars)
		}
	}
	return nil
}

func validateActionsBlock(b ActionsBlock, checkBlockID func(string) error, seenActionIDs map[string]struct{}) error {
	if err := checkBlockID(b.BlockID); err != nil {
		return err
	}
	if len(b.Elements) == 0 || len(b.Elements) > MaxActionsElements {
		return fmt.Errorf("%w: actions elements count %d must be in 1..%d", ErrInvalidPayload, len(b.Elements), MaxActionsElements)
	}
	for i, btn := range b.Elements {
		if btn.Text == nil || btn.Text.Type != TextTypePlain {
			return fmt.Errorf("%w: button[%d] text must be plain_text", ErrInvalidPayload, i)
		}
		tl := slackCharLen(btn.Text.Text)
		if tl == 0 || tl > MaxButtonTextChars {
			return fmt.Errorf("%w: button[%d] text length %d must be in 1..%d", ErrInvalidPayload, i, tl, MaxButtonTextChars)
		}
		if btn.ActionID == "" || slackCharLen(btn.ActionID) > MaxActionIDChars {
			return fmt.Errorf("%w: button[%d] action_id length must be in 1..%d", ErrInvalidPayload, i, MaxActionIDChars)
		}
		if _, dup := seenActionIDs[btn.ActionID]; dup {
			return fmt.Errorf("%w: duplicate button action_id %q", ErrInvalidPayload, btn.ActionID)
		}
		seenActionIDs[btn.ActionID] = struct{}{}
		if slackCharLen(btn.Value) > MaxButtonValueChars {
			return fmt.Errorf("%w: button[%d] value exceeds %d chars", ErrInvalidPayload, i, MaxButtonValueChars)
		}
		if btn.Style != "" && btn.Style != ButtonStylePrimary && btn.Style != ButtonStyleDanger {
			return fmt.Errorf("%w: button[%d] invalid style %q", ErrInvalidPayload, i, btn.Style)
		}
	}
	return nil
}

func validateRichTextBlock(b RichTextBlock, checkBlockID func(string) error) error {
	if err := checkBlockID(b.BlockID); err != nil {
		return err
	}
	if len(b.Elements) == 0 {
		return fmt.Errorf("%w: rich_text block must have at least one element", ErrInvalidPayload)
	}
	for i, el := range b.Elements {
		switch e := el.(type) {
		case RichTextPreformatted:
			if err := validatePreformatted(e); err != nil {
				return fmt.Errorf("element[%d]: %w", i, err)
			}
		case *RichTextPreformatted:
			if e == nil {
				return fmt.Errorf("%w: element[%d] is nil", ErrInvalidPayload, i)
			}
			if err := validatePreformatted(*e); err != nil {
				return fmt.Errorf("element[%d]: %w", i, err)
			}
		case RichTextSection:
			if err := validateInlineTags(e.Elements); err != nil {
				return fmt.Errorf("element[%d]: %w", i, err)
			}
		case *RichTextSection:
			if e == nil {
				return fmt.Errorf("%w: element[%d] is nil", ErrInvalidPayload, i)
			}
			if err := validateInlineTags(e.Elements); err != nil {
				return fmt.Errorf("element[%d]: %w", i, err)
			}
		case RichTextQuote:
			if err := validateInlineTags(e.Elements); err != nil {
				return fmt.Errorf("element[%d]: %w", i, err)
			}
		case *RichTextQuote:
			if e == nil {
				return fmt.Errorf("%w: element[%d] is nil", ErrInvalidPayload, i)
			}
			if err := validateInlineTags(e.Elements); err != nil {
				return fmt.Errorf("element[%d]: %w", i, err)
			}
		}
	}
	return nil
}

func validatePreformatted(p RichTextPreformatted) error {
	if len(p.Elements) == 0 {
		return fmt.Errorf("%w: rich_text_preformatted must contain at least one element", ErrInvalidPayload)
	}
	total := 0
	for _, in := range p.Elements {
		total += slackCharLen(in.Text)
	}
	if total > MaxPreformattedChars {
		return fmt.Errorf("%w: rich_text_preformatted length %d exceeds max %d", ErrInvalidPayload, total, MaxPreformattedChars)
	}
	if p.Border != nil && *p.Border != 0 && *p.Border != 1 {
		return fmt.Errorf("%w: rich_text_preformatted border must be 0 or 1", ErrInvalidPayload)
	}
	return nil
}

func validateInlineTags(inlines []RichTextInline) error {
	for i, in := range inlines {
		if in.Type == InlineTypeTag && in.Color != "" && !IsValidTagColor(in.Color) {
			return fmt.Errorf("%w: inline[%d] invalid tag color %q", ErrInvalidPayload, i, in.Color)
		}
	}
	return nil
}
