package ytdlp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecoverPartsConvertsAudioAfterDownloadAndIsIdempotent(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not installed")
	}
	dir := t.TempDir()
	part := filepath.Join(dir, "live [abc123].mp4.part")
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi",
		"-i", "sine=frequency=440:duration=1", "-c:a", "aac", "-f", "mpegts", part)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make audio fixture: %v: %s", err, out)
	}
	sourceBytes, err := os.ReadFile(part)
	if err != nil {
		t.Fatal(err)
	}
	d := &Downloader{outputDir: dir, format: MP3, ffmpeg: ffmpeg, ffprobe: ffprobe, quality: "192K"}
	got, err := d.RecoverParts(t.Context())
	if got != 1 || err != nil {
		t.Fatalf("RecoverParts = %d, %v", got, err)
	}
	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Fatalf("source should be removed after conversion: %v", err)
	}
	if out, err := exec.Command(ffmpeg, "-v", "error", "-i", filepath.Join(dir, "live [abc123].mp3"), "-f", "null", "-").CombinedOutput(); err != nil {
		t.Fatalf("recovered MP3 is not decodable: %v: %s", err, out)
	}
	got, err = d.RecoverParts(t.Context())
	if got != 0 || err != nil {
		t.Fatalf("second RecoverParts = %d, %v", got, err)
	}
	// Clean up a source left beside an already current MP3.
	if err := os.WriteFile(part, sourceBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Second)
	if err := os.Chtimes(part, old, old); err != nil {
		t.Fatal(err)
	}
	if got, err := d.RecoverParts(t.Context()); got != 0 || err != nil {
		t.Fatalf("already recovered part = %d, %v", got, err)
	}
	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Fatalf("already recovered source should be removed: %v", err)
	}
	// A later yt-dlp run may create a newer .part file. Rebuild its MP3.
	if err := os.WriteFile(part, sourceBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	newer := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(part, newer, newer); err != nil {
		t.Fatal(err)
	}
	got, err = d.RecoverParts(t.Context())
	if got != 1 || err != nil {
		t.Fatalf("updated RecoverParts = %d, %v", got, err)
	}
	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Fatalf("newer source should be removed: %v", err)
	}
}

func TestRecoverPartsLeavesInvalidAndVideoPartsUntouched(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not installed")
	}
	dir := t.TempDir()
	part := filepath.Join(dir, "broken.webm.part")
	if err := os.WriteFile(part, []byte("not audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := &Downloader{outputDir: dir, format: MP3, ffmpeg: ffmpeg, ffprobe: ffprobe}
	if got, err := d.RecoverParts(t.Context()); got != 0 || err == nil || !strings.Contains(err.Error(), "broken.webm.part") {
		t.Fatalf("RecoverParts = %d, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "broken.mp3")); !os.IsNotExist(err) {
		t.Fatalf("invalid part produced an MP3: %v", err)
	}
	if _, err := os.Stat(part); err != nil {
		t.Fatalf("invalid source must remain for diagnosis: %v", err)
	}
	d.video = true
	if got, err := d.RecoverParts(context.Background()); got != 0 || err != nil {
		t.Fatalf("video RecoverParts = %d, %v", got, err)
	}
}
