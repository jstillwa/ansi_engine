package main

import (
	"bytes"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/jstillwa/ansi_engine/pkg/mattermost"
	"github.com/jstillwa/ansi_engine/pkg/render"
	"github.com/jstillwa/ansi_engine/pkg/slack"
)

func newTestMenuServer(t *testing.T) *menuServer {
	t.Helper()
	tree, err := loadMenuTree(examplePath(t, "bbs_menu.json"))
	if err != nil {
		t.Fatalf("load bbs_menu.json: %v", err)
	}
	pngOpts := render.DefaultPNGOptions()
	pngOpts.Scale = 1 // fast in tests
	srv, err := newMenuServer(menuServerConfig{
		tree:    tree,
		baseURL: "http://bbs.local:8080",
		pngOpts: pngOpts,
		mode:    "full",
	})
	if err != nil {
		t.Fatalf("newMenuServer: %v", err)
	}
	return srv
}

func TestServeMenuIndexHTML(t *testing.T) {
	srv := newTestMenuServer(t)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "CYBERNET BBS") || !strings.Contains(body, "/menu.png") || !strings.Contains(body, "keydown") {
		t.Fatalf("unexpected HTML demo body")
	}
	// Verify zero external CDN links.
	if strings.Contains(body, "https://") || strings.Contains(body, "http://cdn") {
		t.Errorf("HTML demo should contain zero external CDN URLs")
	}
}

func TestServeMenuPNGAndETag(t *testing.T) {
	srv := newTestMenuServer(t)

	// 1. Initial GET returns valid PNG + ETag + Cache-Control
	req := httptest.NewRequest(http.MethodGet, "/menu.png?screen=main&selected=0", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /menu.png status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Errorf("Content-Type = %q, want image/png", ct)
	}
	etag0 := rec.Header().Get("ETag")
	if etag0 == "" {
		t.Fatalf("missing ETag header")
	}
	if _, err := png.Decode(bytes.NewReader(rec.Body.Bytes())); err != nil {
		t.Fatalf("decode /menu.png response: %v", err)
	}

	// 2. Conditional GET with matching ETag returns 304 Not Modified
	req304 := httptest.NewRequest(http.MethodGet, "/menu.png?screen=main&selected=0", nil)
	req304.Header.Set("If-None-Match", etag0)
	rec304 := httptest.NewRecorder()
	srv.ServeHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Errorf("expected 304 Not Modified, got %d", rec304.Code)
	}

	// 3. Moving lightbar to selected=1 yields a different PNG & ETag
	req1 := httptest.NewRequest(http.MethodGet, "/menu.png?screen=main&selected=1", nil)
	rec1 := httptest.NewRecorder()
	srv.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("GET selected=1 status = %d", rec1.Code)
	}
	if etag1 := rec1.Header().Get("ETag"); etag1 == "" || etag1 == etag0 {
		t.Errorf("expected distinct ETag for selected=1, got %q (same as %q)", etag1, etag0)
	}

	// 4. Unknown screen -> 404; bad selected -> 400
	rec404 := httptest.NewRecorder()
	srv.ServeHTTP(rec404, httptest.NewRequest(http.MethodGet, "/menu.png?screen=no_such_screen", nil))
	if rec404.Code != http.StatusNotFound {
		t.Errorf("expected 404 for unknown screen, got %d", rec404.Code)
	}

	rec400 := httptest.NewRecorder()
	srv.ServeHTTP(rec400, httptest.NewRequest(http.MethodGet, "/menu.png?screen=main&selected=notanint", nil))
	if rec400.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for invalid selected, got %d", rec400.Code)
	}
}

