// Package media converts images, videos and audio into WhatsApp stickers and
// voice notes using ffmpeg and ffprobe.
package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/risinghq/botkit/internal/program"
)

const (
	// CanvasSize is the width and height of a sticker in pixels.
	CanvasSize = 512

	// MaxStaticBytes is WhatsApp's size cap for a static WebP sticker.
	MaxStaticBytes = 100 * 1024

	// MaxAnimatedBytes is WhatsApp's size cap for an animated WebP sticker.
	MaxAnimatedBytes = 500 * 1024

	// StickerMIME is the MIME type of every converted sticker.
	StickerMIME = "image/webp"

	// PictureMIME is the MIME type of every converted picture.
	PictureMIME = "image/jpeg"

	// OpusMIME is the MIME type of a normalized voice note.
	OpusMIME = "audio/ogg; codecs=opus"

	canvasFilter = "scale=512:512:force_original_aspect_ratio=decrease," +
		"format=rgba,pad=512:512:(ow-iw)/2:(oh-ih)/2:color=#00000000,setsar=1"

	defaultTimeout = 30 * time.Second

	dirMode  = 0o700
	fileMode = 0o600

	// StickerSeconds is how much of a video a sticker shows.
	StickerSeconds = 6

	// SoundSeconds is how long the sound of a new sticker lasts at most, as in the
	// editor of WhatsApp, and ReceivedSoundSeconds the longest that WhatsApp plays.
	SoundSeconds         = 10
	ReceivedSoundSeconds = 30

	// readable are the formats of ffmpeg that are opened. All hold their own content:
	// a playlist could name other files of this machine.
	readable = "aac,aiff,amr,apng,asf,avi,bmp_pipe,caf,flac,flv,gif,gif_pipe,image2,jpeg_pipe,jpegxl_pipe,matroska,mov,mp3," +
		"mpeg,mpegts,ogg,png_pipe,tiff_pipe,wav,webp_anim,webp_pipe"

	videoFile = "video.mp4"

	compressionLvl = "6"
	opusBitrate    = "64k"
	opusRate       = "48000"
	musicBitrate   = "96k"

	staticQualityHigh = 75
	staticQualityMid  = 55
	staticQualityLow  = 35

	animFPS15    = 15
	animFPS12    = 12
	animFPS10    = 10
	animFPS8     = 8
	animQuality1 = 60
	animQuality2 = 45
	animQuality3 = 30
	animQuality4 = 20

	webpHeaderSize = 12
	vp8xMinSize    = 30
	anmfHeaderSize = 16
	chunkHdrSize   = 8
	shiftByte1     = 8
	shiftByte2     = 16
	shiftByte3     = 24
	msPerSecond    = 1000.0
	vp8xWidthOff   = 24
	vp8xHeightOff  = 27
	anmfDurOff     = 12
)

var (
	// ErrNoFFmpeg is returned when ffmpeg cannot be found on PATH.
	ErrNoFFmpeg = errors.New("ffmpeg is required on PATH")

	// ErrTooLarge is returned when no rung of the encoding ladder fits under the cap.
	ErrTooLarge = errors.New("converted media exceeds size cap")

	// ErrUnsupported is returned when the input is empty or not an image or video.
	ErrUnsupported = errors.New("unsupported media type")

	// ErrNoSound is returned when the input has no sound.
	ErrNoSound = errors.New("the media has no sound")

	// ErrConvert wraps an unexpected ffmpeg or ffprobe failure.
	ErrConvert = errors.New("media conversion failed")
)

// Sticker is a converted 512x512 WebP sticker.
type Sticker struct {
	Data     []byte
	MIME     string
	Animated bool
}

// Audio is a normalized mono 48 kHz Ogg/Opus voice recording.
type Audio struct {
	Data    []byte
	MIME    string
	Seconds uint32
}

// Info holds media stream metadata reported by ffprobe.
type Info struct {
	Format     string
	VideoCodec string
	AudioCodec string
	Width      int
	Height     int
	SampleRate int
	Channels   int
	Duration   float64
	Frames     int
}

