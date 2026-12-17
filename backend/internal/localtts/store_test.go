package localtts

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makePCM16WAV(durationSec int, sampleRate int) []byte {
	numSamples := durationSec * sampleRate
	dataSize := numSamples * 2
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(dataSize))
	buf.Write(make([]byte, dataSize))
	return buf.Bytes()
}

func TestStoreImportRenameDeleteAndPreview(t *testing.T) {
	dataDir := t.TempDir()
	wavBytes := makePCM16WAV(3, 24000)

	store, err := New(Options{
		DataDir: dataDir,
		Transcode: func(_ context.Context, _ string, dstPath string) (int64, error) {
			if err := os.WriteFile(dstPath, wavBytes, 0o600); err != nil {
				return 0, err
			}
			return 3000, nil
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	voice, err := store.Import(context.Background(), "旁白 男声 01", bytes.NewReader([]byte("dummy")), "clip.mp3")
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if voice.ID == "" || voice.Name != "旁白 男声 01" || voice.DurationMs != 3000 {
		t.Fatalf("unexpected voice: %+v", voice)
	}
	if !safeIDPattern.MatchString(voice.ID) {
		t.Fatalf("voice ID is not safe ASCII: %q", voice.ID)
	}

	// Duplicate display name must be rejected.
	if _, err := store.Import(context.Background(), "旁白 男声 01", bytes.NewReader([]byte("dummy")), "clip.wav"); err == nil {
		t.Fatal("expected duplicate display name rejection")
	}

	// OpenAudio serves the regular WAV file and rejects traversal.
	f, info, err := store.OpenAudio(voice.ID)
	if err != nil {
		t.Fatalf("OpenAudio: %v", err)
	}
	_ = f.Close()
	if info.Size() != int64(len(wavBytes)) {
		t.Fatalf("audio size = %d, want %d", info.Size(), len(wavBytes))
	}
	if _, _, err := store.OpenAudio("../evil"); !errors.Is(err, ErrVoiceNotFound) {
		t.Fatalf("expected ErrVoiceNotFound for traversal, got %v", err)
	}

	// Rename keeps the stable ID and WAV file untouched.
	renamed, err := store.Rename(voice.ID, "纪录片旁白")
	if err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if renamed.ID != voice.ID || renamed.Name != "纪录片旁白" {
		t.Fatalf("unexpected renamed voice: %+v", renamed)
	}

	// Delete removes metadata and WAV file.
	if err := store.Delete(voice.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, _, err := store.OpenAudio(voice.ID); !errors.Is(err, ErrVoiceNotFound) {
		t.Fatalf("expected ErrVoiceNotFound after delete, got %v", err)
	}
	list, err := store.List()
	if err != nil || len(list) != 0 {
		t.Fatalf("expected empty list after delete, got %+v err=%v", list, err)
	}
}

func TestStoreMigratesLegacyVoicesIdempotently(t *testing.T) {
	dataDir := t.TempDir()
	legacyDir := t.TempDir()
	wavBytes := makePCM16WAV(2, 24000)
	if err := os.WriteFile(filepath.Join(legacyDir, "01.wav"), wavBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := New(Options{DataDir: dataDir, LegacyVoicesDir: legacyDir})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	voices, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(voices) != 1 || voices[0].ID != "01" || voices[0].DurationMs != 2000 {
		t.Fatalf("expected migrated voice 01 (2000ms), got %+v", voices)
	}

	// Reopening does not duplicate migrated voice.
	store2, err := New(Options{DataDir: dataDir, LegacyVoicesDir: legacyDir})
	if err != nil {
		t.Fatalf("New second: %v", err)
	}
	voices2, err := store2.List()
	if err != nil || len(voices2) != 1 {
		t.Fatalf("expected 1 voice after reload, got %+v err=%v", voices2, err)
	}
}

func makeSynthPCM16WAV(sampleRate int, speechAmp float64, floorAmp float64) []byte {
	total := sampleRate * 2
	dataSize := total * 2
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(dataSize))
	for i := 0; i < total; i++ {
		// First 30% pause (floor), remaining 70% speech tone.
		amp := speechAmp
		if i < total*3/10 {
			amp = floorAmp
		}
		v := amp * math.Sin(2*math.Pi*440*float64(i)/float64(sampleRate))
		s := int16(math.Max(-32768, math.Min(32767, math.Round(v*32767))))
		_ = binary.Write(&buf, binary.LittleEndian, s)
	}
	return buf.Bytes()
}

func TestInspectWAVQualityWarning(t *testing.T) {
	dir := t.TempDir()

	clean := filepath.Join(dir, "clean.wav")
	_ = os.WriteFile(clean, makeSynthPCM16WAV(24000, 0.25, 0.0002), 0o600)
	if warn := inspectWAVQualityWarning(clean); warn != "" {
		t.Fatalf("expected no warning for clean wav, got %q", warn)
	}

	noisy := filepath.Join(dir, "noisy.wav")
	_ = os.WriteFile(noisy, makeSynthPCM16WAV(24000, 0.25, 0.04), 0o600)
	if warn := inspectWAVQualityWarning(noisy); !strings.Contains(warn, "底噪偏高") {
		t.Fatalf("expected high noise floor warning, got %q", warn)
	}

	quiet := filepath.Join(dir, "quiet.wav")
	_ = os.WriteFile(quiet, makeSynthPCM16WAV(24000, 0.02, 0.0001), 0o600)
	if warn := inspectWAVQualityWarning(quiet); !strings.Contains(warn, "音量偏低") {
		t.Fatalf("expected low volume warning, got %q", warn)
	}
}
