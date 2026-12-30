package ytdlp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// validateMP3 checks the container, audio stream and reported duration, then
// decodes every frame. A successful probe alone would miss damage near the
// end of a file.
func (d *Downloader) validateMP3(ctx context.Context, path string, expectedSeconds float64) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return fmt.Errorf("not a non-empty regular file")
	}
	out, err := exec.CommandContext(ctx, d.ffprobe, "-v", "error", "-show_entries",
		"format=duration,format_name:stream=codec_type,codec_name,sample_rate,channels", "-of", "json", path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffprobe: %w: %s", err, strings.TrimSpace(string(out)))
	}
	var probe struct {
		Streams []struct {
			Type       string `json:"codec_type"`
			Codec      string `json:"codec_name"`
			SampleRate string `json:"sample_rate"`
			Channels   int    `json:"channels"`
		} `json:"streams"`
		Format struct {
			Name     string `json:"format_name"`
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &probe); err != nil {
		return fmt.Errorf("parse ffprobe output: %w", err)
	}
	if probe.Format.Name != "mp3" {
		return fmt.Errorf("format %q is not MP3", probe.Format.Name)
	}
	duration, err := strconv.ParseFloat(probe.Format.Duration, 64)
	if err != nil || math.IsNaN(duration) || math.IsInf(duration, 0) || duration <= 0 {
		return fmt.Errorf("invalid duration %q", probe.Format.Duration)
	}
	if expectedSeconds > 0 && duration+math.Max(2, expectedSeconds*0.02) < expectedSeconds {
		return fmt.Errorf("truncated audio: %.1fs of %.1fs expected", duration, expectedSeconds)
	}
	validAudio := false
	for _, stream := range probe.Streams {
		rate, _ := strconv.Atoi(stream.SampleRate)
		if stream.Type == "audio" && stream.Codec == "mp3" && rate > 0 && stream.Channels >= 1 && stream.Channels <= 2 {
			validAudio = true
			break
		}
	}
	if !validAudio {
		return fmt.Errorf("no playable MP3 audio stream")
	}
	cmd := exec.CommandContext(ctx, d.ffmpeg, "-hide_banner", "-v", "error", "-xerror",
		"-err_detect", "explode", "-nostdin", "-i", path, "-map", "0:a:0", "-f", "null", "-")
	cmd.WaitDelay = waitDelay
	killGroupOnCancel(cmd)
	out, err = cmd.CombinedOutput()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("full decode: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
