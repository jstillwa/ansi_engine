package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/bbs"
	"github.com/jstillwa/ansi_engine/pkg/mattermost"
	"github.com/jstillwa/ansi_engine/pkg/render"
	"github.com/jstillwa/ansi_engine/pkg/slack"
)

type menuServerConfig struct {
	tree    *menuTreeSpec
	baseURL string
	pngOpts render.PNGOptions
	mode    string
}

type cachedMenuPNG struct {
	data []byte
	etag string
}

type menuServer struct {
	tree    *menuTreeSpec
	baseURL string
	pngOpts render.PNGOptions
	mode    string
	mux     *http.ServeMux

	cacheMu sync.RWMutex
	cache   map[string]cachedMenuPNG
	rev     atomic.Uint64
}

func newMenuServer(cfg menuServerConfig) (*menuServer, error) {
	if cfg.tree == nil || len(cfg.tree.Screens) == 0 {
		return nil, fmt.Errorf("menu spec has no screens")
	}
	mode := strings.ToLower(strings.TrimSpace(cfg.mode))
	if mode == "" {
		mode = "full"
	}
	if mode != "full" && mode != "hybrid" {
		return nil, fmt.Errorf("unknown serve-menu --mode %q (want full or hybrid)", cfg.mode)
	}

	s := &menuServer{
		tree:    cfg.tree,
		baseURL: strings.TrimRight(strings.TrimSpace(cfg.baseURL), "/"),
		pngOpts: cfg.pngOpts,
		mode:    mode,
		cache:   make(map[string]cachedMenuPNG),
	}
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("/", s.handleIndex)
	s.mux.HandleFunc("/menu.png", s.handleMenuPNG)
	s.mux.HandleFunc("/api/menu", s.handleAPIMenu)
	s.mux.HandleFunc("/slack/actions", s.handleSlackActions)
	s.mux.HandleFunc("/mattermost/actions", s.handleMattermostActions)
	return s, nil
}

func (s *menuServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *menuServer) effectiveBaseURL(r *http.Request) string {
	if s.baseURL != "" {
		return s.baseURL
	}
	if r != nil && r.Host != "" {
		scheme := "http"
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		return scheme + "://" + r.Host
	}
	return "http://localhost:8080"
}

func (s *menuServer) resolveScreenWithSelection(screenID string, sel *int) (string, menuScreenSpec, error) {
	id, scr, err := s.tree.resolveScreen(screenID)
	if err != nil {
		return "", menuScreenSpec{}, err
	}
	if sel != nil {
		v := *sel
		if v < -1 {
			v = -1
		}
		if len(scr.Items) == 0 {
			v = -1
		} else if v >= len(scr.Items) {
			v = len(scr.Items) - 1
		}
		scr.Selected = &v
	}
	return id, scr, nil
}

func (s *menuServer) composeScreenCanvas(scr menuScreenSpec) (*ansi.Canvas, error) {
	bbsSpec, err := scr.toBBSMenuSpec()
	if err != nil {
		return nil, err
	}
	return bbs.ComposeMenu(bbsSpec)
}

func (s *menuServer) renderCachedPNG(screenID string, sel int, bannerOnly bool) (cachedMenuPNG, error) {
	key := fmt.Sprintf("%s|%d|%v", screenID, sel, bannerOnly)
	s.cacheMu.RLock()
	if entry, ok := s.cache[key]; ok {
		s.cacheMu.RUnlock()
		return entry, nil
	}
	s.cacheMu.RUnlock()

	selCopy := sel
	_, scr, err := s.resolveScreenWithSelection(screenID, &selCopy)
	if err != nil {
		return cachedMenuPNG{}, err
	}

	var c *ansi.Canvas
	if bannerOnly && strings.TrimSpace(scr.Banner) != "" {
		theme, tErr := bbs.ThemeNamed(scr.Theme)
		if tErr != nil {
			theme = bbs.DefaultTheme()
		}
		c, err = bbs.ComposeBanner(scr.Banner, scr.BannerFont, scr.Width, theme)
	} else {
		c, err = s.composeScreenCanvas(scr)
	}
	if err != nil {
		return cachedMenuPNG{}, err
	}

	pngBytes, _, err := render.RenderPNG(c, s.pngOpts)
	if err != nil {
		return cachedMenuPNG{}, err
	}
	sum := sha256.Sum256(pngBytes)
	entry := cachedMenuPNG{
		data: pngBytes,
		etag: `"` + hex.EncodeToString(sum[:12]) + `"`,
	}

	s.cacheMu.Lock()
	s.cache[key] = entry
	s.cacheMu.Unlock()
	return entry, nil
}

