package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// FFmpeg sees a local MP4 only. Neither GitHub credentials nor prompt text
// are passed to the media tools. The original file is opened read-only.
func mediaCommand(name string, args ...string) ([]byte, error) {
	path := tool(name)
	if path == "" {
		return nil, errors.New("需要 FFmpeg 与 ffprobe，先运行 .\\rain.exe setup")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, path, args...)
	c.Env = []string{}
	for _, env := range os.Environ() {
		key, _, _ := strings.Cut(env, "=")
		switch strings.ToUpper(key) {
		case "GH_TOKEN", "GITHUB_TOKEN", "CLOUDFLARE_API_TOKEN", "CF_API_TOKEN", "FFREPORT":
			continue
		}
		c.Env = append(c.Env, env)
	}
	b, e := c.Output()
	if e != nil {
		return nil, fmt.Errorf("%s 读取视频失败，请确认 MP4 能正常播放，且文件已导出完成", name)
	}
	return b, nil
}
func (m *Movie) inspect() error {
	data, e := mediaCommand("ffprobe", "-v", "error", "-protocol_whitelist", "file", "-f", "mov", "-show_entries", "stream=codec_type,codec_name,width,height,pix_fmt:format=duration", "-of", "json", "-i", m.Path)
	if e != nil {
		return e
	}
	var result struct {
		Streams []struct {
			Type   string `json:"codec_type"`
			Codec  string `json:"codec_name"`
			Pixel  string `json:"pix_fmt"`
			Width  int
			Height int
		}
		Format struct{ Duration string }
	}
	if json.Unmarshal(data, &result) != nil {
		return errors.New("读取视频规格失败")
	}
	duration, e := strconv.ParseFloat(result.Format.Duration, 64)
	if e != nil || math.IsNaN(duration) || math.IsInf(duration, 0) || duration <= 0 {
		return errors.New("视频时长异常")
	}
	hasAudio, hasAAC := false, false
	for _, s := range result.Streams {
		if s.Type == "video" && m.Width == 0 {
			if s.Codec != "h264" || (s.Pixel != "yuv420p" && s.Pixel != "yuvj420p") {
				return fmt.Errorf("原片为 %s / %s，部分浏览器无法站内播放。请导出 H.264（8 位 4:2:0）的 MP4，工具不会自动转码", s.Codec, s.Pixel)
			}
			m.Width, m.Height = s.Width, s.Height
		}
		if s.Type == "audio" {
			hasAudio = true
			hasAAC = hasAAC || s.Codec == "aac"
		}
	}
	if hasAudio && !hasAAC {
		return errors.New("为保证浏览器兼容，请在 MP4 中保留至少一条 AAC 音轨，或使用无音轨的 MP4")
	}
	if m.Width < 1 || m.Height < 1 {
		return errors.New("未找到有效视频画面")
	}
	m.Duration = duration
	fmt.Printf("原片 %d × %d  ·  %.2f 秒\n", m.Width, m.Height, duration)
	return nil
}
func (m *Movie) frame(at float64, small bool) ([]byte, error) {
	args := []string{"-hide_banner", "-nostdin", "-v", "error", "-threads", "4", "-filter_threads", "2", "-ss", fmt.Sprintf("%.4f", at), "-protocol_whitelist", "file", "-f", "mov", "-i", m.Path, "-map", "0:v:0", "-frames:v", "1", "-an", "-sn", "-dn", "-map_metadata", "-1"}
	if small {
		args = append(args, "-vf", "scale=352:236:force_original_aspect_ratio=decrease:flags=area", "-c:v", "mjpeg", "-threads", "1", "-q:v", "3")
	} else {
		args = append(args, "-vf", "scale=w='min(iw,2400)':h='min(ih,2400)':force_original_aspect_ratio=decrease:force_divisible_by=2:flags=lanczos,setsar=1", "-c:v", "libwebp", "-quality", "89", "-compression_level", "5")
	}
	return mediaCommand("ffmpeg", append(args, "-f", "image2pipe", "pipe:1")...)
}

// Prefer legible, detailed frames with contrast around the subject. Ignore
// letterbox edges, black fades and blown highlights in the outer margins.
func merit(img image.Image) float64 {
	r := img.Bounds()
	w, h := r.Dx(), r.Dy()
	if w < 10 || h < 10 {
		return 0
	}
	lum := make([]float64, w*h)
	var n, sum, sq, clipped, edges, center, sat, cn float64
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			pixel := color.NRGBAModel.Convert(img.At(r.Min.X+x, r.Min.Y+y)).(color.NRGBA)
			red, green, blue := float64(pixel.R), float64(pixel.G), float64(pixel.B)
			v := .299*red + .587*green + .114*blue
			i := y*w + x
			lum[i] = v
			if x < w/20+1 || y < h/10+1 || x >= w-w/20 || y >= h-h/10 {
				continue
			}
			n++
			sum += v
			sq += v * v
			sat += max(red, green, blue) - min(red, green, blue)
			if v < 12 || v > 249 {
				clipped++
			}
			g := math.Min(70, math.Abs(v-lum[i-1])+math.Abs(v-lum[i-w]))
			edges += g
			if x > w/4 && x < 3*w/4 && y > h/4 && y < 3*h/4 {
				center += g
				cn++
			}
		}
	}
	if n == 0 || cn == 0 {
		return 0
	}
	mean := sum / n
	std := math.Sqrt(math.Max(0, sq/n-mean*mean))
	if mean < 8 || mean > 248 || std < 5 || clipped/n > .89 {
		return 0
	}
	quality := .28*math.Min(1, std/60) + .19*math.Min(1, edges/n/16) + .19*math.Min(1, center/cn/18) + .16*math.Min(1, sat/n/61) + .18*math.Max(0, 1-math.Abs(mean-113)/140)
	return quality * (1 - .75*clipped/n)
}
func (m *Movie) makeCover(at float64) error {
	if e := m.inspect(); e != nil {
		return e
	}
	if math.IsNaN(at) || math.IsInf(at, 0) || at >= m.Duration || (at < 0 && at != -1) {
		return fmt.Errorf("请用 --at 指定 0 到 %.3f 之间的秒数，不包含片尾", m.Duration)
	}
	if at == -1 {
		cuts := []float64{.09, .16, .24, .31, .38, .46, .53, .585, .63, .685, .75, .82, .89, .93}
		best := 0.
		for i, fraction := range cuts {
			fmt.Printf("\r正在挑选封面  %d / %d", i+1, len(cuts))
			t := fraction * m.Duration
			b, e := m.frame(t, true)
			if e != nil {
				if i == 0 {
					return e
				}
				continue
			}
			photo, e := jpeg.Decode(bytes.NewReader(b))
			if e != nil {
				continue
			}
			rank := merit(photo) * (1 - .14*math.Abs(fraction-.66))
			if rank > best {
				at = t
				best = rank
			}
		}
		fmt.Println()
		if at < 0 {
			return errors.New("没有找到清晰的画面，请用 --at 指定封面时间，例如 --at 3.2")
		}
	}
	b, e := m.frame(at, false)
	if e != nil {
		return e
	}
	if len(b) < 32 || len(b) > 4*1024*1024 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return errors.New("截帧失败或封面超过 4 MiB，请检查 --at 秒数或 FFmpeg 的 WebP 支持")
	}
	m.Cover, m.Frame = b, at
	fmt.Printf("已选原片第 %.2f 秒作为封面。\n", at)
	return nil
}
