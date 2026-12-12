package files

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"

	"yesnas/internal/steady"
)

var heicExt = regexp.MustCompile(`(?i)\.(heic|heif|avif)$`)

// resize is the parameters for ffmpeg to shrink the picture. An iPhone photo is stitched from many tiles, and ffmpeg alone takes only the first tile, so it must be stitched together and rotated upright first.
func resize(ctx context.Context, path string, px int) []string {
	scale := fmt.Sprintf("scale='min(%d,iw)':'min(%d,ih)':force_original_aspect_ratio=decrease", px, px)
	if heicExt.MatchString(path) {
		if f := tiles(ctx, path); f != "" {
			return []string{"-filter_complex", f + "," + scale + "[o]", "-map", "[o]"}
		}
	}
	return []string{"-vf", scale}
}

func tiles(ctx context.Context, path string) string {
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-show_stream_groups", "-of", "json", "file:"+path).Output()
	if err != nil {
		return ""
	}
	f := mosaic(out)
	if f == "" {
		return ""
	}
	file, err := steady.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	head, _ := io.ReadAll(io.LimitReader(file, 256<<10))
	return f + turn(head)
}

// mosaic stitches the main image at the positions ffprobe reports; depth maps and the like are left out.
func mosaic(info []byte) string {
	var r struct {
		Groups []struct {
			Disposition struct{ Default int }
			Components  []struct {
				Width, Height int
				X             int `json:"horizontal_offset"`
				Y             int `json:"vertical_offset"`
				Tiles         []struct {
					Stream int `json:"stream_index"`
					X      int `json:"tile_horizontal_offset"`
					Y      int `json:"tile_vertical_offset"`
				} `json:"subcomponents"`
			}
		} `json:"stream_groups"`
	}
	if json.Unmarshal(info, &r) != nil {
		return ""
	}
	for _, g := range r.Groups {
		if g.Disposition.Default == 0 || len(g.Components) != 1 || len(g.Components[0].Tiles) < 2 {
			continue
		}
		c := g.Components[0]
		var in strings.Builder
		var at []string
		for _, t := range c.Tiles {
			fmt.Fprintf(&in, "[0:%d]", t.Stream)
			at = append(at, fmt.Sprintf("%d_%d", t.X, t.Y))
		}
		return fmt.Sprintf("%sxstack=inputs=%d:layout=%s,crop=%d:%d:%d:%d", in.String(), len(at), strings.Join(at, "|"), c.Width, c.Height, c.X, c.Y)
	}
	return ""
}

// turn is the rotation recorded for the photo, counterclockwise, one step per 90 degrees.
func turn(head []byte) string {
	mark := []byte("\x00\x00\x00\x09irot")
	i := bytes.Index(head, mark)
	if i < 0 || i+len(mark) >= len(head) {
		return ""
	}
	return []string{"", ",transpose=2", ",hflip,vflip", ",transpose=1"}[head[i+len(mark)]&3]
}
