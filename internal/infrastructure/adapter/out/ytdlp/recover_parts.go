package ytdlp

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// RecoverParts converts audio left in yt-dlp .part files after the batch has
// stopped. Call it only after every download worker has exited: a .part file
// may still be growing while yt-dlp owns it. A source is removed only after
// its MP3 has been created, or when that MP3 already exists and is newer.
func (d *Downloader) RecoverParts(ctx context.Context) (int, error) {
	if d.video || d.format != MP3 {
		return 0, nil
	}
	var recovered int
	var failures []error
	err := filepath.WalkDir(d.outputDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".part") {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		target := strings.TrimSuffix(path, ".part")
		target = strings.TrimSuffix(target, filepath.Ext(target)) + ".mp3"
		sourceInfo, err := entry.Info()
		if err != nil {
			failures = append(failures, fmt.Errorf("check %s: %w", path, err))
			return nil
		}
		if targetInfo, err := os.Stat(target); err == nil && targetInfo.Size() > 0 && !targetInfo.ModTime().Before(sourceInfo.ModTime()) {
			if d.validateMP3(ctx, target, 0) == nil {
				if err := os.Remove(path); err != nil {
					failures = append(failures, fmt.Errorf("remove recovered %s: %w", path, err))
				}
				return nil
			}
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			failures = append(failures, fmt.Errorf("check %s: %w", target, err))
			return nil
		}
		if err := d.recoverPart(ctx, path, target); err != nil {
			failures = append(failures, fmt.Errorf("recover %s: %w", path, err))
			return nil
		}
		recovered++
		return nil
	})
	return recovered, errors.Join(append(failures, err)...)
}

func (d *Downloader) recoverPart(ctx context.Context, source, target string) error {
	before, err := os.Stat(source)
	if err != nil {
		return err
	}
	if before.Size() == 0 {
		return fmt.Errorf("empty part file")
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".mimo-part-*.mp3")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)

	quality := d.quality
	if quality == "" {
		quality = "0"
	}
	qualityFlag := "-q:a"
	if strings.HasSuffix(strings.ToLower(quality), "k") {
		qualityFlag = "-b:a"
	}
	cmd := exec.CommandContext(ctx, d.ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin",
		"-y", "-i", source, "-map", "0:a:0", "-vn", "-codec:a", "libmp3lame", qualityFlag, quality, tmpPath)
	cmd.WaitDelay = waitDelay
	killGroupOnCancel(cmd)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(string(output)))
	}
	converted, err := os.Stat(tmpPath)
	if err != nil {
		return err
	}
	if converted.Size() == 0 {
		return fmt.Errorf("ffmpeg produced an empty MP3")
	}
	if err := d.validateMP3(ctx, tmpPath, 0); err != nil {
		return fmt.Errorf("converted MP3 is invalid: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		return err
	}
	after, err := os.Stat(source)
	if err != nil {
		return err
	}
	if before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return fmt.Errorf("part file changed during conversion")
	}
	if _, err := os.Stat(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return err
	}
	return os.Remove(source)
}
