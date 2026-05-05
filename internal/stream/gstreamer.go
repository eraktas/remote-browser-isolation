package stream

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
)

// Codec defines the encoder type used by GStreamer.
type Codec string

const (
	CodecVP8  Codec = "vp8"
	CodecH264 Codec = "h264"
)

// OutputMode defines where encoded frames are sent.
type OutputMode string

const (
	OutputAppSink OutputMode = "appsink"
	OutputRTP     OutputMode = "rtp"
)

// PipelineConfig stores tunables for the ximagesrc -> encode -> sink chain.
type PipelineConfig struct {
	DisplayName string
	Width       int
	Height      int
	FPS         int
	BitrateKbps int
	Codec       Codec
	Output      OutputMode

	// AppSinkName is used only when Output=appsink.
	AppSinkName string

	// RTPHost / RTPPort are used only when Output=rtp.
	RTPHost string
	RTPPort int
}

// AudioPipelineConfig builds an RTP Opus audio sender pipeline.
type AudioPipelineConfig struct {
	RTPHost      string
	RTPPort      int
	BitrateBps   int
	Source       string
	SourceDevice string
	PacketTime   int
	AutoConvert  bool
}

func DefaultPipelineConfig() PipelineConfig {
	return PipelineConfig{
		DisplayName: envOrDefault("DISPLAY", ":99"),
		Width:       1920,
		Height:      1080,
		FPS:         30,
		BitrateKbps: 2500,
		Codec:       CodecVP8,
		Output:      OutputRTP,
		AppSinkName: "encoded_sink",
		RTPHost:     "127.0.0.1",
		RTPPort:     5004,
	}
}

func DefaultAudioPipelineConfig() AudioPipelineConfig {
	return AudioPipelineConfig{
		RTPHost:      "127.0.0.1",
		RTPPort:      5006,
		BitrateBps:   64000,
		Source:       "pulsesrc",
		SourceDevice: envOrDefault("WEBRTC_AUDIO_SOURCE_DEVICE", "browser_output.monitor"),
		PacketTime:   20,
		AutoConvert:  true,
	}
}

func (c PipelineConfig) Validate() error {
	if c.DisplayName == "" {
		return errors.New("display name is required")
	}
	if c.Width <= 0 || c.Height <= 0 {
		return errors.New("width/height must be > 0")
	}
	if c.FPS <= 0 {
		return errors.New("fps must be > 0")
	}
	if c.BitrateKbps <= 0 {
		return errors.New("bitrateKbps must be > 0")
	}

	switch c.Codec {
	case CodecVP8, CodecH264:
	default:
		return fmt.Errorf("unsupported codec: %s", c.Codec)
	}

	switch c.Output {
	case OutputAppSink:
		if c.AppSinkName == "" {
			return errors.New("appsink name is required when output=appsink")
		}
	case OutputRTP:
		if c.RTPHost == "" {
			return errors.New("rtp host is required when output=rtp")
		}
		if c.RTPPort <= 0 || c.RTPPort > 65535 {
			return errors.New("rtp port must be in range 1..65535")
		}
	default:
		return fmt.Errorf("unsupported output mode: %s", c.Output)
	}

	return nil
}

func (c AudioPipelineConfig) Validate() error {
	if c.RTPHost == "" {
		return errors.New("rtp host is required")
	}
	if c.RTPPort <= 0 || c.RTPPort > 65535 {
		return errors.New("rtp port must be in range 1..65535")
	}
	if c.BitrateBps <= 0 {
		return errors.New("audio bitrate must be > 0")
	}
	if c.PacketTime <= 0 {
		return errors.New("packet time must be > 0")
	}
	if c.Source == "" {
		return errors.New("audio source is required")
	}
	return nil
}

func (c PipelineConfig) BuildArgs() ([]string, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}

	args := []string{
		"-e",
		"ximagesrc",
		fmt.Sprintf("display-name=%s", c.DisplayName),
		"use-damage=0",
		"show-pointer=0",
		"!",
		fmt.Sprintf("video/x-raw,width=%d,height=%d,framerate=%d/1", c.Width, c.Height, c.FPS),
		"!",
		"videoconvert",
		"!",
		"queue",
	}

	encoderChain := c.encoderChain()
	args = append(args, "!")
	args = append(args, encoderChain...)

	sinkChain := c.sinkChain()
	args = append(args, "!")
	args = append(args, sinkChain...)

	return args, nil
}

func (c PipelineConfig) BuildCommandString() (string, error) {
	args, err := c.BuildArgs()
	if err != nil {
		return "", err
	}
	return "gst-launch-1.0 " + strings.Join(args, " "), nil
}

