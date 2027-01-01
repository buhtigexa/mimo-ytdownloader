package ytdlp

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/buhtigexa/mimo-ytdownloader/internal/domain"
)

func mp3Fixture(t *testing.T, dir string) (string, string, string) {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not installed")
	}
	path := filepath.Join(dir, "valid.mp3")
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi",
		"-i", "sine=frequency=440:duration=1", "-codec:a", "libmp3lame", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make MP3 fixture: %v: %s", err, out)
	}
	return path, ffmpeg, ffprobe
}

func TestValidateMP3ChecksWholeFileAndDuration(t *testing.T) {
	dir := t.TempDir()
	path, ffmpeg, ffprobe := mp3Fixture(t, dir)
	d := &Downloader{ffmpeg: ffmpeg, ffprobe: ffprobe}
	if err := d.validateMP3(t.Context(), path, 1); err != nil {
		t.Fatalf("valid MP3: %v", err)
	}
	if err := d.validateMP3(t.Context(), path, 20); err == nil || !strings.Contains(err.Error(), "truncated audio") {
		t.Fatalf("duration mismatch: %v", err)
	}
	broken := filepath.Join(dir, "broken.mp3")
	if err := os.WriteFile(broken, []byte("not MP3 audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := d.validateMP3(t.Context(), broken, 0); err == nil {
		t.Fatal("corrupt MP3 passed validation")
	}
}

func TestValidateMP3RejectsTruncatedFileWithStaleDurationHeader(t *testing.T) {
	dir := t.TempDir()
	_, ffmpeg, ffprobe := mp3Fixture(t, dir)
	complete := filepath.Join(dir, "complete.mp3")
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi",
		"-i", "sine=frequency=440:duration=8", "-codec:a", "libmp3lame", "-q:a", "0", complete)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make MP3 fixture: %v: %s", err, out)
	}
	data, err := os.ReadFile(complete)
	if err != nil {
		t.Fatal(err)
	}
	truncated := filepath.Join(dir, "truncated.mp3")
	if err := os.WriteFile(truncated, data[:len(data)/3], 0o600); err != nil {
		t.Fatal(err)
	}
	// The Xing header still says eight seconds, while only about two seconds
	// can be decoded. A successful probe and decode exit code are insufficient.
	d := &Downloader{ffmpeg: ffmpeg, ffprobe: ffprobe}
	if err := d.validateMP3(t.Context(), complete, 8); err != nil {
		t.Fatalf("complete MP3: %v", err)
	}
	if err := d.validateMP3(t.Context(), truncated, 0); err == nil || !strings.Contains(err.Error(), "truncated audio") {
		t.Fatalf("truncated MP3 with stale header: %v", err)
	}
}

func TestInvalidDownloadIsRemovedAndNotArchived(t *testing.T) {
	dir := t.TempDir()
	_, ffmpeg, _ := mp3Fixture(t, dir)
	bin := filepath.Join(dir, "yt-dlp")
	script := `#!/bin/sh
[ "$1" = --version ] && { echo fake-version; exit 0; }
base=$(dirname "$0")
for last; do :; done
case "$last" in
  *invalidxxxx*) name='song [invalidxxxx].mp3'; printf 'broken' > "$base/$name" ;;
  *) name='song [validxxxxxx].mp3'; cp "$base/valid.mp3" "$base/$name" ;;
esac
printf '1.0\n%s/%s\n' "$base" "$name"
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	p := Properties{Bin: bin, OutputDir: dir, OutputTemplate: "%(title)s.%(ext)s", Format: MP3,
		Quality: "0", ArchiveFile: filepath.Join(dir, "archive")}
	d, err := New(p)
	if err != nil {
		t.Fatal(err)
	}
	d.ffmpeg = ffmpeg
	_, err = d.Download(t.Context(), domain.Job{URL: "https://youtu.be/invalidxxxx"})
	if !errors.Is(err, domain.ErrInvalidMedia) {
		t.Fatalf("invalid download error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "song [invalidxxxx].mp3")); !os.IsNotExist(err) {
		t.Fatalf("invalid file left behind: %v", err)
	}
	if _, err := os.Stat(p.ArchiveFile); !os.IsNotExist(err) {
		t.Fatalf("invalid file entered archive: %v", err)
	}
	got, err := d.Download(context.Background(), domain.Job{URL: "https://youtu.be/validxxxxxx"})
	if err != nil || got.Kind != domain.Saved {
		t.Fatalf("valid download = %+v, %v", got, err)
	}
	data, err := os.ReadFile(p.ArchiveFile)
	if err != nil || !strings.Contains(string(data), "youtube validxxxxxx") {
		t.Fatalf("validated archive = %q, %v", data, err)
	}
	validPath := filepath.Join(dir, "song [validxxxxxx].mp3")
	if err := os.WriteFile(validPath, []byte("now corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := New(p) // load the previously validated ID from disk
	if err != nil {
		t.Fatal(err)
	}
	again.ffmpeg = ffmpeg
	got, err = again.Download(t.Context(), domain.Job{URL: "https://youtu.be/validxxxxxx"})
	if err != nil || got.Kind != domain.Saved {
		t.Fatalf("corrupt archived file was not redownloaded: %+v, %v", got, err)
	}
	if err := again.validateMP3(t.Context(), validPath, 1); err != nil {
		t.Fatalf("redownloaded file: %v", err)
	}
}
