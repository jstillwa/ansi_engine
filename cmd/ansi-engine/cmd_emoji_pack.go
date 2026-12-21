package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/render"
)

var vgaColorNames = [16]string{
	"Black",
	"Blue",
	"Green",
	"Cyan",
	"Red",
	"Magenta",
	"Brown",
	"Light Gray",
	"Dark Gray",
	"Bright Blue",
	"Bright Green",
	"Bright Cyan",
	"Bright Red",
	"Bright Magenta",
	"Yellow",
	"White",
}

func cmdEmojiPack(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var (
		outDir string
		size   int
		prefix string
	)

	fs := newFlagSet("emoji-pack", stderr, `Usage:
  ansi-engine emoji-pack --out <dir> [flags]

Generates the 16 crisp solid-color IBM VGA palette custom emoji PNGs
(vga_0.png..vga_15.png) ready for Slack or Mattermost workspace upload,
matching --format mosaic --mosaic-mode vga-emoji shortcodes (:vga_0:..:vga_15:).

Flags:
`)
	fs.StringVar(&outDir, "out", "", "output directory for the 16 VGA emoji PNGs (required)")
	fs.IntVar(&size, "size", render.DefaultVGAEmojiSize, "square PNG size in pixels (default 128)")
	fs.StringVar(&prefix, "prefix", render.DefaultMosaicEmojiPrefix, "filename and shortcode prefix (default vga_)")

	if err := parseFlagsInterspersed(fs, args); err != nil {
		if isHelpErr(err) {
			return exitOK
		}
		return exitUsage
	}
	if outDir == "" {
		fmt.Fprintln(stderr, "error: --out <dir> is required")
		fs.Usage()
		return exitUsage
	}
	if size <= 0 {
		fmt.Fprintf(stderr, "error: --size must be > 0 (got %d)\n", size)
		return exitUsage
	}

	pack, err := render.RenderVGAEmojiPackWithPrefix(prefix, size)
	if err != nil {
		fmt.Fprintf(stderr, "error: generate VGA emoji pack: %v\n", err)
		return exitErr
	}

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintf(stderr, "error: create directory %s: %v\n", outDir, err)
		return exitErr
	}

	fmt.Fprintf(stdout, "Wrote 16 IBM VGA custom emoji PNGs (%dx%d px) to %s:\n", size, size, outDir)
	for i := 0; i < 16; i++ {
		name := fmt.Sprintf("%s%d.png", prefix, i)
		data := pack[name]
		dst := filepath.Join(outDir, name)
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			fmt.Fprintf(stderr, "error: write %s: %v\n", dst, err)
			return exitErr
		}
		rgb := ansi.VGAPalette[i]
		shortcode := fmt.Sprintf(":%s%d:", prefix, i)
		fmt.Fprintf(stdout, "  %-12s  %-10s  #%02X%02X%02X  (%s, %d bytes)\n",
			name, shortcode, rgb[0], rgb[1], rgb[2], vgaColorNames[i], len(data))
	}
	return exitOK
}
