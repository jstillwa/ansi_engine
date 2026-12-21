package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strings"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/bbs"
	"github.com/jstillwa/ansi_engine/pkg/mattermost"
	"github.com/jstillwa/ansi_engine/pkg/render"
	"github.com/jstillwa/ansi_engine/pkg/slack"
)

// menuItemSpec models one interactive BBS menu item in JSON menu specs.
type menuItemSpec struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	ActionID    string `json:"action_id,omitempty"`
	Value       string `json:"value,omitempty"`
	Target      string `json:"target,omitempty"`
	Style       string `json:"style,omitempty"`
	Status      string `json:"status,omitempty"`
}

// menuScreenSpec models one CRT screen inside a single- or multi-screen menu JSON.
type menuScreenSpec struct {
	ID         string         `json:"id,omitempty"`
	Title      string         `json:"title,omitempty"`
	Subtitle   string         `json:"subtitle,omitempty"`
	Banner     string         `json:"banner,omitempty"`
	BannerFont string         `json:"banner_font,omitempty"`
	Theme      string         `json:"theme,omitempty"`
	Frame      string         `json:"frame,omitempty"`
	Shadow     *bool          `json:"shadow,omitempty"`
	Width      int            `json:"width,omitempty"`
	Columns    int            `json:"columns,omitempty"`
	Selected   *int           `json:"selected,omitempty"`
	Prompt     string         `json:"prompt,omitempty"`
	Footer     string         `json:"footer,omitempty"`
	Author     string         `json:"author,omitempty"`
	Group      string         `json:"group,omitempty"`
	Items      []menuItemSpec `json:"items,omitempty"`
}

// menuTreeSpec models a multi-screen (or flat single-screen) BBS menu JSON file.
type menuTreeSpec struct {
	Title         string                    `json:"title,omitempty"`
	Author        string                    `json:"author,omitempty"`
	Group         string                    `json:"group,omitempty"`
	DefaultScreen string                    `json:"default_screen,omitempty"`
	Theme         string                    `json:"theme,omitempty"`
	Frame         string                    `json:"frame,omitempty"`
	Shadow        *bool                     `json:"shadow,omitempty"`
	Width         int                       `json:"width,omitempty"`
	Columns       int                       `json:"columns,omitempty"`
	Screens       map[string]menuScreenSpec `json:"screens,omitempty"`

	// Single-screen fallback fields when "screens" is omitted.
	Subtitle   string         `json:"subtitle,omitempty"`
	Banner     string         `json:"banner,omitempty"`
	BannerFont string         `json:"banner_font,omitempty"`
	Selected   *int           `json:"selected,omitempty"`
	Prompt     string         `json:"prompt,omitempty"`
	Footer     string         `json:"footer,omitempty"`
	Items      []menuItemSpec `json:"items,omitempty"`
}

func loadMenuTree(path string) (*menuTreeSpec, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read menu spec %s: %w", path, err)
	}
	return parseMenuTree(raw)
}

func parseMenuTree(raw []byte) (*menuTreeSpec, error) {
	var tree menuTreeSpec
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil, fmt.Errorf("parse menu JSON: %w", err)
	}
	if len(tree.Screens) == 0 {
		// Promote flat single-screen JSON into a one-screen tree.
		id := tree.DefaultScreen
		if id == "" {
			id = "main"
		}
		tree.DefaultScreen = id
		tree.Screens = map[string]menuScreenSpec{
			id: {
				ID:         id,
				Title:      tree.Title,
				Subtitle:   tree.Subtitle,
				Banner:     tree.Banner,
				BannerFont: tree.BannerFont,
				Theme:      tree.Theme,
				Frame:      tree.Frame,
				Shadow:     tree.Shadow,
				Width:      tree.Width,
				Columns:    tree.Columns,
				Selected:   tree.Selected,
				Prompt:     tree.Prompt,
				Footer:     tree.Footer,
				Author:     tree.Author,
				Group:      tree.Group,
				Items:      tree.Items,
			},
		}
	} else {
		if tree.DefaultScreen == "" {
			if _, ok := tree.Screens["main"]; ok {
				tree.DefaultScreen = "main"
			} else {
				ids := tree.screenIDs()
				tree.DefaultScreen = ids[0]
			}
		}
		if _, ok := tree.Screens[tree.DefaultScreen]; !ok {
			return nil, fmt.Errorf("default_screen %q not found in screens (available: %s)",
				tree.DefaultScreen, strings.Join(tree.screenIDs(), ", "))
		}
	}
	return &tree, nil
}