// Converter runs ffmpeg and ffprobe in private temporary directories. It is safe
// for concurrent use.
type Converter struct {
	ffmpeg  string
	ffprobe string
	timeout time.Duration
}

// New resolves ffmpeg (required) and ffprobe (optional) from PATH.
func New() (*Converter, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNoFFmpeg, err)
	}

	ffprobe, probeErr := exec.LookPath("ffprobe")
	if probeErr != nil {
		ffprobe = ""
	}

	return &Converter{ffmpeg: ffmpeg, ffprobe: ffprobe, timeout: defaultTimeout}, nil
}

// ToSticker turns an image, GIF or short video into a 512x512 WebP sticker
// within WhatsApp's byte caps.
func (c *Converter) ToSticker(ctx context.Context, input []byte, mimeType string) (sticker Sticker, err error) {
	if len(input) == 0 {
		return Sticker{}, fmt.Errorf("%w: empty input", ErrUnsupported)
	}

	kind := detectMIME(input, mimeType)
	if !strings.HasPrefix(kind, "image/") && !strings.HasPrefix(kind, "video/") {
		return Sticker{}, fmt.Errorf("%w: %s", ErrUnsupported, kind)
	}

	animated := isAnimated(input, kind)

	// Not every ffmpeg reads an animated WebP, and this one is a sticker already.
	if animated && kind == StickerMIME && len(input) <= MaxAnimatedBytes {
		return Sticker{Data: input, MIME: StickerMIME, Animated: true}, nil
	}

	dir, inPath, err := writeInputTemp("botkit-media-", "input"+extensionForMIME(kind), input)
	if err != nil {
		return Sticker{}, err
	}

	defer func() {
		err = errors.Join(err, os.RemoveAll(dir))
	}()

	outPath := filepath.Join(dir, "sticker.webp")

	data, err := c.encodeSticker(ctx, dir, inPath, outPath, animated)
	if err != nil {
		return Sticker{}, err
	}

	return Sticker{Data: data, MIME: StickerMIME, Animated: animated}, nil
}

// ToJPEG turns a picture, or the first one of several, into a JPEG.
func (c *Converter) ToJPEG(ctx context.Context, input []byte) (data []byte, err error) {
	if len(input) == 0 {
		return nil, fmt.Errorf("%w: empty input", ErrUnsupported)
	}

	dir, inPath, err := writeInputTemp("botkit-media-", "input.bin", input)
	if err != nil {
		return nil, err
	}

	defer func() {
		err = errors.Join(err, os.RemoveAll(dir))
	}()

	outPath := filepath.Join(dir, "picture.jpg")

	return c.runAndRead(ctx, dir, outPath, append(from(inPath), "-frames:v", "1", "-q:v", "2", outPath)...)
}

// ToOggOpus normalizes audio bytes into a mono 48 kHz Ogg/Opus voice note.
func (c *Converter) ToOggOpus(ctx context.Context, input []byte) (Audio, error) {
	return c.toOpus(ctx, input, "-vn", "-application", "voip")
}

// ToMusic normalizes a sound, or that of a video, into stereo 48 kHz Ogg/Opus
// with packets of 20 ms, which a call plays.
func (c *Converter) ToMusic(ctx context.Context, input []byte) (Audio, error) {
	sound, err := c.toOpus(ctx, input,
		"-map", "0:a:0", "-application", "audio", "-frame_duration", "20", "-ac", "2", "-b:a", musicBitrate)
	if err != nil && strings.Contains(err.Error(), "matches no streams") {
		return Audio{}, ErrNoSound
	}

	return sound, err
}

// ToStickerSound turns the first seconds of a sound, or of that of a video, into
// what a sticker carries.
func (c *Converter) ToStickerSound(ctx context.Context, input []byte, seconds int) (Audio, error) {
	// WhatsApp plays no file that also holds a picture, such as the cover of a song.
	sound, err := c.toOpus(ctx, input, "-map", "0:a:0", "-t", strconv.Itoa(seconds), "-application", "audio")
	if err != nil && strings.Contains(err.Error(), "matches no streams") {
		return Audio{}, ErrNoSound
	}

	return sound, err
}