func (c AudioPipelineConfig) BuildArgs() ([]string, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}

	args := []string{
		"-e",
		c.Source,
	}
	if c.SourceDevice != "" {
		args = append(args, fmt.Sprintf("device=%s", c.SourceDevice))
	}
	args = append(args, "!")
	if c.AutoConvert {
		args = append(args, "audioconvert", "!", "audioresample", "!")
	}
	args = append(args,
		"queue",
		"!",
		"opusenc",
		fmt.Sprintf("bitrate=%d", c.BitrateBps),
		fmt.Sprintf("frame-size=%d", c.PacketTime),
		"!",
		"rtpopuspay",
		"pt=111",
		"!",
		"udpsink",
		fmt.Sprintf("host=%s", c.RTPHost),
		fmt.Sprintf("port=%d", c.RTPPort),
		"sync=false",
		"async=false",
	)
	return args, nil
}

func (c PipelineConfig) encoderChain() []string {
	switch c.Codec {
	case CodecH264:
		return []string{
			"x264enc",
			"tune=zerolatency",
			"speed-preset=ultrafast",
			fmt.Sprintf("bitrate=%d", c.BitrateKbps),
			"key-int-max=30",
		}
	default: // VP8
		return []string{
			"vp8enc",
			"deadline=1",
			"cpu-used=4",
			fmt.Sprintf("target-bitrate=%d", c.BitrateKbps*1000),
		}
	}
}

func (c PipelineConfig) sinkChain() []string {
	switch c.Output {
	case OutputAppSink:
		return []string{
			"appsink",
			fmt.Sprintf("name=%s", c.AppSinkName),
			"emit-signals=true",
			"sync=false",
			"drop=true",
			"max-buffers=2",
		}
	case OutputRTP:
		if c.Codec == CodecH264 {
			return []string{
				"rtph264pay",
				"config-interval=1",
				"pt=96",
				"!",
				"udpsink",
				fmt.Sprintf("host=%s", c.RTPHost),
				fmt.Sprintf("port=%d", c.RTPPort),
				"sync=false",
				"async=false",
			}
		}
		return []string{
			"rtpvp8pay",
			"pt=96",
			"!",
			"udpsink",
			fmt.Sprintf("host=%s", c.RTPHost),
			fmt.Sprintf("port=%d", c.RTPPort),
			"sync=false",
			"async=false",
		}
	default:
		return []string{"fakesink"}
	}
}

// PipelineProcess starts/stops gst-launch with generated args.
type PipelineProcess struct {
	cfg PipelineConfig
	cmd *exec.Cmd
}

type AudioPipelineProcess struct {
	cfg AudioPipelineConfig
	cmd *exec.Cmd
}

func NewPipelineProcess(cfg PipelineConfig) (*PipelineProcess, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &PipelineProcess{cfg: cfg}, nil
}

func NewAudioPipelineProcess(cfg AudioPipelineConfig) (*AudioPipelineProcess, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &AudioPipelineProcess{cfg: cfg}, nil
}

func (p *PipelineProcess) Start(ctx context.Context) error {
	if p.cmd != nil && p.cmd.Process != nil {
		return errors.New("pipeline already started")
	}
	args, err := p.cfg.BuildArgs()
	if err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, "gst-launch-1.0", args...)
	cmd.Env = append(os.Environ(), fmt.Sprintf("DISPLAY=%s", p.cfg.DisplayName))
	p.cmd = cmd

	if err := p.cmd.Start(); err != nil {
		p.cmd = nil
		return fmt.Errorf("failed to start gstreamer pipeline: %w", err)
	}

	go func() {
		err := cmd.Wait()
		if err != nil {
			log.Printf("GStreamer pipeline exited with error: %v\n", err)
		} else {
			log.Println("GStreamer pipeline exited gracefully")
		}
	}()

	return nil
}

func (p *PipelineProcess) Stop() error {
	if p.cmd == nil || p.cmd.Process == nil {
		return nil
	}
	err := p.cmd.Process.Kill()
	p.cmd = nil
	if err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

func (p *AudioPipelineProcess) Start(ctx context.Context) error {
	if p.cmd != nil && p.cmd.Process != nil {
		return errors.New("audio pipeline already started")
	}
	args, err := p.cfg.BuildArgs()
	if err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, "gst-launch-1.0", args...)
	cmd.Env = os.Environ()
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	p.cmd = cmd

	log.Printf("Starting audio pipeline: gst-launch-1.0 %s\n", strings.Join(args, " "))
	if err := p.cmd.Start(); err != nil {
		p.cmd = nil
		return fmt.Errorf("failed to start audio gstreamer pipeline: %w", err)
	}

	go func() {
		err := cmd.Wait()
		if err != nil {
			log.Printf("Audio GStreamer pipeline exited with error: %v\n", err)
		} else {
			log.Println("Audio GStreamer pipeline exited gracefully")
		}
	}()

	return nil
}

func (p *AudioPipelineProcess) Stop() error {
	if p.cmd == nil || p.cmd.Process == nil {
		return nil
	}
	err := p.cmd.Process.Kill()
	p.cmd = nil
	if err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

func envOrDefault(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