func (t *menuTreeSpec) screenIDs() []string {
	ids := make([]string, 0, len(t.Screens))
	for id := range t.Screens {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (t *menuTreeSpec) resolveScreen(screenID string) (string, menuScreenSpec, error) {
	if screenID == "" {
		screenID = t.DefaultScreen
	}
	scr, ok := t.Screens[screenID]
	if !ok {
		return "", menuScreenSpec{}, fmt.Errorf("unknown menu screen %q (available: %s)",
			screenID, strings.Join(t.screenIDs(), ", "))
	}
	if scr.ID == "" {
		scr.ID = screenID
	}
	if scr.Title == "" {
		scr.Title = t.Title
	}
	if scr.Theme == "" {
		scr.Theme = t.Theme
	}
	if scr.Frame == "" {
		scr.Frame = t.Frame
	}
	if scr.Shadow == nil {
		scr.Shadow = t.Shadow
	}
	if scr.Width == 0 {
		scr.Width = t.Width
	}
	if scr.Columns == 0 {
		scr.Columns = t.Columns
	}
	if scr.Author == "" {
		scr.Author = t.Author
	}
	if scr.Group == "" {
		scr.Group = t.Group
	}
	return screenID, scr, nil
}

func (s menuScreenSpec) selectedIndex() int {
	sel := 0
	if s.Selected != nil {
		sel = *s.Selected
	}
	if sel < -1 {
		return -1
	}
	if len(s.Items) == 0 {
		return -1
	}
	if sel >= len(s.Items) {
		return len(s.Items) - 1
	}
	return sel
}

func (s menuScreenSpec) toBBSMenuSpec() (bbs.MenuSpec, error) {
	theme, err := bbs.ThemeNamed(s.Theme)
	if err != nil {
		return bbs.MenuSpec{}, err
	}
	frame, err := bbs.ParseFrameStyle(s.Frame)
	if err != nil {
		return bbs.MenuSpec{}, err
	}
	items := make([]bbs.MenuItem, len(s.Items))
	for i, it := range s.Items {
		items[i] = bbs.MenuItem{
			Key:         it.Key,
			Label:       it.Label,
			Description: it.Description,
			ActionID:    it.ActionID,
			Value:       it.Value,
		}
	}
	prompt := s.Prompt
	if strings.TrimSpace(prompt) == "" && len(items) > 0 {
		prompt = bbs.DefaultPrompt(items)
	}
	shadow := false
	if s.Shadow != nil {
		shadow = *s.Shadow
	}
	cols := s.Columns
	if cols <= 0 {
		cols = 2
	}
	width := s.Width
	if width <= 0 {
		width = bbs.DefaultMenuWidth
	}
	return bbs.MenuSpec{
		Title:         s.Title,
		Subtitle:      s.Subtitle,
		Banner:        s.Banner,
		BannerFont:    s.BannerFont,
		Items:         items,
		SelectedIndex: s.selectedIndex(),
		Columns:       cols,
		Width:         width,
		Frame:         frame,
		Shadow:        shadow,
		Theme:         theme,
		Prompt:        prompt,
		Footer:        s.Footer,
		Author:        s.Author,
		Group:         s.Group,
	}, nil
}

// slackMenuActionValue encodes button click state cleanly into Slack's button value.
type slackMenuActionValue struct {
	Screen   string `json:"screen"`
	Selected int    `json:"selected"`
	Target   string `json:"target,omitempty"`
	Key      string `json:"key,omitempty"`
	Value    string `json:"value,omitempty"`
}

func buildSlackMenuOptions(
	scr menuScreenSpec,
	canvas *ansi.Canvas,
	mode string,
	imageURL, slackFileID, channel, statusNote string,
) (slack.MenuOptions, []string, error) {
	var warnings []string

	slackMode := slack.MenuModeFullScreen
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "full", "fullscreen", "full-screen", "full-image":
		slackMode = slack.MenuModeFullScreen
	case "hybrid":
		slackMode = slack.MenuModeHybrid
	default:
		return slack.MenuOptions{}, nil, fmt.Errorf("unknown menu --mode %q (want full or hybrid)", mode)
	}

	sel := scr.selectedIndex()
	if slackMode == slack.MenuModeFullScreen && strings.TrimSpace(imageURL) == "" && strings.TrimSpace(slackFileID) == "" {
		scrID := scr.ID
		if scrID == "" {
			scrID = "main"
		}
		imageURL = fmt.Sprintf("http://localhost:8080/menu.png?screen=%s&selected=%d", url.QueryEscape(scrID), sel)
		warnings = append(warnings, fmt.Sprintf("no --image-url or --slack-file-id specified; defaulted to local serve-menu URL %s", imageURL))
	}

	items := make([]slack.MenuItem, len(scr.Items))
	for i, it := range scr.Items {
		valObj := slackMenuActionValue{
			Screen:   scr.ID,
			Selected: i,
			Target:   it.Target,
			Key:      it.Key,
			Value:    it.Value,
		}
		valBytes, _ := json.Marshal(valObj)
		items[i] = slack.MenuItem{
			Key:         it.Key,
			Label:       it.Label,
			Description: it.Description,
			ActionID:    it.ActionID,
			Value:       string(valBytes),
			Style:       it.Style,
			Selected:    sel >= 0 && sel == i,
		}
	}

	footer := scr.Footer
	if statusNote != "" {
		if footer != "" {
			footer = statusNote + " · " + footer
		} else {
			footer = statusNote
		}
	}

	subClean := bbs.StripMarkup(scr.Subtitle, bbs.DefaultMarkupOptions())
	opts := slack.MenuOptions{
		Mode:           slackMode,
		Channel:        channel,
		Title:          scr.Title,
		Subtitle:       subClean,
		FallbackText:   scr.Title,
		Footer:         footer,
		ImageURL:       imageURL,
		SlackFileID:    slackFileID,
		ImageAltText:   fmt.Sprintf("BBS Menu: %s", scr.Title),
		Items:          items,
		ActionIDPrefix: "bbs_" + sanitizeFilenameStem(scr.ID),
	}
	if canvas != nil {
		if dom := canvas.DominantColorHex(); dom != "" && dom != "#000000" {
			opts.AccentColor = dom
		}
		if slackMode == slack.MenuModeHybrid {
			opts.BodyText = render.RenderText(canvas, render.DefaultTextOptions()).Text
		}
	}
	if sel >= 0 {
		selCopy := sel
		opts.SelectedIndex = &selCopy
	}
	return opts, warnings, nil
}

func buildMattermostMenuOptions(
	scr menuScreenSpec,
	canvas *ansi.Canvas,
	mode string,
	imageURL, integrationURL, channel, ephemeralText string,
) (mattermost.MenuOptions, []string, error) {
	var warnings []string

	mmMode := mattermost.MenuModeFullImage
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "full", "fullscreen", "full-screen", "full-image":
		mmMode = mattermost.MenuModeFullImage
	case "hybrid":
		mmMode = mattermost.MenuModeHybrid
	default:
		return mattermost.MenuOptions{}, nil, fmt.Errorf("unknown menu --mode %q (want full or hybrid)", mode)
	}

	sel := scr.selectedIndex()
	scrID := scr.ID
	if scrID == "" {
		scrID = "main"
	}

	if mmMode == mattermost.MenuModeFullImage && strings.TrimSpace(imageURL) == "" {
		imageURL = fmt.Sprintf("http://localhost:8080/menu.png?screen=%s&selected=%d", url.QueryEscape(scrID), sel)
		warnings = append(warnings, fmt.Sprintf("no --image-url specified; defaulted to local serve-menu URL %s", imageURL))
	}
	if len(scr.Items) > 0 && strings.TrimSpace(integrationURL) == "" {
		integrationURL = "http://localhost:8080/mattermost/actions"
		warnings = append(warnings, fmt.Sprintf("no --integration-url specified; defaulted to local serve-menu callback %s", integrationURL))
	}

	items := make([]mattermost.MenuItem, len(scr.Items))
	for i, it := range scr.Items {
		ctx := map[string]any{
			"screen":   scrID,
			"selected": i,
		}
		if it.Target != "" {
			ctx["target"] = it.Target
		}
		items[i] = mattermost.MenuItem{
			Key:         it.Key,
			Label:       it.Label,
			Description: it.Description,
			ActionID:    it.ActionID,
			Value:       it.Value,
			Style:       it.Style,
			Selected:    sel >= 0 && sel == i,
			Context:     ctx,
		}
	}

	color := mattermost.DefaultAccentColor
	var body string
	if canvas != nil {
		if dom := canvas.DominantColorHex(); dom != "" && dom != "#000000" {
			color = dom
		}
		if mmMode == mattermost.MenuModeHybrid {
			body = render.RenderText(canvas, render.DefaultTextOptions()).Text
		}
	}

	opts := mattermost.MenuOptions{
		ChannelID:     channel,
		Mode:          mmMode,
		Title:         scr.Title,
		Fallback:      scr.Title,
		Color:         color,
		Footer:        scr.Footer,
		ImageURL:      imageURL,
		Body:          body,
		Items:         items,
		CallbackURL:   integrationURL,
		EphemeralText: ephemeralText,
	}
	return opts, warnings, nil
}