// Probe inspects encoded media with ffprobe.
func (c *Converter) Probe(ctx context.Context, data []byte) (info Info, err error) {
	if c.ffprobe == "" {
		return Info{}, fmt.Errorf("%w: ffprobe is not available", ErrConvert)
	}

	if len(data) == 0 {
		return Info{}, fmt.Errorf("%w: empty input", ErrUnsupported)
	}

	dir, inPath, err := writeInputTemp("botkit-probe-", "sample.bin", data)
	if err != nil {
		return Info{}, err
	}

	defer func() {
		err = errors.Join(err, os.RemoveAll(dir))
	}()

	stdout, err := c.run(ctx, dir, c.ffprobe,
		"-v", "error",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		"-format_whitelist", readable,
		inPath,
	)
	if err != nil {
		return Info{}, err
	}

	info, err = parseProbe(stdout)
	if err != nil {
		return Info{}, err
	}

	if isWebP(data) {
		enrichWebP(&info, data)
	}

	return info, nil
}

func (c *Converter) toOpus(ctx context.Context, input []byte, options ...string) (audio Audio, err error) {
	if len(input) == 0 {
		return Audio{}, fmt.Errorf("%w: empty input", ErrUnsupported)
	}

	dir, inPath, err := writeInputTemp("botkit-media-", "input.bin", input)
	if err != nil {
		return Audio{}, err
	}

	defer func() {
		err = errors.Join(err, os.RemoveAll(dir))
	}()

	outPath := filepath.Join(dir, "voice.ogg")
	// Of two settings of one kind ffmpeg takes the last, so options win.
	args := slices.Concat(from(inPath), []string{
		"-c:a", "libopus",
		"-ac", "1",
		"-ar", opusRate,
		"-b:a", opusBitrate,
	}, options, []string{
		"-f", "ogg",
		outPath,
	})

	data, err := c.runAndRead(ctx, dir, outPath, args...)
	if err != nil {
		return Audio{}, err
	}

	return Audio{Data: data, MIME: OpusMIME, Seconds: c.audioSeconds(ctx, data)}, nil
}

func (c *Converter) audioSeconds(ctx context.Context, data []byte) uint32 {
	if c.ffprobe == "" {
		return 0
	}

	info, err := c.Probe(ctx, data)
	if err != nil {
		return 0
	}

	return seconds(info.Duration)
}

// seconds rounds a length, of which 0 is an unknown one. Opus adds a few
// milliseconds, which are not another second.
func seconds(length float64) uint32 {
	if length <= 0 {
		return 0
	}

	return max(uint32(math.Round(length)), 1)
}

// from starts the arguments of ffmpeg for the input at path.
func from(path string) []string {
	return []string{"-y", "-format_whitelist", readable, "-i", path}
}

func writeInputTemp(prefix, filename string, data []byte) (dir, path string, err error) {
	dir, err = os.MkdirTemp("", prefix)
	if err != nil {
		return "", "", fmt.Errorf("create media directory: %w", err)
	}

	path = filepath.Join(dir, filename)

	// #nosec G304 G703 -- path is a fixed filename inside a newly created temp dir.
	err = os.WriteFile(path, data, fileMode)
	if err != nil {
		return "", "", errors.Join(fmt.Errorf("write input media: %w", err), os.RemoveAll(dir))
	}

	return dir, path, nil
}

func (c *Converter) encodeSticker(
	ctx context.Context, dir, inPath, outPath string, animated bool,
) ([]byte, error) {
	if animated {
		return c.encodeAnimatedSticker(ctx, dir, inPath, outPath)
	}

	return c.encodeStaticSticker(ctx, dir, inPath, outPath)
}