func TestServeMenuSlackActions(t *testing.T) {
	srv := newTestMenuServer(t)

	// 1. Standard Slack application/x-www-form-urlencoded payload={...} navigating main -> messages
	actionVal, _ := json.Marshal(slackMenuActionValue{
		Screen:   "main",
		Selected: 0,
		Target:   "messages",
		Key:      "M",
		Value:    "messages",
	})
	slackPayload, _ := json.Marshal(map[string]any{
		"type": "block_actions",
		"actions": []map[string]any{
			{"action_id": "nav_messages", "value": string(actionVal)},
		},
	})
	form := url.Values{}
	form.Set("payload", string(slackPayload))

	req := httptest.NewRequest(http.MethodPost, "/slack/actions", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST /slack/actions form status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var msg slack.MessagePayload
	if err := json.Unmarshal(rec.Body.Bytes(), &msg); err != nil {
		t.Fatalf("unmarshal Slack MessagePayload: %v\n%s", err, rec.Body.String())
	}
	if err := slack.ValidateMessagePayload(&msg); err != nil {
		t.Fatalf("Slack MessagePayload failed validation: %v", err)
	}
	if !strings.Contains(rec.Body.String(), "screen=messages") {
		t.Errorf("expected response to navigate to screen=messages, got:\n%s", rec.Body.String())
	}

	// 2. Direct JSON POST clicking leaf item on doors (item 1 = TradeWars 2002)
	leafReqBody := `{"screen":"doors","selected":1,"key":"2","value":"tw2002"}`
	req2 := httptest.NewRequest(http.MethodPost, "/slack/actions", strings.NewReader(leafReqBody))
	req2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	srv.ServeHTTP(rec2, req2)

	if rec2.Code != http.StatusOK {
		t.Fatalf("POST /slack/actions json status = %d, body = %s", rec2.Code, rec2.Body.String())
	}
	var msg2 slack.MessagePayload
	if err := json.Unmarshal(rec2.Body.Bytes(), &msg2); err != nil {
		t.Fatalf("unmarshal leaf Slack MessagePayload: %v", err)
	}
	if err := slack.ValidateMessagePayload(&msg2); err != nil {
		t.Fatalf("leaf Slack MessagePayload invalid: %v", err)
	}
	if len(msg2.Attachments) != 1 {
		t.Fatalf("expected 1 attachment, got %d", len(msg2.Attachments))
	}
	var foundImgURL string
	var foundPrimary bool
	var foundFooter bool
	for _, blk := range msg2.Attachments[0].Blocks {
		switch b := blk.(type) {
		case slack.ImageBlock:
			foundImgURL = b.ImageURL
		case slack.ActionsBlock:
			if len(b.Elements) > 1 && b.Elements[1].Style == slack.ButtonStylePrimary {
				foundPrimary = true
			}
		case slack.ContextBlock:
			for _, el := range b.Elements {
				if strings.Contains(el.Text, "TradeWars 2002") {
					foundFooter = true
				}
			}
		}
	}
	if !strings.Contains(foundImgURL, "screen=doors&selected=1") {
		t.Errorf("expected image_url containing screen=doors&selected=1, got %q", foundImgURL)
	}
	if !foundPrimary {
		t.Errorf("expected button index 1 to have primary style")
	}
	if !foundFooter {
		t.Errorf("expected status footer mentioning TradeWars 2002")
	}
}

func TestServeMenuHybridBannerPNG(t *testing.T) {
	tree, err := loadMenuTree(examplePath(t, "bbs_menu.json"))
	if err != nil {
		t.Fatalf("load bbs_menu.json: %v", err)
	}
	pngOpts := render.DefaultPNGOptions()
	pngOpts.Scale = 1
	srv, err := newMenuServer(menuServerConfig{
		tree:    tree,
		baseURL: "http://bbs.local:8080",
		pngOpts: pngOpts,
		mode:    "hybrid",
	})
	if err != nil {
		t.Fatalf("newMenuServer hybrid: %v", err)
	}

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/menu.png?screen=main&banner=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET banner PNG status = %d", rec.Code)
	}
	if _, err := png.Decode(bytes.NewReader(rec.Body.Bytes())); err != nil {
		t.Fatalf("decode banner PNG: %v", err)
	}

	mmBody := `{"context":{"screen":"main","selected":0,"target":"messages"}}`
	rec2 := httptest.NewRecorder()
	srv.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, "/mattermost/actions", strings.NewReader(mmBody)))
	if rec2.Code != http.StatusOK {
		t.Fatalf("hybrid mattermost action status = %d", rec2.Code)
	}
	var upd mattermost.ActionUpdateResponse
	if err := json.Unmarshal(rec2.Body.Bytes(), &upd); err != nil {
		t.Fatalf("unmarshal hybrid update: %v", err)
	}
	att := upd.Update.Props.Attachments[0]
	if !strings.Contains(att.ImageURL, "banner=1") || !strings.Contains(att.Text, "```ascii") {
		t.Errorf("expected hybrid banner=1 image_url and ```ascii body, got url=%q text=%q", att.ImageURL, att.Text)
	}
}

func TestServeMenuMattermostActions(t *testing.T) {
	srv := newTestMenuServer(t)

	// 1. Navigate main -> doors via Mattermost interactive action JSON
	mmBody := `{"user_id":"u1","post_id":"p1","context":{"screen":"main","selected":2,"target":"doors","key":"D"}}`
	req := httptest.NewRequest(http.MethodPost, "/mattermost/actions", strings.NewReader(mmBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST /mattermost/actions status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var upd mattermost.ActionUpdateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &upd); err != nil {
		t.Fatalf("unmarshal ActionUpdateResponse: %v\n%s", err, rec.Body.String())
	}
	if upd.Update == nil || upd.Update.Props == nil || len(upd.Update.Props.Attachments) != 1 {
		t.Fatalf("expected update.props.attachments[0], got %+v", upd)
	}
	att := upd.Update.Props.Attachments[0]
	if !strings.Contains(att.ImageURL, "http://bbs.local:8080/menu.png?screen=doors&selected=0") {
		t.Errorf("unexpected updated image_url: %q", att.ImageURL)
	}
	if len(att.Actions) != 5 {
		t.Errorf("doors actions = %d, want 5", len(att.Actions))
	}
	if att.Actions[0].Integration == nil || att.Actions[0].Integration.URL != "http://bbs.local:8080/mattermost/actions" {
		t.Errorf("unexpected integration url: %+v", att.Actions[0].Integration)
	}

	// 2. Leaf item on doors returns updated highlight + ephemeral_text
	leafBody := `{"user_id":"u1","post_id":"p1","context":{"screen":"doors","selected":0,"key":"1","value":"lord"}}`
	req2 := httptest.NewRequest(http.MethodPost, "/mattermost/actions", strings.NewReader(leafBody))
	req2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	srv.ServeHTTP(rec2, req2)

	if rec2.Code != http.StatusOK {
		t.Fatalf("POST /mattermost/actions leaf status = %d", rec2.Code)
	}
	var upd2 mattermost.ActionUpdateResponse
	if err := json.Unmarshal(rec2.Body.Bytes(), &upd2); err != nil {
		t.Fatalf("unmarshal leaf response: %v", err)
	}
	if !strings.Contains(upd2.EphemeralText, "LORD") {
		t.Errorf("expected ephemeral_text mentioning LORD, got %q", upd2.EphemeralText)
	}
}

func TestServeMenuAPIMenu(t *testing.T) {
	srv := newTestMenuServer(t)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/menu?screen=files&selected=2", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/menu status = %d", rec.Code)
	}
	var st apiMenuState
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("unmarshal apiMenuState: %v", err)
	}
	if st.Screen != "files" || st.Selected != 2 || len(st.Items) != 5 || len(st.Screens) != 5 {
		t.Errorf("unexpected /api/menu state: %+v", st)
	}
}
