//go:build !windows

package main

// No bundled ffmpeg for this platform; ffmpegBin falls back to PATH.
var bundledFFmpeg []byte
