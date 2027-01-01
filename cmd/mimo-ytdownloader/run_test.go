//go:build unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeYtDlp writes a yt-dlp stand-in: it prints a version, expands one
// playlist into two videos, and "saves" any other URL.
func fakeYtDlp(t *testing.T, dir string) string {
	t.Helper()
	bin := filepath.Join(dir, "yt-dlp")
	script := `#!/bin/sh
[ "$1" = --version ] && { echo 2026.11.01; exit 0; }
for last; do :; done
case "$last" in
  *slow*) exec sleep 30 ;;
  *playlist?list=*) printf 'https://youtu.be/aaaaaaaaaa1\nhttps://youtu.be/aaaaaaaaaa2\n' ;;
  *) echo "/out/${last##*/}.opus" ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// writeFile creates dir/name with content and returns its path.
func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func yamlConfig(dir, bin, extra string) string {
	return "output_dir: " + filepath.Join(dir, "out") + "\naudio:\n  format: original\nytdlp:\n  path: " + bin + "\n" + extra
}

func TestRunDownloadsEverything(t *testing.T) {
	dir := t.TempDir()
	cfg := writeFile(t, dir, "mimo-ytdownloader.yml", yamlConfig(dir, fakeYtDlp(t, dir), ""))
	urls := writeFile(t, dir, "urls.txt",
		"https://youtu.be/bbbbbbbbbb1\nhttps://www.youtube.com/playlist?list=PL1\nhttps://youtu.be/aaaaaaaaaa1\n")
	profile := filepath.Join(dir, "cpu.pprof")

	var out strings.Builder
	code := run([]string{"-c", cfg, "-v", "-cpuprofile", profile, urls}, nil, &out)

	if code != 0 || !strings.Contains(out.String(), "3 saved") || !strings.Contains(out.String(), "1 duplicates") {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	if fi, err := os.Stat(profile); err != nil || fi.Size() == 0 {
		t.Errorf("CPU profile not written: %v", err)
	}
}

func TestRunDownloadsDirectURL(t *testing.T) {
	dir := t.TempDir()
	cfg := writeFile(t, dir, "mimo-ytdownloader.yml", yamlConfig(dir, fakeYtDlp(t, dir), ""))
	url := "https://youtu.be/bbbbbbbbbb1"
	var out strings.Builder
	code := run([]string{"-c", cfg, url}, nil, &out)
	if code != 0 || !strings.Contains(out.String(), "1 saved") || !strings.Contains(out.String(), url) {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
}

func TestRunRecoversPartsOnlyAfterAllDownloadsStop(t *testing.T) {
	dir := t.TempDir()
	bin := writeFile(t, dir, "yt-dlp", `#!/bin/sh
[ "$1" = --version ] && { echo fake-version; exit 0; }
base=$(dirname "$0")
for last; do :; done
case "$last" in
  *aaaaaaaaaaa*) printf 'audio' > "$base/out/live.mp4.part" ;;
  *bbbbbbbbbbb*) sleep 0.1; touch "$base/all-done" ;;