func (c *Converter) encodeStaticSticker(ctx context.Context, dir, inPath, outPath string) ([]byte, error) {
	qualities := []int{staticQualityHigh, staticQualityMid, staticQualityLow}

	var lastLen int

	for _, quality := range qualities {
		args := append(from(inPath),
			"-vf", canvasFilter,
			"-c:v", "libwebp",
			"-lossless", "0",
			"-compression_level", compressionLvl,
			"-q:v", strconv.Itoa(quality),
			"-preset", "picture",
			"-an",
			"-frames:v", "1",
			outPath,
		)

		data, err := c.runAndRead(ctx, dir, outPath, args...)
		if err != nil {
			return nil, err
		}

		lastLen = len(data)
		if lastLen <= MaxStaticBytes {
			return data, nil
		}
	}

	return nil, fmt.Errorf("%w: static sticker is %d bytes, limit is %d", ErrTooLarge, lastLen, MaxStaticBytes)
}

type animatedStep struct {
	fps     int
	quality int
}

func (c *Converter) encodeAnimatedSticker(ctx context.Context, dir, inPath, outPath string) ([]byte, error) {
	steps := []animatedStep{
		{fps: animFPS15, quality: animQuality1},
		{fps: animFPS12, quality: animQuality2},
		{fps: animFPS10, quality: animQuality3},
		{fps: animFPS8, quality: animQuality4},
	}

	var lastLen int

	for _, step := range steps {
		filter := fmt.Sprintf("fps=%d,%s", step.fps, canvasFilter)
		args := append(from(inPath),
			"-t", strconv.Itoa(StickerSeconds),
			"-vf", filter,
			"-c:v", "libwebp",
			"-lossless", "0",
			"-compression_level", compressionLvl,
			"-q:v", strconv.Itoa(step.quality),
			"-loop", "0",
			"-preset", "default",
			"-an",
			outPath,
		)

		data, err := c.runAndRead(ctx, dir, outPath, args...)
		if err != nil {
			return nil, err
		}

		lastLen = len(data)
		if lastLen <= MaxAnimatedBytes {
			return data, nil
		}
	}

	return nil, fmt.Errorf("%w: animated sticker is %d bytes, limit is %d", ErrTooLarge, lastLen, MaxAnimatedBytes)
}

func (c *Converter) runAndRead(ctx context.Context, dir, outPath string, args ...string) ([]byte, error) {
	_, err := c.run(ctx, dir, c.ffmpeg, args...)
	if err != nil {
		return nil, err
	}

	// #nosec G304 -- outPath is created inside the private temp dir.
	data, err := os.ReadFile(outPath)
	if err != nil {
		return nil, fmt.Errorf("read converted file: %w", err)
	}

	return data, nil
}

func (c *Converter) run(ctx context.Context, dir, bin string, args ...string) ([]byte, error) {
	runCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	// #nosec G204 -- bin is resolved by New via LookPath and args target temp files inside dir.
	cmd := exec.CommandContext(runCtx, bin, args...)
	cmd.Dir = dir

	stdout, msg, err := program.Run(cmd)
	if err == nil {
		return stdout, nil
	}

	if runCtx.Err() != nil {
		return nil, fmt.Errorf("%w: %w", ErrConvert, runCtx.Err())
	}

	if msg == "" {
		return nil, fmt.Errorf("%w: %w", ErrConvert, err)
	}

	return nil, fmt.Errorf("%w: %w: %s", ErrConvert, err, msg)
}

func detectMIME(input []byte, declared string) string {
	base := strings.TrimSpace(strings.Split(declared, ";")[0])
	if base != "" && base != "application/octet-stream" {
		return strings.ToLower(base)
	}

	return strings.ToLower(http.DetectContentType(input))
}

func isAnimated(input []byte, mimeType string) bool {
	if mimeType == "image/gif" || strings.HasPrefix(mimeType, "video/") {
		return true
	}

	return mimeType == StickerMIME && isWebP(input) && bytes.Contains(input, []byte("ANIM"))
}

func isWebP(data []byte) bool {
	return len(data) >= webpHeaderSize && bytes.Equal(data[0:4], []byte("RIFF")) &&
		bytes.Equal(data[8:12], []byte("WEBP"))
}

