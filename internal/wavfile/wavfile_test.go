package wavfile

import (
	"errors"
	"testing"
)

func TestEncodeDecodeWAVRoundTrip(t *testing.T) {
	in := []int16{0, 1234, -4321, 32767, -32768, 512}
	raw, err := EncodeWAV(48000, in)
	if err != nil {
		t.Fatalf("EncodeWAV: %v", err)
	}
	clip, err := DecodeWAV(raw)
	if err != nil {
		t.Fatalf("DecodeWAV: %v", err)
	}
	if clip.SampleRate != 48000 || len(clip.Samples) != len(in) {
		t.Fatalf("unexpected clip header: sr=%d len=%d", clip.SampleRate, len(clip.Samples))
	}
	for i := range in {
		if clip.Samples[i] != in[i] {
			t.Fatalf("sample[%d]=%d, want %d", i, clip.Samples[i], in[i])
		}
	}
}

func TestPreTriggerRingWraparound(t *testing.T) {
	ring := NewPreTriggerRing(5)
	ring.Push([]int16{1, 2, 3})
	ring.Push([]int16{4, 5, 6, 7})
	got := ring.Snapshot(5)
	want := []int16{3, 4, 5, 6, 7}
	if len(got) != len(want) {
		t.Fatalf("len=%d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ring[%d]=%d, want %d", i, got[i], want[i])
		}
	}
}

func TestLibraryPathSandboxAndLifecycle(t *testing.T) {
	lib := NewLibrary(t.TempDir())

	// Adversarial path traversal inputs MUST fail with ErrUnsafeFilename.
	badNames := []string{"", "../evil.wav", "sub/file.wav", "..\\win.wav", "notwav.txt"}
	for _, bad := range badNames {
		if _, err := lib.ResolveSafePath(bad); !errors.Is(err, ErrUnsafeFilename) {
			t.Fatalf("ResolveSafePath(%q) got err=%v, want ErrUnsafeFilename", bad, err)
		}
		if err := lib.Delete(bad); !errors.Is(err, ErrUnsafeFilename) {
			t.Fatalf("Delete(%q) got err=%v, want ErrUnsafeFilename", bad, err)
		}
	}

	meta, err := lib.Save("test_clip", 16000, []int16{100, -100, 200}, ClipMeta{TopClass: "Pure_Tone_Sine"})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	anomMeta, err := lib.Save("anom_clip", 16000, []int16{50, -50, 80}, ClipMeta{TopClass: "Power_Tool_Drill", Source: SourceAnomaly})
	if err != nil {
		t.Fatalf("Save anomaly: %v", err)
	}
	if meta.Path != lib.SubdirForSource(SourceManual)+"/test_clip.wav" {
		t.Fatalf("manual clip saved to unexpected path: %s", meta.Path)
	}
	if anomMeta.Path != lib.SubdirForSource(SourceAnomaly)+"/anom_clip.wav" {
		t.Fatalf("anomaly clip saved to unexpected path: %s", anomMeta.Path)
	}
	items, err := lib.List()
	if err != nil || len(items) != 2 {
		t.Fatalf("List got %+v (err=%v)", items, err)
	}
	if err := lib.Delete(meta.Name); err != nil {
		t.Fatalf("Delete saved: %v", err)
	}
	if err := lib.Delete(anomMeta.Name); err != nil {
		t.Fatalf("Delete anomaly: %v", err)
	}
	items, _ = lib.List()
	if len(items) != 0 {
		t.Fatalf("expected empty library after delete, got %d", len(items))
	}
	if lib.Dir() == "" {
		t.Fatal("Library.Dir() must not be empty")
	}

	// Verify Float32ToPCM16, Clip.ToFloat32, DurationSec, and WriteFile/ReadFile roundtrip.
	pcm := Float32ToPCM16([]float32{-1.5, -0.5, 0, 0.5, 1.5})
	clipPath := lib.Dir() + "/direct.wav"
	if err := WriteFile(clipPath, 16000, pcm); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	readClip, err := ReadFile(clipPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if readClip.DurationSec() <= 0 || len(readClip.ToFloat32()) != len(pcm) {
		t.Fatalf("unexpected clip metadata: dur=%f len=%d", readClip.DurationSec(), len(readClip.Samples))
	}
	if _, err := EncodeWAV(0, pcm); !errors.Is(err, ErrInvalidWAV) {
		t.Fatalf("EncodeWAV(0) got err=%v, want ErrInvalidWAV", err)
	}
	if _, err := DecodeWAV([]byte("short")); !errors.Is(err, ErrInvalidWAV) {
		t.Fatalf("DecodeWAV short got err=%v, want ErrInvalidWAV", err)
	}
}

func FuzzWAVDecode(f *testing.F) {
	f.Add([]byte("RIFF\x24\x00\x00\x00WAVEfmt \x10\x00\x00\x00"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = DecodeWAV(data)
	})
}
