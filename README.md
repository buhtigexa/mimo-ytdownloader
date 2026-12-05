# mimo-ytdownloader

Download MP3 by default, or video with `--video`. Use Docker Compose, or run natively with Go 1.27.4, `yt-dlp`, and `ffmpeg`.

## Clone and run with Docker

```bash
git clone https://github.com/buhtigexa/mimo-ytdownloader.git
cd mimo-ytdownloader
mkdir -p "$HOME/Music"
export MIMO_YTDOWNLOADER_DATA_DIR="$HOME/Music"
docker compose run --build --rm mimo-ytdownloader "https://www.youtube.com/watch?v=VIDEO_ID"
```

The first run builds the image. Downloads go to `$HOME/Music/out/`. On Linux, if your UID/GID is not `1000:1000`, also run `export HOST_UID="$(id -u)" HOST_GID="$(id -g)"` before Compose.

## Build separately or reuse the image

```bash
docker compose build mimo-ytdownloader                                      # build once
docker compose run --rm mimo-ytdownloader "https://youtu.be/VIDEO_ID"       # use the existing image
```

Run these from the repository directory with `MIMO_YTDOWNLOADER_DATA_DIR` set as above. Omit `--build` on later runs; Compose uses the local image.

## Inputs

```bash
docker compose run --rm mimo-ytdownloader "https://youtu.be/VIDEO_ID"       # URL → MP3
docker compose run --rm mimo-ytdownloader --video "https://youtu.be/VIDEO_ID" # URL → video with audio
docker compose run --rm mimo-ytdownloader "Artist Song Title"                # search by name → MP3
docker compose run --rm mimo-ytdownloader /data/urls.txt                     # one URL per line
docker compose run --rm mimo-ytdownloader                                    # /data/urls.txt by default
docker compose run --rm mimo-ytdownloader /data/urls.csv                     # CSV with a url column
docker compose run --rm mimo-ytdownloader /data/songs.csv                    # CSV with artist,title columns
printf '%s\n' 'https://youtu.be/VIDEO_ID' | docker compose run --rm -T mimo-ytdownloader - # stdin
```

Create the input files on the host; `/data` is the mounted `$MIMO_YTDOWNLOADER_DATA_DIR` inside Docker:

```bash
printf '%s\n' 'https://youtu.be/VIDEO_ID_1' 'https://youtu.be/VIDEO_ID_2' > "$MIMO_YTDOWNLOADER_DATA_DIR/urls.txt"
printf 'url\nhttps://youtu.be/VIDEO_ID_1\n' > "$MIMO_YTDOWNLOADER_DATA_DIR/urls.csv"
printf 'artist,title\nArtist,Song Title\n' > "$MIMO_YTDOWNLOADER_DATA_DIR/songs.csv"
```

For song CSVs, found URLs are written back to the CSV. Repeated downloads are skipped. Use `--mp3` explicitly if desired.

## Run without a Docker image

```bash
go run ./cmd/mimo-ytdownloader -c mimo-ytdownloader.example.yml "https://youtu.be/VIDEO_ID"
go run ./cmd/mimo-ytdownloader -c mimo-ytdownloader.example.yml "$HOME/Music/urls.txt"
```

Native downloads go to `./out/`; change `output_dir` in the YAML to choose another directory.

Download only content you are permitted to obtain. The [0BSD license](LICENSE) covers the code, not downloaded media.