func (s *menuServer) handleMenuPNG(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	screenParam := strings.TrimSpace(q.Get("screen"))
	var selPtr *int
	if selStr := strings.TrimSpace(q.Get("selected")); selStr != "" {
		v, err := strconv.Atoi(selStr)
		if err != nil {
			http.Error(w, "invalid selected query parameter", http.StatusBadRequest)
			return
		}
		selPtr = &v
	}
	bannerOnly := q.Get("banner") == "1" || strings.EqualFold(q.Get("banner"), "true")

	id, scr, err := s.resolveScreenWithSelection(screenParam, selPtr)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	entry, err := s.renderCachedPNG(id, scr.selectedIndex(), bannerOnly)
	if err != nil {
		http.Error(w, "render menu PNG failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("ETag", entry.etag)

	if inm := strings.TrimSpace(r.Header.Get("If-None-Match")); inm != "" && inm == entry.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	w.Header().Set("Content-Length", strconv.Itoa(len(entry.data)))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write(entry.data)
	}
}

type menuTransitionResult struct {
	screenID   string
	screen     menuScreenSpec
	selected   int
	statusNote string
}

// applyAction computes the updated BBS menu screen & lightbar selection from an
// interactive button click (Slack or Mattermost).
func (s *menuServer) applyAction(curScreen string, clickedIdx *int, target, key, value string) (menuTransitionResult, error) {
	if curScreen == "" {
		curScreen = s.tree.DefaultScreen
	}
	curID, curScr, err := s.resolveScreenWithSelection(curScreen, nil)
	if err != nil {
		// Fall back gracefully to default screen if caller sent stale screen name.
		curID, curScr, err = s.resolveScreenWithSelection(s.tree.DefaultScreen, nil)
		if err != nil {
			return menuTransitionResult{}, err
		}
	}

	// Match clicked item on current screen to discover target / status message.
	var matchedItem *menuItemSpec
	matchedIdx := -1
	if clickedIdx != nil && *clickedIdx >= 0 && *clickedIdx < len(curScr.Items) {
		it := curScr.Items[*clickedIdx]
		matchedItem = &it
		matchedIdx = *clickedIdx
	} else {
		for i, it := range curScr.Items {
			if (key != "" && strings.EqualFold(it.Key, key)) ||
				(value != "" && (strings.EqualFold(it.Value, value) || strings.EqualFold(it.Key, value) || strings.EqualFold(it.Target, value))) ||
				(target != "" && strings.EqualFold(it.Target, target)) {
				itCopy := it
				matchedItem = &itCopy
				matchedIdx = i
				break
			}
		}
	}

	if target == "" && matchedItem != nil {
		target = matchedItem.Target
	}
	if target == "" && value != "" {
		if _, ok := s.tree.Screens[value]; ok {
			target = value
		}
	}

	// Navigate to target screen if it exists in the menu tree.
	if target != "" {
		if _, ok := s.tree.Screens[target]; ok {
			nextSel := 0
			if target == curID && clickedIdx != nil {
				nextSel = *clickedIdx
			}
			nextID, nextScr, err := s.resolveScreenWithSelection(target, &nextSel)
			if err != nil {
				return menuTransitionResult{}, err
			}
			note := fmt.Sprintf("Navigated to %s", nextScr.Title)
			if matchedItem != nil && matchedItem.Status != "" {
				note = matchedItem.Status
			}
			return menuTransitionResult{
				screenID:   nextID,
				screen:     nextScr,
				selected:   nextScr.selectedIndex(),
				statusNote: note,
			}, nil
		}
	}

	// Leaf action on current screen: highlight clicked item and return status message.
	nextSel := curScr.selectedIndex()
	if matchedIdx >= 0 {
		nextSel = matchedIdx
	} else if clickedIdx != nil {
		nextSel = *clickedIdx
	}
	nextID, nextScr, err := s.resolveScreenWithSelection(curID, &nextSel)
	if err != nil {
		return menuTransitionResult{}, err
	}
	note := ""
	if matchedItem != nil {
		if matchedItem.Status != "" {
			note = matchedItem.Status
		} else {
			note = fmt.Sprintf("Activated [%s] %s", matchedItem.Key, matchedItem.Label)
		}
	}
	return menuTransitionResult{
		screenID:   nextID,
		screen:     nextScr,
		selected:   nextScr.selectedIndex(),
		statusNote: note,
	}, nil
}

type slackActionEnvelope struct {
	Type    string `json:"type"`
	Actions []struct {
		ActionID string `json:"action_id"`
		Value    string `json:"value"`
	} `json:"actions"`
	// Direct JSON fallback fields:
	Screen   string `json:"screen"`
	Selected *int   `json:"selected"`
	Target   string `json:"target"`
	Key      string `json:"key"`
	Value    string `json:"value"`
	ActionID string `json:"action_id"`
}

func (s *menuServer) handleSlackActions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "read request body failed", http.StatusBadRequest)
		return
	}

	var jsonBody []byte
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(ct, "application/x-www-form-urlencoded") || strings.HasPrefix(strings.TrimSpace(string(body)), "payload=") {
		vals, err := url.ParseQuery(string(body))
		if err != nil {
			http.Error(w, "invalid form payload", http.StatusBadRequest)
			return
		}
		p := vals.Get("payload")
		if p == "" {
			http.Error(w, "missing Slack 'payload' form field", http.StatusBadRequest)
			return
		}
		jsonBody = []byte(p)
	} else {
		jsonBody = body
	}

	var env slackActionEnvelope
	if err := json.Unmarshal(jsonBody, &env); err != nil {
		http.Error(w, "invalid Slack action JSON: "+err.Error(), http.StatusBadRequest)
		return
	}

	curScreen := env.Screen
	clickedIdx := env.Selected
	target := env.Target
	key := env.Key
	rawVal := env.Value

	if len(env.Actions) > 0 {
		rawVal = env.Actions[0].Value
		var valObj slackMenuActionValue
		if err := json.Unmarshal([]byte(rawVal), &valObj); err == nil && (valObj.Screen != "" || valObj.Target != "" || valObj.Key != "" || valObj.Value != "") {
			if valObj.Screen != "" {
				curScreen = valObj.Screen
			}
			selCopy := valObj.Selected
			clickedIdx = &selCopy
			if valObj.Target != "" {
				target = valObj.Target
			}
			if valObj.Key != "" {
				key = valObj.Key
			}
			if valObj.Value != "" {
				rawVal = valObj.Value
			}
		} else if parts := strings.Split(rawVal, ":"); len(parts) == 3 {
			curScreen = parts[0]
			if idx, pErr := strconv.Atoi(parts[1]); pErr == nil {
				clickedIdx = &idx
			}
			target = parts[2]
		}
	}

	res, err := s.applyAction(curScreen, clickedIdx, target, key, rawVal)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	canvas, err := s.composeScreenCanvas(res.screen)
	if err != nil {
		http.Error(w, "compose menu failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	rev := s.rev.Add(1)
	base := s.effectiveBaseURL(r)
	imgURL := fmt.Sprintf("%s/menu.png?screen=%s&selected=%d&v=%d", base, url.QueryEscape(res.screenID), res.selected, rev)
	if s.mode == "hybrid" {
		imgURL += "&banner=1"
	}

	slackOpts, _, err := buildSlackMenuOptions(res.screen, canvas, s.mode, imgURL, "", "", res.statusNote)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	payload, err := slack.BuildMenuMessage(slackOpts)
	if err != nil {
		http.Error(w, "build Slack response failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	writeHTTPJSON(w, http.StatusOK, payload)
}

type mmActionRequest struct {
	UserID    string         `json:"user_id"`
	PostID    string         `json:"post_id"`
	ChannelID string         `json:"channel_id"`
	Context   map[string]any `json:"context"`
}

func (s *menuServer) handleMattermostActions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "read request body failed", http.StatusBadRequest)
		return
	}

	var req mmActionRequest
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "invalid Mattermost action JSON: "+err.Error(), http.StatusBadRequest)
		return
	}

	curScreen := ctxString(req.Context, "screen")
	target := ctxString(req.Context, "target")
	key := ctxString(req.Context, "key")
	val := ctxString(req.Context, "value")
	clickedIdx := ctxIntPtr(req.Context, "selected")
	if clickedIdx == nil {
		clickedIdx = ctxIntPtr(req.Context, "index")
	}

	res, err := s.applyAction(curScreen, clickedIdx, target, key, val)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	canvas, err := s.composeScreenCanvas(res.screen)
	if err != nil {
		http.Error(w, "compose menu failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	rev := s.rev.Add(1)
	base := s.effectiveBaseURL(r)
	imgURL := fmt.Sprintf("%s/menu.png?screen=%s&selected=%d&v=%d", base, url.QueryEscape(res.screenID), res.selected, rev)
	if s.mode == "hybrid" {
		imgURL += "&banner=1"
	}
	callbackURL := base + "/mattermost/actions"

	ephemeral := ""
	if target == "" || res.screenID == curScreen {
		ephemeral = res.statusNote
	}

	mmOpts, _, err := buildMattermostMenuOptions(res.screen, canvas, s.mode, imgURL, callbackURL, "", ephemeral)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	updateResp, err := mattermost.BuildActionUpdateResponse(mmOpts)
	if err != nil {
		http.Error(w, "build Mattermost update response failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	writeHTTPJSON(w, http.StatusOK, updateResp)
}

type apiMenuState struct {
	Screen        string         `json:"screen"`
	DefaultScreen string         `json:"default_screen"`
	Title         string         `json:"title"`
	Subtitle      string         `json:"subtitle,omitempty"`
	Footer        string         `json:"footer,omitempty"`
	Theme         string         `json:"theme,omitempty"`
	Selected      int            `json:"selected"`
	PNGURL        string         `json:"png_url"`
	Screens       []string       `json:"screens"`
	Items         []menuItemSpec `json:"items"`
}

func (s *menuServer) handleAPIMenu(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	screenParam := strings.TrimSpace(q.Get("screen"))
	var selPtr *int
	if selStr := strings.TrimSpace(q.Get("selected")); selStr != "" {
		if v, err := strconv.Atoi(selStr); err == nil {
			selPtr = &v
		}
	}
	id, scr, err := s.resolveScreenWithSelection(screenParam, selPtr)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	sel := scr.selectedIndex()
	state := apiMenuState{
		Screen:        id,
		DefaultScreen: s.tree.DefaultScreen,
		Title:         scr.Title,
		Subtitle:      bbs.StripMarkup(scr.Subtitle, bbs.DefaultMarkupOptions()),
		Footer:        scr.Footer,
		Theme:         scr.Theme,
		Selected:      sel,
		PNGURL:        fmt.Sprintf("/menu.png?screen=%s&selected=%d", url.QueryEscape(id), sel),
		Screens:       s.tree.screenIDs(),
		Items:         scr.Items,
	}
	writeHTTPJSON(w, http.StatusOK, state)
}

type demoPageData struct {
	Title         string
	DefaultScreen string
	Screens       []string
	InitialJSON   template.JS
}

var demoPageTmpl = template.Must(template.New("demo").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} — ansi_engine BBS CRT Menu</title>
<style>
  :root {
    --bg: #07090e;
    --panel: #10141f;
    --border: #25324a;
    --accent: #55ffff;
    --accent2: #ffff55;
    --text: #d7e2f5;
    --muted: #7f91b0;
  }
  * { box-sizing: border-box; }
  body {
    margin: 0;
    padding: 24px 16px 40px;
    background: radial-gradient(circle at top, #121829 0%, var(--bg) 65%);
    color: var(--text);
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    min-height: 100vh;
  }
  .wrap {
    max-width: 980px;
    margin: 0 auto;
  }
  header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    margin-bottom: 18px;
    padding-bottom: 12px;
    border-bottom: 1px solid var(--border);
  }
  h1 {
    margin: 0;
    font-size: 16px;
    letter-spacing: 0.06em;
    color: var(--accent);
  }
  .badge {
    font-size: 12px;
    color: var(--accent2);
    background: #172038;
    border: 1px solid #2b3c61;
    padding: 4px 10px;
    border-radius: 4px;
  }
  .bezel {
    background: #000;
    border: 2px solid #2a3954;
    border-radius: 10px;
    padding: 14px;
    box-shadow: 0 18px 50px rgba(0, 0, 0, 0.7), inset 0 0 0 1px rgba(85, 255, 255, 0.14);
    text-align: center;
  }
  #crt-screen {
    display: block;
    margin: 0 auto;
    max-width: 100%;
    height: auto;
    image-rendering: pixelated;
    image-rendering: crisp-edges;
    border-radius: 4px;
  }
  .status-bar {
    margin-top: 12px;
    padding: 8px 12px;
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: 6px;
    font-size: 13px;
    color: var(--accent2);
    display: flex;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 8px;
  }
  .status-hint { color: var(--muted); font-size: 12px; }
  .controls {
    margin-top: 16px;
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    justify-content: center;
  }
  button.hotkey {
    font-family: inherit;
    font-size: 13px;
    padding: 9px 14px;
    border-radius: 6px;
    border: 1px solid #304469;
    background: #131b2e;
    color: var(--text);
    cursor: pointer;
    transition: transform 0.06s ease, border-color 0.12s ease, background 0.12s ease;
  }
  button.hotkey:hover {
    border-color: var(--accent);
    background: #1b2844;
  }
  button.hotkey.active {
    border-color: var(--accent2);
    background: #0e387a;
    color: #fff;
    box-shadow: 0 0 0 1px rgba(255, 255, 85, 0.35);
  }
  button.hotkey .k {
    color: var(--accent2);
    font-weight: 700;
    margin-right: 6px;
  }
  .screens-bar {
    margin-top: 14px;
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    justify-content: center;
    align-items: center;
    font-size: 12px;
    color: var(--muted);
  }
  button.screen-tab {
    font-family: inherit;
    font-size: 12px;
    padding: 4px 10px;
    border-radius: 4px;
    border: 1px solid var(--border);
    background: transparent;
    color: var(--muted);
    cursor: pointer;
  }
  button.screen-tab.current {
    border-color: var(--accent);
    color: var(--accent);
    background: rgba(85, 255, 255, 0.08);
  }
  details.inspector {
    margin-top: 20px;
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 10px 14px;
  }
  details.inspector summary {
    cursor: pointer;
    font-size: 13px;
    color: var(--accent);
    user-select: none;
  }
  .inspector-tabs {
    margin-top: 10px;
    display: flex;
    gap: 8px;
  }
  pre#webhook-json {
    margin: 10px 0 0;
    padding: 12px;
    background: #080b12;
    border: 1px solid #1e283b;
    border-radius: 6px;
    font-size: 11px;
    max-height: 300px;
    overflow: auto;
    color: #9ce6ff;
    white-space: pre;
  }
</style>
</head>
<body>
<div class="wrap">
  <header>
    <h1>▓▒░ {{.Title}} // INTERACTIVE CRT MENU ░▒▓</h1>
    <span class="badge" id="screen-badge">SCREEN: {{.DefaultScreen}}</span>
  </header>

  <div class="bezel">
    <img id="crt-screen" alt="Live ANSI BBS Menu Screen" src="/menu.png?screen={{.DefaultScreen}}&selected=0">
  </div>

  <div class="status-bar">
    <span id="status-msg">Ready. Press a hotkey or click a button below.</span>
    <span class="status-hint">Keys: [Hotkeys] · [↑/↓/←/→] Move Lightbar · [Enter] Activate · [Esc] Main Menu</span>
  </div>

  <div class="controls" id="controls"></div>

  <div class="screens-bar" id="screens-bar"></div>

  <details class="inspector">
    <summary>Live Slack / Mattermost Webhook Response Inspector</summary>
    <div class="inspector-tabs">
      <button type="button" class="screen-tab current" id="tab-slack">POST /slack/actions</button>
      <button type="button" class="screen-tab" id="tab-mm">POST /mattermost/actions</button>
    </div>
    <pre id="webhook-json">Click any menu button or press a hotkey to inspect the live Slack Block Kit or Mattermost single-round-trip redraw JSON.</pre>
  </details>
</div>

<script>
(function () {
  let state = {{.InitialJSON}};
  let inspectMode = 'slack';
  const imgEl = document.getElementById('crt-screen');
  const controlsEl = document.getElementById('controls');
  const screensEl = document.getElementById('screens-bar');
  const statusEl = document.getElementById('status-msg');
  const badgeEl = document.getElementById('screen-badge');
  const jsonEl = document.getElementById('webhook-json');
  const tabSlack = document.getElementById('tab-slack');
  const tabMM = document.getElementById('tab-mm');

  tabSlack.onclick = function () { inspectMode = 'slack'; tabSlack.classList.add('current'); tabMM.classList.remove('current'); };
  tabMM.onclick = function () { inspectMode = 'mattermost'; tabMM.classList.add('current'); tabSlack.classList.remove('current'); };

  function renderUI() {
    badgeEl.textContent = 'SCREEN: ' + state.screen.toUpperCase() + (state.theme ? ' · ' + state.theme : '');
    imgEl.src = '/menu.png?screen=' + encodeURIComponent(state.screen) + '&selected=' + state.selected;

    controlsEl.innerHTML = '';
    (state.items || []).forEach(function (item, idx) {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'hotkey' + (idx === state.selected ? ' active' : '');
      const kSpan = document.createElement('span');
      kSpan.className = 'k';
      kSpan.textContent = '[' + item.key + ']';
      btn.appendChild(kSpan);
      btn.appendChild(document.createTextNode(item.label));
      if (item.description) btn.title = item.description;
      btn.onclick = function () { activateItem(idx); };
      controlsEl.appendChild(btn);
    });

    screensEl.innerHTML = '<span>Screens:</span>';
    (state.screens || []).forEach(function (sid) {
      const b = document.createElement('button');
      b.type = 'button';
      b.className = 'screen-tab' + (sid === state.screen ? ' current' : '');
      b.textContent = sid;
      b.onclick = function () { loadScreen(sid, 0, 'Switched to screen: ' + sid); };
      screensEl.appendChild(b);
    });
  }

  async function loadScreen(screenId, selectedIdx, note) {
    const resp = await fetch('/api/menu?screen=' + encodeURIComponent(screenId) + '&selected=' + selectedIdx);
    if (!resp.ok) return;
    state = await resp.json();
    if (note) statusEl.textContent = note;
    renderUI();
  }

  async function activateItem(idx) {
    const item = (state.items || [])[idx];
    if (!item) return;

    // Exercise the live Slack or Mattermost webhook endpoint so the inspector shows real output.
    try {
      if (inspectMode === 'slack') {
        const payload = {
          type: 'block_actions',
          actions: [{
            action_id: item.action_id || ('bbs_' + state.screen + '_' + idx),
            value: JSON.stringify({ screen: state.screen, selected: idx, target: item.target || '', key: item.key, value: item.value || '' })
          }]
        };
        const r = await fetch('/slack/actions', {
          method: 'POST',
          headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
          body: 'payload=' + encodeURIComponent(JSON.stringify(payload))
        });
        jsonEl.textContent = JSON.stringify(await r.json(), null, 2);
      } else {
        const r = await fetch('/mattermost/actions', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            context: { screen: state.screen, selected: idx, target: item.target || '', key: item.key, value: item.value || '' }
          })
        });
        jsonEl.textContent = JSON.stringify(await r.json(), null, 2);
      }
    } catch (err) {
      jsonEl.textContent = 'Webhook preview error: ' + err;
    }

    if (item.target && (state.screens || []).indexOf(item.target) >= 0) {
      await loadScreen(item.target, 0, item.status || ('Entered ' + item.label + ' [' + item.target + ']'));
    } else {
      state.selected = idx;
      statusEl.textContent = item.status || ('► Activated [' + item.key + '] ' + item.label);
      renderUI();
    }
  }

  document.addEventListener('keydown', function (e) {
    if (e.metaKey || e.ctrlKey || e.altKey) return;
    const items = state.items || [];
    if (e.key === 'Escape' || e.key === 'Backspace') {
      if (state.screen !== state.default_screen) {
        e.preventDefault();
        loadScreen(state.default_screen, 0, 'Returned to Main Menu');
      }
      return;
    }
    if (e.key === 'ArrowDown' || e.key === 'ArrowRight') {
      if (items.length > 0) {
        e.preventDefault();
        state.selected = (state.selected + 1) % items.length;
        statusEl.textContent = 'Highlighted [' + items[state.selected].key + '] ' + items[state.selected].label;
        renderUI();
      }
      return;
    }
    if (e.key === 'ArrowUp' || e.key === 'ArrowLeft') {
      if (items.length > 0) {
        e.preventDefault();
        state.selected = (state.selected - 1 + items.length) % items.length;
        statusEl.textContent = 'Highlighted [' + items[state.selected].key + '] ' + items[state.selected].label;
        renderUI();
      }
      return;
    }
    if (e.key === 'Enter') {
      if (state.selected >= 0 && state.selected < items.length) {
        e.preventDefault();
        activateItem(state.selected);
      }
      return;
    }
    if (e.key.length === 1) {
      const k = e.key.toUpperCase();
      for (let i = 0; i < items.length; i++) {
        if ((items[i].key || '').toUpperCase() === k) {
          e.preventDefault();
          activateItem(i);
          return;
        }
      }
    }
  });

  renderUI();
})();
</script>
</body>
</html>
`))

func (s *menuServer) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id, scr, err := s.resolveScreenWithSelection(s.tree.DefaultScreen, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	sel := scr.selectedIndex()
	initState := apiMenuState{
		Screen:        id,
		DefaultScreen: s.tree.DefaultScreen,
		Title:         scr.Title,
		Subtitle:      bbs.StripMarkup(scr.Subtitle, bbs.DefaultMarkupOptions()),
		Footer:        scr.Footer,
		Theme:         scr.Theme,
		Selected:      sel,
		PNGURL:        fmt.Sprintf("/menu.png?screen=%s&selected=%d", url.QueryEscape(id), sel),
		Screens:       s.tree.screenIDs(),
		Items:         scr.Items,
	}
	rawJSON, err := json.Marshal(initState)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	pageTitle := s.tree.Title
	if pageTitle == "" {
		pageTitle = scr.Title
	}
	if pageTitle == "" {
		pageTitle = "ANSI ENGINE BBS"
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = demoPageTmpl.Execute(w, demoPageData{
		Title:         pageTitle,
		DefaultScreen: id,
		Screens:       s.tree.screenIDs(),
		InitialJSON:   template.JS(rawJSON),
	})
}

func writeHTTPJSON(w http.ResponseWriter, status int, v any) {
	out, err := marshalPrettyJSON(v)
	if err != nil {
		http.Error(w, "encode JSON failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(out)
}

func ctxString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		return strconv.Itoa(int(t))
	default:
		return strings.TrimSpace(fmt.Sprint(t))
	}
}

func ctxIntPtr(m map[string]any, key string) *int {
	if m == nil {
		return nil
	}
	v, ok := m[key]
	if !ok || v == nil {
		return nil
	}
	switch t := v.(type) {
	case float64:
		i := int(t)
		return &i
	case int:
		i := t
		return &i
	case string:
		if i, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return &i
		}
	}
	return nil
}

func cmdServeMenu(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var (
		addr     string
		specPath string
		baseURL  string
		mode     string
		pngFlags pngRenderFlags
	)

	fs := newFlagSet("serve-menu", stderr, `Usage:
  ansi-engine serve-menu [flags]

