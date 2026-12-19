package wavfile

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
)

const (
	// MaxWAVFileBytes caps WAV parsing to 16 MiB to protect 512 MB CardputerZero RAM.
	MaxWAVFileBytes = 16 << 20
	wavHeaderBytes  = 44
)

var (
	// ErrInvalidWAV signals corrupted or unsupported RIFF/WAVE headers.
	ErrInvalidWAV = errors.New("wavfile: invalid wav data")
)

// Clip holds decoded mono PCM16 audio samples and sample rate.
type Clip struct {
	SampleRate int
	Samples    []int16
}

// DurationSec returns clip length in seconds.
func (c Clip) DurationSec() float64 {
	if c.SampleRate <= 0 {
		return 0
	}
	return float64(len(c.Samples)) / float64(c.SampleRate)
}

// ToFloat32 normalizes PCM16 samples into [-1, 1] float32.
func (c Clip) ToFloat32() []float32 {
	out := make([]float32, len(c.Samples))
	for i, s := range c.Samples {
		out[i] = float32(s) / 32768.0
	}
	return out
}

// EncodeWAV serializes mono S16_LE PCM samples to canonical 44-byte RIFF/WAVE bytes.
func EncodeWAV(sampleRate int, samples []int16) ([]byte, error) {
	if sampleRate <= 0 {
		return nil, fmt.Errorf("%w: invalid sample rate %d", ErrInvalidWAV, sampleRate)
	}
	dataSize := len(samples) * 2
	buf := make([]byte, wavHeaderBytes+dataSize)

	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)                    // PCM fmt chunk size
	binary.LittleEndian.PutUint16(buf[20:22], 1)                     // AudioFormat = PCM
	binary.LittleEndian.PutUint16(buf[22:24], 1)                     // NumChannels = Mono
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sampleRate))    // SampleRate
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sampleRate*2))  // ByteRate
	binary.LittleEndian.PutUint16(buf[32:34], 2)                     // BlockAlign
	binary.LittleEndian.PutUint16(buf[34:36], 16)                    // BitsPerSample
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))

	for i, s := range samples {
		binary.LittleEndian.PutUint16(buf[wavHeaderBytes+i*2:], uint16(s))
	}
	return buf, nil
}

// DecodeWAV parses PCM16 mono or stereo RIFF/WAVE bytes, downmixing stereo cleanly to mono.
func DecodeWAV(data []byte) (Clip, error) {
	if len(data) < wavHeaderBytes || len(data) > MaxWAVFileBytes {
		return Clip{}, fmt.Errorf("%w: size %d out of bounds", ErrInvalidWAV, len(data))
	}
	if string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return Clip{}, fmt.Errorf("%w: missing RIFF/WAVE signature", ErrInvalidWAV)
	}
	pos := 12
	var channels, bitsPerSample, audioFmt uint16
	var sampleRate uint32
	var pcmBytes []byte

	for pos+8 <= len(data) {
		chunkID := string(data[pos : pos+4])
		chunkSize := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		pos += 8
		if chunkSize < 0 || pos+chunkSize > len(data) {
			return Clip{}, fmt.Errorf("%w: chunk %q truncated", ErrInvalidWAV, chunkID)
		}
		switch chunkID {
		case "fmt ":
			if chunkSize < 16 {
				return Clip{}, fmt.Errorf("%w: fmt chunk too small", ErrInvalidWAV)
			}
			audioFmt = binary.LittleEndian.Uint16(data[pos : pos+2])
			channels = binary.LittleEndian.Uint16(data[pos+2 : pos+4])
			sampleRate = binary.LittleEndian.Uint32(data[pos+4 : pos+8])
			bitsPerSample = binary.LittleEndian.Uint16(data[pos+14 : pos+16])
		case "data":
			pcmBytes = data[pos : pos+chunkSize]
		}
		pos += chunkSize
		if chunkSize%2 == 1 && pos < len(data) {
			pos++
		}
	}
	if audioFmt != 1 || bitsPerSample != 16 || (channels != 1 && channels != 2) || sampleRate == 0 || len(pcmBytes) == 0 {
		return Clip{}, fmt.Errorf("%w: unsupported format (fmt=%d ch=%d bits=%d sr=%d)", ErrInvalidWAV, audioFmt, channels, bitsPerSample, sampleRate)
	}
	return extractMonoPCM16(pcmBytes, int(sampleRate), int(channels)), nil
}

func extractMonoPCM16(pcm []byte, sr, channels int) Clip {
	frameBytes := channels * 2
	frames := len(pcm) / frameBytes
	out := make([]int16, frames)
	for i := range frames {
		off := i * frameBytes
		s0 := int32(int16(binary.LittleEndian.Uint16(pcm[off : off+2])))
		if channels == 2 {
			s1 := int32(int16(binary.LittleEndian.Uint16(pcm[off+2 : off+4])))
			out[i] = int16((s0 + s1) / 2)
		} else {
			out[i] = int16(s0)
		}
	}
	return Clip{SampleRate: sr, Samples: out}
}

// WriteFile writes a mono PCM16 clip atomically to path.
func WriteFile(path string, sampleRate int, samples []int16) error {
	raw, err := EncodeWAV(sampleRate, samples)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ReadFile reads and decodes a WAV file enforcing MaxWAVFileBytes.
func ReadFile(path string) (Clip, error) {
	f, err := os.Open(path)
	if err != nil {
		return Clip{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxWAVFileBytes+1))
	if err != nil {
		return Clip{}, err
	}
	return DecodeWAV(data)
}

// Float32ToPCM16 converts normalized float32 [-1, 1] into S16_LE samples.
func Float32ToPCM16(src []float32) []int16 {
	out := make([]int16, len(src))
	for i, v := range src {
		if v < -1 {
			v = -1
		} else if v > 1 {
			v = 1
		}
		out[i] = int16(math.Round(float64(v) * 32767.0))
	}
	return out
}
