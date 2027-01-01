# mimo-ytdownloader

Downloads MP3 with `yt-dlp` and `ffmpeg`. Use only content you are permitted to obtain.

```bash
git clone https://github.com/buhtigexa/mimo-ytdownloader.git
cd mimo-ytdownloader
mkdir -p "$HOME/Music"
export MIMO_YTDOWNLOADER_DATA_DIR="$HOME/Music"
docker compose build mimo-ytdownloader
docker compose run --rm mimo-ytdownloader
```

Put one URL per line in `~/Music/urls.txt`. MP3 files go to `~/Music/out/`. Each MP3 is probed and fully decoded before it is marked complete. The decoded length is checked against the MP3 header, so truncated files with a stale duration are rejected. Invalid files get three new download attempts. After downloads stop, recoverable `.part` audio is converted and removed only when its MP3 passes validation. Playback on every MP3 device cannot be guaranteed.

Active downloads can run longer than 15 minutes; a stalled download is retried after 15 minutes without progress. A live stream continues until it ends or you stop it.

Other inputs:

```bash
docker compose run --rm mimo-ytdownloader "https://youtu.be/VIDEO_ID"
docker compose run --rm mimo-ytdownloader "Artist Song Title"
docker compose run --rm mimo-ytdownloader /data/songs.csv  # artist,title columns
docker compose run --rm mimo-ytdownloader --video "https://youtu.be/VIDEO_ID"
```

For a different Music folder, change `MIMO_YTDOWNLOADER_DATA_DIR`. If your Linux UID/GID differs from `1000:1000`, set `HOST_UID="$(id -u)"` and `HOST_GID="$(id -g)"` before running Compose.