Runs a zero-dependency local HTTP server for interactive ANSI BBS menus:
  GET  /                                     Local dark-mode CRT interactive demo (keyboard + click)
  GET  /menu.png?screen=<id>&selected=<idx>  Live rendered ANSI menu PNG (ETag + Cache-Control)
  POST /slack/actions                        Slack block_actions handler (form payload={...} or JSON)
  POST /mattermost/actions                   Mattermost single-round-trip interactive redraw handler

Flags:
`)
	fs.StringVar(&addr, "addr", ":8080", "HTTP listen address")
	fs.StringVar(&specPath, "spec", "examples/bbs_menu.json", "path to JSON menu tree spec")
	fs.StringVar(&baseURL, "base-url", "http://localhost:8080", "public base URL used in Slack/Mattermost image_url and callbacks")
	fs.StringVar(&mode, "mode", "full", "Slack/Mattermost menu mode: full|hybrid")
	registerPNGFlags(fs, &pngFlags)

	if err := parseFlagsInterspersed(fs, args); err != nil {
		if isHelpErr(err) {
			return exitOK
		}
		return exitUsage
	}

	tree, err := loadMenuTree(specPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitErr
	}

	visited := visitedFlags(fs)
	pngOpts := buildPNGOptions(pngFlags, visited)

	handler, err := newMenuServer(menuServerConfig{
		tree:    tree,
		baseURL: baseURL,
		pngOpts: pngOpts,
		mode:    mode,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitUsage
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		fmt.Fprintf(stdout, "ansi-engine BBS Menu Server listening on %s\n", addr)
		fmt.Fprintf(stdout, "  Browser demo:       %s/\n", strings.TrimRight(baseURL, "/"))
		fmt.Fprintf(stdout, "  Menu PNG endpoint:  %s/menu.png?screen=%s&selected=0\n", strings.TrimRight(baseURL, "/"), tree.DefaultScreen)
		fmt.Fprintf(stdout, "  Slack actions:      %s/slack/actions\n", strings.TrimRight(baseURL, "/"))
		fmt.Fprintf(stdout, "  Mattermost actions: %s/mattermost/actions\n", strings.TrimRight(baseURL, "/"))
		fmt.Fprintf(stdout, "  Loaded screens:     %s\n", strings.Join(tree.screenIDs(), ", "))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			fmt.Fprintf(stderr, "error: HTTP server: %v\n", err)
			return exitErr
		}
		return exitOK
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
		return exitOK
	}
}
