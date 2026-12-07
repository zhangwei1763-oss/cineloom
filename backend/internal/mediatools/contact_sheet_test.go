package mediatools

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"strings"
	"testing"
)

func TestComposeContactSheetPreservesNativePixelsAndDepth(t *testing.T) {
	source := make([][]byte, 9)
	pixel := color.NRGBA64{R: 11234, G: 34214, B: 50121, A: 52345}
	for i := range source {
		im := image.NewNRGBA64(image.Rect(0, 0, 3, 4))
		if i == 4 {
			im = image.NewNRGBA64(image.Rect(0, 0, 1, 1))
		}
		im.SetNRGBA64(0, 0, pixel)
		if i == 8 {
			im.SetNRGBA64(2, 3, color.NRGBA64{R: 65535, A: 65535})
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, im); err != nil {
			t.Fatal(err)
		}
		source[i] = buf.Bytes()
	}
	read := func(i int) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(source[i])), nil }
	out, w, h, err := ComposeContactSheet(context.Background(), len(source), ContactSheetLayout{}, read)
	if err != nil || w != 9 || h != 12 {
		t.Fatalf("layout %dx%d: %v", w, h, err)
	}
	decoded, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	grid, ok := decoded.(*image.NRGBA64)
	if !ok {
		t.Fatalf("lost precision: %T", decoded)
	}
	if got := grid.NRGBA64At(4, 5); got != pixel {
		t.Fatalf("center tile pixel value changed: %#v", got)
	}
	if got := grid.NRGBA64At(3, 4); got.A != 0 {
		t.Fatalf("center tile padding is not transparent: %#v", got)
	}
	if got := grid.NRGBA64At(8, 11); got.R != 65535 || got.A != 65535 {
		t.Fatalf("last native pixel is missing: %#v", got)
	}
	_, _, _, err = ComposeContactSheet(context.Background(), len(source), ContactSheetLayout{}, func(i int) (io.ReadCloser, error) {
		if i == 6 {
			return nil, fmt.Errorf("暂未完成")
		}
		return read(i)
	})
	if err == nil || !strings.Contains(err.Error(), "第 7 格") {
		t.Fatalf("missing source did not identify its slot: %v", err)
	}
}

func TestResolveContactSheetLayoutUsesActualCount(t *testing.T) {
	for _, tc := range []struct{ count, columns, rows, wantColumns, wantRows int }{
		{2, 0, 0, 2, 1}, {4, 0, 0, 2, 2}, {5, 0, 0, 3, 2}, {6, 0, 0, 3, 2},
		{6, 2, 0, 2, 3}, {6, 0, 1, 6, 1}, {9, 0, 0, 3, 3}, {36, 0, 0, 6, 6},
	} {
		got, err := ResolveContactSheetLayout(tc.count, tc.columns, tc.rows)
		if err != nil || got != (ContactSheetLayout{tc.wantColumns, tc.wantRows}) {
			t.Fatalf("%+v got %+v, %v", tc, got, err)
		}
	}
	for _, invalid := range [][3]int{{1, 0, 0}, {37, 0, 0}, {6, 2, 2}, {4, 9, 9}} {
		if _, err := ResolveContactSheetLayout(invalid[0], invalid[1], invalid[2]); err == nil {
			t.Fatalf("invalid layout accepted: %v", invalid)
		}
	}
}