func cmdMenu(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var (
		specPath       string
		screenID       string
		title          string
		subtitle       string
		banner         string
		bannerFont     string
		itemsRaw       stringSliceFlag
		selected       int
		columns        int
		width          int
		themeName      string
		frameName      string
		shadow         bool
		prompt         string
		footer         string
		author         string
		group          string
		mode           string
		imageURL       string
		slackFileID    string
		integrationURL string
		channel        string
		modal          bool
		actionUpdate   bool
		format         string
		outPath        string
		pngFlags       pngRenderFlags
	)

	fs := newFlagSet("menu", stderr, `Usage:
  ansi-engine menu [--spec <menu.json> | flags]

Builds interactive CRT BBS menus from a JSON menu spec or CLI flags.
Outputs: --format ans|png|text|slack|mattermost
  - Use --modal with --format slack for a Slack views.open ModalView JSON
  - Use --action-update with --format mattermost for single-round-trip redraw JSON

Flags:
`)

	fs.StringVar(&specPath, "spec", "", "path to JSON menu spec (e.g. examples/bbs_menu.json)")
	fs.StringVar(&screenID, "screen", "", "screen ID inside multi-screen --spec (defaults to default_screen)")
	fs.StringVar(&title, "title", "", "menu title")
	fs.StringVar(&subtitle, "subtitle", "", "menu subtitle (supports BBS color markup)")
	fs.StringVar(&banner, "banner", "", "optional FIGlet banner text")
	fs.StringVar(&bannerFont, "banner-font", "", "FIGlet font: standard|small|slant|banner")
	fs.Var(&itemsRaw, "item", `menu item in "K:Label:Desc" format (repeatable)`)
	fs.IntVar(&selected, "selected", 0, "0-based selected lightbar item index (-1 for none)")
	fs.IntVar(&columns, "columns", 2, "menu item columns (1 or 2)")
	fs.IntVar(&width, "width", bbs.DefaultMenuWidth, "canvas width in columns")
	fs.StringVar(&themeName, "theme", "classic-bbs", "VGA theme: classic-bbs|amber|green-crt|ice-blue|cyber")
	fs.StringVar(&frameName, "frame", "double", "frame style: single|double|mixed-h|mixed-v|block|none")
	fs.BoolVar(&shadow, "shadow", false, "draw classic DOS drop shadow")
	fs.StringVar(&prompt, "prompt", "", "bottom command prompt (auto-generated from hotkeys when empty)")
	fs.StringVar(&footer, "footer", "", "status footer embedded in bottom frame border")
	fs.StringVar(&author, "author", "", "SAUCE author metadata")
	fs.StringVar(&group, "group", "", "SAUCE group metadata")
	fs.StringVar(&mode, "mode", "full", "platform menu mode: full|hybrid")
	fs.StringVar(&imageURL, "image-url", "", "menu PNG (or hybrid banner) URL for Slack/Mattermost payloads")
	fs.StringVar(&slackFileID, "slack-file-id", "", "uploaded Slack file ID for Slack ImageBlock (exclusive with --image-url)")
	fs.StringVar(&integrationURL, "integration-url", "", "Mattermost interactive action callback URL")
	fs.StringVar(&channel, "channel", "", "target Slack or Mattermost channel ID")
	fs.BoolVar(&modal, "modal", false, "emit Slack ModalView JSON (for --format slack)")
	fs.BoolVar(&actionUpdate, "action-update", false, "emit Mattermost ActionUpdateResponse JSON (for --format mattermost)")
	fs.StringVar(&format, "format", "ans", "output format: ans|png|text|slack|mattermost")
	fs.StringVar(&outPath, "out", "", "output file path (defaults to stdout)")
	registerPNGFlags(fs, &pngFlags)

	if err := parseFlagsInterspersed(fs, args); err != nil {
		if isHelpErr(err) {
			return exitOK
		}
		return exitUsage
	}

	visited := visitedFlags(fs)

	var scr menuScreenSpec
	if specPath != "" {
		tree, err := loadMenuTree(specPath)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return exitErr
		}
		_, resolved, err := tree.resolveScreen(screenID)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return exitErr
		}
		scr = resolved
	} else {
		scr.ID = screenID
		if scr.ID == "" {
			scr.ID = "main"
		}
		scr.Theme = themeName
		scr.Frame = frameName
		scr.Width = width
		scr.Columns = columns
		selCopy := selected
		scr.Selected = &selCopy
		shCopy := shadow
		scr.Shadow = &shCopy
	}

	// Explicit CLI flags override JSON spec fields.
	if visited["title"] {
		scr.Title = title
	}
	if visited["subtitle"] {
		scr.Subtitle = subtitle
	}
	if visited["banner"] {
		scr.Banner = banner
	}
	if visited["banner-font"] {
		scr.BannerFont = bannerFont
	}
	if visited["selected"] {
		selCopy := selected
		scr.Selected = &selCopy
	}
	if visited["columns"] {
		scr.Columns = columns
	}
	if visited["width"] {
		scr.Width = width
	}
	if visited["theme"] {
		scr.Theme = themeName
	}
	if visited["frame"] {
		scr.Frame = frameName
	}
	if visited["shadow"] {
		shCopy := shadow
		scr.Shadow = &shCopy
	}
	if visited["prompt"] {
		scr.Prompt = prompt
	}
	if visited["footer"] {
		scr.Footer = footer
	}
	if visited["author"] {
		scr.Author = author
	}
	if visited["group"] {
		scr.Group = group
	}
	if len(itemsRaw) > 0 {
		parsedItems, err := parseMenuItems(itemsRaw)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return exitUsage
		}
		scr.Items = parsedItems
	}

	if scr.Title == "" && scr.Banner == "" && len(scr.Items) == 0 {
		fmt.Fprintln(stderr, "error: menu requires --spec <menu.json> or at least one of --title, --banner, or --item")
		fs.Usage()
		return exitUsage
	}

	bbsSpec, err := scr.toBBSMenuSpec()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitUsage
	}

	c, err := bbs.ComposeMenu(bbsSpec)
	if err != nil {
		fmt.Fprintf(stderr, "error: compose menu: %v\n", err)
		return exitErr
	}

	switch strings.ToLower(strings.TrimSpace(format)) {
	case "ans":
		data := ansi.EncodeANSI(c)
		if err := writeOutputBytes(outPath, data, stdout); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return exitErr
		}
		return exitOK

	case "png":
		pngOpts := buildPNGOptions(pngFlags, visited)
		data, meta, err := render.RenderPNG(c, pngOpts)
		if err != nil {
			fmt.Fprintf(stderr, "error: render PNG: %v\n", err)
			return exitErr
		}
		printWarnings(stderr, meta.Warnings)
		if err := writeOutputBytes(outPath, data, stdout); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return exitErr
		}
		return exitOK

	case "text":
		res := render.RenderText(c, render.DefaultTextOptions())
		printWarnings(stderr, res.Warnings)
		if err := writeOutputBytes(outPath, []byte(res.Text+"\n"), stdout); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return exitErr
		}
		return exitOK

	case "slack":
		slackOpts, warnings, err := buildSlackMenuOptions(scr, c, mode, imageURL, slackFileID, channel, "")
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return exitUsage
		}
		printWarnings(stderr, warnings)
		if modal {
			view, err := slack.BuildModalView(slackOpts)
			if err != nil {
				fmt.Fprintf(stderr, "error: build Slack ModalView: %v\n", err)
				return exitErr
			}
			return writeJSONOutput(outPath, view, stdout, stderr)
		}
		payload, err := slack.BuildMenuMessage(slackOpts)
		if err != nil {
			fmt.Fprintf(stderr, "error: build Slack menu message: %v\n", err)
			return exitErr
		}
		return writeJSONOutput(outPath, payload, stdout, stderr)

	case "mattermost":
		mmOpts, warnings, err := buildMattermostMenuOptions(scr, c, mode, imageURL, integrationURL, channel, "")
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return exitUsage
		}
		printWarnings(stderr, warnings)
		if actionUpdate {
			resp, err := mattermost.BuildActionUpdateResponse(mmOpts)
			if err != nil {
				fmt.Fprintf(stderr, "error: build Mattermost ActionUpdateResponse: %v\n", err)
				return exitErr
			}
			return writeJSONOutput(outPath, resp, stdout, stderr)
		}
		post, err := mattermost.BuildMenuPost(mmOpts)
		if err != nil {
			fmt.Fprintf(stderr, "error: build Mattermost menu post: %v\n", err)
			return exitErr
		}
		return writeJSONOutput(outPath, post, stdout, stderr)

	default:
		fmt.Fprintf(stderr, "error: unknown --format %q (want ans, png, text, slack, or mattermost)\n", format)
		return exitUsage
	}
}

// parseMenuItems parses repeatable "K:Label:Desc" (or "K:Label" or "Label") strings.
func parseMenuItems(raw []string) ([]menuItemSpec, error) {
	out := make([]menuItemSpec, 0, len(raw))
	for _, s := range raw {
		s = strings.TrimSpace(s)
		if s == "" {
			return nil, fmt.Errorf("empty --item value")
		}
		parts := strings.SplitN(s, ":", 3)
		switch len(parts) {
		case 1:
			out = append(out, menuItemSpec{Label: strings.TrimSpace(parts[0])})
		case 2:
			out = append(out, menuItemSpec{
				Key:   strings.TrimSpace(parts[0]),
				Label: strings.TrimSpace(parts[1]),
			})
		default:
			out = append(out, menuItemSpec{
				Key:         strings.TrimSpace(parts[0]),
				Label:       strings.TrimSpace(parts[1]),
				Description: strings.TrimSpace(parts[2]),
			})
		}
	}
	return out, nil
}
