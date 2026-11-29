#!/usr/bin/env bash
# Makes the HLS stream MovieNightTests/HLSClockTests plays: a 150 s clip whose
# every frame carries its own number (16 black or white squares along the
# top), with a keyframe every 5 s, remuxed exactly as the media service
# remuxes a file (server/internal/media/engine/ffargs.go: -copyts
# -start_at_zero, fragmented MP4, frag_discont), with segments 0-9 from a run
# started at 0 and 10-24 from a run started at segment 10 (as after a seek
# far ahead), under the playlist the media service writes (every segment
# 6 s). Its segments start up to 4 s away from where the playlist says.
#   ios/scripts/clock-test-stream.sh OUTDIR
# On example.com OUTDIR is /var/www/movienight-store-demo/hlstest, served at
# https://movienight.example.com/store-demo/hlstest/index.m3u8.
set -euo pipefail
out="${1:?output folder}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cd "$work"
ffmpeg -nostdin -loglevel error -y \
  -f lavfi -i "color=gray:s=640x360:r=25:d=150,format=gray,geq=lum='if(lt(Y\,40)\,255*mod(floor(N/pow(2\,floor(X/40)))\,2)\,128)'" \
  -f lavfi -i "sine=f=440:d=150" -c:v libx264 -preset veryfast -pix_fmt yuv420p \
  -x264-params keyint=125:min-keyint=125:scenecut=0 -c:a aac clip.mkv
run() {
  local start=$1 dir=$2 at=$(( $1 * 6 )) ss=()
  [ "$at" -gt 0 ] && ss=(-ss "$at")
  mkdir -p "$dir"
  ffmpeg -nostdin -hide_banner -loglevel error -fflags +genpts "${ss[@]}" -copyts -start_at_zero -i clip.mkv \
    -map 0:0 -c:v copy -map 0:1 -c:a copy -sn -dn -map_metadata -1 -map_chapters -1 -max_muxing_queue_size 4096 \
    -f hls -hls_time 6 -hls_segment_type fmp4 -hls_segment_options movflags=+frag_discont \
    -hls_fmp4_init_filename init.mp4 -start_number "$start" -hls_flags temp_file+independent_segments \
    -hls_list_size 0 -hls_segment_filename "$dir/%d.m4s" "$dir/ffmpeg.m3u8"
}
run 0 r0
run 10 r10
mkdir -p "$out/hls"
cp r0/init.mp4 "$out/hls/"
for i in $(seq 0 9); do cp "r0/$i.m4s" "$out/hls/"; done
for i in $(seq 10 24); do cp "r10/$i.m4s" "$out/hls/"; done
{
  printf '#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n'
  printf '#EXT-X-TARGETDURATION:6\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-MAP:URI="hls/init.mp4"\n'
  for i in $(seq 0 24); do printf '#EXTINF:6.000,\nhls/%d.m4s\n' "$i"; done
  printf '#EXT-X-ENDLIST\n'
} > "$out/index.m3u8"
echo "wrote $out/index.m3u8"