esac
printf 'mp3' > "$base/out/saved.mp3"
echo "$base/out/saved.mp3"
`)
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	ffmpeg := writeFile(t, dir, "ffmpeg", `#!/bin/sh
[ "$1" = -version ] && exit 0
base=$(dirname "$0")
for last; do :; done
[ "$last" = - ] && { printf 'out_time=00:00:01.000000\nprogress=end\n'; exit 0; }
[ -f "$base/all-done" ] || exit 1
printf 'mp3' > "$last"
`)
	if err := os.Chmod(ffmpeg, 0o755); err != nil {
		t.Fatal(err)
	}
	ffprobe := writeFile(t, dir, "ffprobe", "#!/bin/sh\n[ \"$1\" = -version ] && exit 0\necho '{\"streams\":[{\"codec_type\":\"audio\",\"codec_name\":\"mp3\",\"sample_rate\":\"44100\",\"channels\":2}],\"format\":{\"format_name\":\"mp3\",\"duration\":\"1.0\"}}'\n")
	if err := os.Chmod(ffprobe, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := writeFile(t, dir, "mimo-ytdownloader.yml", "output_dir: "+filepath.Join(dir, "out")+
		"\nworkers: 2\naudio:\n  format: mp3\nytdlp:\n  path: "+bin+"\n  ffmpeg_location: "+ffmpeg+"\n")
	urls := writeFile(t, dir, "urls.txt", "https://youtu.be/aaaaaaaaaaa\nhttps://youtu.be/bbbbbbbbbbb\n")
	var out strings.Builder
	if code := run([]string{"-c", cfg, urls}, nil, &out); code != 0 || !strings.Contains(out.String(), "recovered 1 MP3") {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "out", "live.mp3")); err != nil {
		t.Fatalf("recovered MP3 missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "out", "live.mp4.part")); !os.IsNotExist(err) {
		t.Fatalf("recovered part should be removed: %v", err)
	}
}

func TestRunRedownloadsInvalidMP3ThreeTimes(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
	dir := t.TempDir()
	outDir := filepath.Join(dir, "out")
	if err := os.Mkdir(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(dir, "valid.mp3")
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=1", "-codec:a", "libmp3lame", fixture)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make MP3 fixture: %v: %s", err, out)
	}
	bin := writeFile(t, dir, "yt-dlp", `#!/bin/sh
[ "$1" = --version ] && { echo fake-version; exit 0; }
base=$(dirname "$0")
count=0
[ -f "$base/count" ] && count=$(cat "$base/count")
count=$((count + 1))
printf '%s' "$count" > "$base/count"
if [ "$count" -lt 4 ]; then
  printf 'broken MP3' > "$base/out/song [aaaaaaaaaaa].mp3"
else
  cp "$base/valid.mp3" "$base/out/song [aaaaaaaaaaa].mp3"
