//go:build windows

package main

import _ "embed"

// bundledFFmpeg is the minimal ffmpeg build for this platform, embedded
// so the portable exe is a single self-contained file. It is extracted
// to a temp dir on first use (see bundledFFmpegPath).
//
//go:embed ffmpeg-windows.exe
var bundledFFmpeg []byte