// enrichWebP fills canvas dimensions, frame count, and duration from WebP RIFF
// chunks because ffprobe leaves width/height/duration zero on animated webp_pipe.
func enrichWebP(info *Info, data []byte) {
	if len(data) >= vp8xMinSize && bytes.Equal(data[12:16], []byte("VP8X")) {
		info.Width = cmpOrInt(info.Width, readUint24LE(data[vp8xWidthOff:vp8xWidthOff+3])+1)
		info.Height = cmpOrInt(info.Height, readUint24LE(data[vp8xHeightOff:vp8xHeightOff+3])+1)
	}

	frames, totalMS := countWebPFrames(data)
	if frames > 0 {
		info.Frames = frames
		info.Duration = float64(totalMS) / msPerSecond
	}
}

func cmpOrInt(current, fallback int) int {
	if current != 0 {
		return current
	}

	return fallback
}

func countWebPFrames(data []byte) (frames, totalMS int) {
	offset := webpHeaderSize
	for offset+chunkHdrSize <= len(data) {
		fourCC := data[offset : offset+4]
		size := int(readUint32LE(data[offset+4 : offset+8]))

		payloadStart := offset + chunkHdrSize
		if size < 0 || payloadStart+size > len(data) {
			break
		}

		if bytes.Equal(fourCC, []byte("ANMF")) && size >= anmfHeaderSize {
			frames++
			totalMS += readUint24LE(data[payloadStart+anmfDurOff : payloadStart+anmfDurOff+3])
		}

		offset = payloadStart + size + (size & 1)
	}

	return frames, totalMS
}

func readUint24LE(buf []byte) int {
	return int(buf[0]) | int(buf[1])<<shiftByte1 | int(buf[2])<<shiftByte2
}

func readUint32LE(buf []byte) uint32 {
	return uint32(buf[0]) | uint32(buf[1])<<shiftByte1 | uint32(buf[2])<<shiftByte2 | uint32(buf[3])<<shiftByte3
}

func extensionForMIME(mimeType string) string {
	switch mimeType {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case StickerMIME:
		return ".webp"
	case "video/mp4":
		return ".mp4"
	case "video/webm":
		return ".webm"
	default:
		return ".bin"
	}
}

type probePayload struct {
	Format struct {
		FormatName string `json:"format_name"` //nolint:tagliatelle // ffprobe JSON name.
		Duration   string `json:"duration"`
	} `json:"format"`
	Streams []probeStream `json:"streams"`
}

type probeStream struct {
	CodecType  string `json:"codec_type"` //nolint:tagliatelle // ffprobe JSON name.
	CodecName  string `json:"codec_name"` //nolint:tagliatelle // ffprobe JSON name.
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	SampleRate string `json:"sample_rate"` //nolint:tagliatelle // ffprobe JSON name.
	Channels   int    `json:"channels"`
	Duration   string `json:"duration"`
	NbFrames   string `json:"nb_frames"` //nolint:tagliatelle // ffprobe JSON name.
}

func parseProbe(raw []byte) (Info, error) {
	var payload probePayload

	err := json.Unmarshal(raw, &payload)
	if err != nil {
		return Info{}, fmt.Errorf("%w: parse ffprobe output: %w", ErrConvert, err)
	}

	info := Info{
		Format:   payload.Format.FormatName,
		Duration: parseFloat(payload.Format.Duration),
	}

	for _, stream := range payload.Streams {
		applyStream(&info, stream)
	}

	return info, nil
}

func applyStream(info *Info, stream probeStream) {
	switch stream.CodecType {
	case "video":
		info.VideoCodec = stream.CodecName
		info.Width = stream.Width
		info.Height = stream.Height
		info.Frames = parseInt(stream.NbFrames)

		if info.Duration == 0 {
			info.Duration = parseFloat(stream.Duration)
		}
	case "audio":
		info.AudioCodec = stream.CodecName
		info.Channels = stream.Channels
		info.SampleRate = parseInt(stream.SampleRate)
	}
}

func parseFloat(raw string) float64 {
	parsed, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0
	}

	return parsed
}

func parseInt(raw string) int {
	parsed, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}

	return parsed
}