fi
printf '1.0\n%s/out/song [aaaaaaaaaaa].mp3\n' "$base"
`)
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := writeFile(t, dir, "mimo-ytdownloader.yml", "output_dir: "+outDir+
		"\nworkers: 1\nattempts: 1\nretry_backoff_secs: 0\nexpand_playlists: false\nytdlp:\n  path: "+bin+"\n")
	var out strings.Builder
	if code := run([]string{"-c", cfg, "https://youtu.be/aaaaaaaaaaa"}, nil, &out); code != 0 || !strings.Contains(out.String(), "1 saved") {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	count, err := os.ReadFile(filepath.Join(dir, "count"))
	if err != nil || string(count) != "4" {
		t.Fatalf("download attempts = %q, %v", count, err)
	}
	archive, err := os.ReadFile(filepath.Join(outDir, ".mimo-ytdownloader-archive.txt"))
	if err != nil || !strings.Contains(string(archive), "youtube aaaaaaaaaaa") {
		t.Fatalf("archive = %q, %v", archive, err)
	}
}

func TestRunVideoUsesSeparateArchive(t *testing.T) {
	dir := t.TempDir()
	outDir := filepath.Join(dir, "out")
	if err := os.Mkdir(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, ".mimo-ytdownloader-archive.txt"), []byte("youtube dQw4w9WgXcQ\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bin := writeFile(t, dir, "yt-dlp", "#!/bin/sh\n[ \"$1\" = --version ] && { echo fake-version; exit 0; }\necho /out/video.mp4\n")
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	ffmpeg := writeFile(t, dir, "ffmpeg", "#!/bin/sh\nprintf 'out_time=00:00:01.000000\\nprogress=end\\n'\n")
	if err := os.Chmod(ffmpeg, 0o755); err != nil {
		t.Fatal(err)
	}
	ffprobe := writeFile(t, dir, "ffprobe", "#!/bin/sh\n[ \"$1\" = -version ] && exit 0\necho '{\"streams\":[{\"codec_type\":\"audio\",\"codec_name\":\"mp3\",\"sample_rate\":\"44100\",\"channels\":2}],\"format\":{\"format_name\":\"mp3\",\"duration\":\"1.0\"}}'\n")
	if err := os.Chmod(ffprobe, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, outDir, "Song [dQw4w9WgXcQ].mp3", "mp3")
	cfg := writeFile(t, dir, "mimo-ytdownloader.yml", yamlConfig(dir, bin, "  ffmpeg_location: "+ffmpeg+"\n"))
	url := "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
	var videoOut strings.Builder
	if code := run([]string{"-c", cfg, "--video", url}, nil, &videoOut); code != 0 || !strings.Contains(videoOut.String(), "as video") || !strings.Contains(videoOut.String(), "1 saved") {
		t.Fatalf("video exit %d:\n%s", code, videoOut.String())
	}
	var audioOut strings.Builder
	if code := run([]string{"-c", cfg, "--mp3", url}, nil, &audioOut); code != 0 || !strings.Contains(audioOut.String(), "as mp3") || !strings.Contains(audioOut.String(), "1 skipped") {
		t.Fatalf("audio exit %d:\n%s", code, audioOut.String())
	}
}

func TestRunReadsStdinWithoutPlaylists(t *testing.T) {
	dir := t.TempDir()
	cfg := writeFile(t, dir, "mimo-ytdownloader.yml", yamlConfig(dir, fakeYtDlp(t, dir), "expand_playlists: false\n"))

	var out strings.Builder
	code := run([]string{"-c", cfg, "-"}, strings.NewReader("https://youtu.be/bbbbbbbbbb1\nnot-a-url\n"), &out)

	if code != 1 || !strings.Contains(out.String(), "1 saved") || !strings.Contains(out.String(), "1 failed") {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
}

func TestRunSetupErrors(t *testing.T) {
	dir := t.TempDir()
	bin := fakeYtDlp(t, dir)
	blocker := writeFile(t, dir, "file", "") // a file where a folder is needed

	noOutDir := writeFile(t, dir, "no-out.yml", "output_dir: "+blocker+"/out\nytdlp:\n  path: "+bin+"\n")
	badArchive := writeFile(t, dir, "bad-archive.yml", yamlConfig(dir, bin, "  archive_file: "+dir+"\n"))
	good := writeFile(t, dir, "good.yml", yamlConfig(dir, bin, ""))

	tests := []struct {
		name string
		args []string
		want string
	}{
		{"unknown flag", []string{"-nope", "urls.txt"}, "flag provided but not defined"},
		{"missing config", []string{"-c", filepath.Join(dir, "none.yml"), "urls.txt"}, "read config"},
		{"output folder can't be created", []string{"-c", noOutDir, "urls.txt"}, "not a directory"},
		{"unreadable archive", []string{"-c", badArchive, "urls.txt"}, "read download archive"},
		{"bad profile path", []string{"-c", good, "-cpuprofile", blocker + "/cpu.pprof", "urls.txt"}, "not a directory"},
		{"missing input file", []string{"-c", good, filepath.Join(dir, "none.txt")}, "no such file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out strings.Builder
			code := run(tt.args, nil, &out)
			if code != 2 || !strings.Contains(out.String(), tt.want) {
				t.Errorf("exit %d, output:\n%s\nwant exit 2 containing %q", code, out.String(), tt.want)
			}
		})
	}
}

func TestOnlyOneCPUProfileAtATime(t *testing.T) {
	dir := t.TempDir()
	stop, err := startCPUProfile(filepath.Join(dir, "a.pprof"))
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if _, err := startCPUProfile(filepath.Join(dir, "b.pprof")); err == nil {
		t.Error("a second CPU profile must fail while one is running")
	}
}
