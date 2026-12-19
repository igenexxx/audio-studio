package fb

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestRGB565AndWaterfallBounds(t *testing.T) {
	px := RGB565(0x00, 0xd9, 0xff)
	rgba := RGB565ToRGBA(px)
	if rgba.A != 255 || rgba.B < 248 || rgba.G < 210 {
		t.Fatalf("unexpected RGBA expansion: %+v", rgba)
	}
	if WaterfallColor(-1) != ColBg {
		t.Fatal("negative WaterfallColor must clamp to ColBg")
	}
	if WaterfallColor(2.5) == ColBg {
		t.Fatal("high WaterfallColor should produce bright hot pixel")
	}
}

func TestCanvasDrawingAndPNGExport(t *testing.T) {
	c, err := NewCanvas("")
	if err != nil {
		t.Fatalf("NewCanvas headless: %v", err)
	}
	defer c.Close()

	c.Clear(ColBg)
	// Deliberately test out-of-bounds draws (must never panic).
	c.SetPixel(-5, -5, ColCyan)
	c.SetPixel(ScreenW+10, ScreenH+10, ColCyan)
	c.FillRect(-10, -10, 40, 30, ColSurface)
	c.DrawRect(0, 0, ScreenW, ScreenH, ColBorder)
	c.DrawLine(0, 0, ScreenW-1, ScreenH-1, ColEmerald)
	c.DrawText(10, 10, "AUDIO\nSTUDIO\x00", ColFg, 1)
	c.DrawTextCentered(ScreenW/2, 80, "96kHz", ColMagenta, 2)

	if c.PixelAt(-1, 0) != 0 || c.PixelAt(ScreenW, 0) != 0 {
		t.Fatal("out-of-bounds PixelAt must return 0")
	}
	if err := c.Flush(); err != nil {
		t.Fatalf("headless Flush failed: %v", err)
	}

	out := filepath.Join(t.TempDir(), "shot.png")
	if err := c.SavePNG(out, 1); err != nil {
		t.Fatalf("SavePNG failed: %v", err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}
	if img.Bounds().Dx() != ScreenW || img.Bounds().Dy() != ScreenH {
		t.Fatalf("png dimensions=%v, want %dx%d", img.Bounds(), ScreenW, ScreenH)
	}
}
