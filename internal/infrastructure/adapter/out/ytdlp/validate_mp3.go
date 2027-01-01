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

// validateMP3 checks the container and audio stream, then decodes the whole
// file. Some truncated MP3s retain their original duration in the Xing header
// and decode without an error, so the decoded duration is checked as well.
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
		"-err_detect", "explode", "-nostdin", "-i", path, "-map", "0:a:0",
		"-progress", "pipe:1", "-f", "null", "-")
	cmd.WaitDelay = waitDelay
	killGroupOnCancel(cmd)
	out, err = cmd.CombinedOutput()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("full decode: %w: %s", err, strings.TrimSpace(string(out)))
	}
	decoded, err := decodedSeconds(out)
	if err != nil {
		return fmt.Errorf("full decode: %w", err)
	}
	if decoded+math.Max(0.25, duration*0.02) < duration {
		return fmt.Errorf("truncated audio: decoded %.1fs of %.1fs reported", decoded, duration)
	}
	return nil
}

// decodedSeconds reads the last completed FFmpeg progress report. FFmpeg can
// exit successfully after reaching EOF early, even when the MP3 header still
// advertises the original duration.
func decodedSeconds(output []byte) (float64, error) {
	var seconds float64
	var complete bool
	for _, raw := range strings.Split(string(output), "\n") {
		line := strings.TrimSpace(raw)
		if value, ok := strings.CutPrefix(line, "out_time="); ok {
			parts := strings.Split(value, ":")
			if len(parts) != 3 {
				return 0, fmt.Errorf("invalid FFmpeg out_time %q", value)
			}
			hours, hErr := strconv.Atoi(parts[0])
			minutes, mErr := strconv.Atoi(parts[1])
			fraction, sErr := strconv.ParseFloat(parts[2], 64)
			if hErr != nil || mErr != nil || sErr != nil || hours < 0 || minutes < 0 || minutes >= 60 || fraction < 0 || fraction >= 60 || math.IsNaN(fraction) || math.IsInf(fraction, 0) {
				return 0, fmt.Errorf("invalid FFmpeg out_time %q", value)
			}
			seconds = float64(hours*3600+minutes*60) + fraction
		}
		if line == "progress=end" {
			complete = true
		}
	}
	if !complete || seconds <= 0 {
		return 0, fmt.Errorf("FFmpeg did not report a completed audio duration")
	}
	return seconds, nil
}
