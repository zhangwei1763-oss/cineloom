package mediatools

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
)

const (
	storyboardGridCols    = 3
	storyboardGridRows    = 3
	storyboardTileCount   = storyboardGridCols * storyboardGridRows
	storyboardTileMaxEdge = 420
	storyboardGridGapPx   = 4
	storyboardJPEGQuality = 84
)

// BuildSegmentStoryboardSheet extracts 9 evenly spaced keyframes (1..9 across the
// segment timeline) from a split video segment and composites them into a single
// crisp 3x3 JPEG storyboard grid in pure Go so multimodal vision models and video
// generators can observe the complete intermediate action trajectory without extra
// ffmpeg filters.
func BuildSegmentStoryboardSheet(ctx context.Context, segPath string, durationMs int64, workDir string, outPath string) (*ExtractedFrame, error) {
	if durationMs <= 0 {
		facts, err := ProbeLocal(ctx, segPath)
		if err != nil {
			return nil, err
		}
		durationMs = facts.VideoDurationMs
		if durationMs <= 0 {
			durationMs = facts.DurationMs
		}
	}
	if durationMs <= 0 {
		return nil, ErrInvalidMedia
	}

	sampleTimes := StoryboardSampleTimesMs(durationMs)
	extracted, err := ExtractVideoFrames(ctx, segPath, workDir, "", sampleTimes)
	if err != nil {
		return nil, err
	}
	if extracted == nil || len(extracted.Frames) == 0 {
		return nil, fmt.Errorf("%w：未能提取九宫格关键帧", ErrMediaProcessFailed)
	}

	tiles := make([]image.Image, 0, len(extracted.Frames))
	for _, f := range extracted.Frames {
		img, decodeErr := decodeImageFile(f.Path)
		if decodeErr != nil {
			continue
		}
		tiles = append(tiles, img)
	}
	if len(tiles) == 0 {
		return nil, fmt.Errorf("%w：解码九宫格关键帧失败", ErrMediaProcessFailed)
	}
	for len(tiles) < storyboardTileCount {
		tiles = append(tiles, tiles[len(tiles)-1])
	}
	if len(tiles) > storyboardTileCount {
		tiles = tiles[:storyboardTileCount]
	}

	srcBounds := tiles[0].Bounds()
	tileW, tileH := fitStoryboardTileSize(srcBounds.Dx(), srcBounds.Dy(), storyboardTileMaxEdge)
	canvasW := tileW*storyboardGridCols + storyboardGridGapPx*(storyboardGridCols-1)
	canvasH := tileH*storyboardGridRows + storyboardGridGapPx*(storyboardGridRows-1)
	canvas := image.NewRGBA(image.Rect(0, 0, canvasW, canvasH))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.RGBA{R: 18, G: 18, B: 22, A: 255}}, image.Point{}, draw.Src)

	for i := 0; i < storyboardTileCount; i++ {
		row := i / storyboardGridCols
		col := i % storyboardGridCols
		px := col * (tileW + storyboardGridGapPx)
		py := row * (tileH + storyboardGridGapPx)
		scaled := resizeBilinearRGBA(tiles[i], tileW, tileH)
		draw.Draw(canvas, image.Rect(px, py, px+tileW, py+tileH), scaled, image.Point{}, draw.Src)
		drawTileIndexBadge(canvas, px+6, py+6, i+1)
	}

	if err := os.MkdirAll(filepath.Dir(outPath), 0o750); err != nil {
		return nil, err
	}
	outFile, err := os.Create(outPath)
	if err != nil {
		return nil, err
	}
	encodeErr := jpeg.Encode(outFile, canvas, &jpeg.Options{Quality: storyboardJPEGQuality})
	closeErr := outFile.Close()
	if encodeErr != nil {
		_ = os.Remove(outPath)
		return nil, encodeErr
	}
	if closeErr != nil {
		_ = os.Remove(outPath)
		return nil, closeErr
	}
	info, err := os.Stat(outPath)
	if err != nil || info.Size() <= 0 {
		return nil, fmt.Errorf("%w：九宫格拼图写入失败", ErrMediaProcessFailed)
	}
	return &ExtractedFrame{
		TimeMs: sampleTimes[0],
		Path:   outPath,
		Mime:   "image/jpeg",
		Size:   info.Size(),
		Width:  canvasW,
		Height: canvasH,
	}, nil
}

// StoryboardSampleTimesMs returns 9 monotonic timestamps across [0, durationMs]
// for 3x3 storyboard grid action-trajectory understanding.
func StoryboardSampleTimesMs(durationMs int64) []int64 {
	if durationMs <= 0 {
		return []int64{0}
	}
	if durationMs <= 450 {
		return []int64{0, durationMs / 2}
	}
	ratios := [storyboardTileCount]float64{0.04, 0.15, 0.26, 0.38, 0.50, 0.62, 0.74, 0.85, 0.94}
	out := make([]int64, 0, storyboardTileCount)
	for _, r := range ratios {
		t := int64(float64(durationMs) * r)
		if t < 0 {
			t = 0
		}
		if t >= durationMs {
			t = durationMs - 40
		}
		if t < 0 {
			t = 0
		}
		if len(out) == 0 || t > out[len(out)-1] {
			out = append(out, t)
		}
	}
	return out
}

func fitStoryboardTileSize(srcW, srcH, maxEdge int) (int, int) {
	if srcW <= 0 || srcH <= 0 {
		return 320, 180
	}
	if srcW <= maxEdge && srcH <= maxEdge {
		return evenDim(srcW), evenDim(srcH)
	}
	if srcW >= srcH {
		w := maxEdge
		h := (srcH * maxEdge) / srcW
		return evenDim(w), evenDim(h)
	}
	h := maxEdge
	w := (srcW * maxEdge) / srcH
	return evenDim(w), evenDim(h)
}

func evenDim(v int) int {
	if v < 32 {
		return 32
	}
	if v%2 != 0 {
		return v - 1
	}
	return v
}

func decodeImageFile(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}

func resizeBilinearRGBA(src image.Image, dstW, dstH int) *image.RGBA {
	sb := src.Bounds()
	srcW := sb.Dx()
	srcH := sb.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	if srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 {
		return dst
	}
	for y := 0; y < dstH; y++ {
		sy := float64(y)*float64(srcH-1)/float64(max(1, dstH-1)) + float64(sb.Min.Y)
		y0 := int(sy)
		y1 := min(y0+1, sb.Max.Y-1)
		wy := sy - float64(y0)
		for x := 0; x < dstW; x++ {
			sx := float64(x)*float64(srcW-1)/float64(max(1, dstW-1)) + float64(sb.Min.X)
			x0 := int(sx)
			x1 := min(x0+1, sb.Max.X-1)
			wx := sx - float64(x0)

			r00, g00, b00, a00 := src.At(x0, y0).RGBA()
			r10, g10, b10, a10 := src.At(x1, y0).RGBA()
			r01, g01, b01, a01 := src.At(x0, y1).RGBA()
			r11, g11, b11, a11 := src.At(x1, y1).RGBA()

			blend := func(c00, c10, c01, c11 uint32) uint8 {
				top := float64(c00)*(1-wx) + float64(c10)*wx
				bot := float64(c01)*(1-wx) + float64(c11)*wx
				val := top*(1-wy) + bot*wy
				return uint8(val / 257.0)
			}
			dst.SetRGBA(x, y, color.RGBA{
				R: blend(r00, r10, r01, r11),
				G: blend(g00, g10, g01, g11),
				B: blend(b00, b10, b01, b11),
				A: blend(a00, a10, a01, a11),
			})
		}
	}
	return dst
}

// drawTileIndexBadge draws a crisp high-contrast 1..9 digit badge in the top-left
// corner of each tile so vision and video models unambiguously read 3x3 order.
func drawTileIndexBadge(dst *image.RGBA, x, y, index int) {
	const badgeW, badgeH = 22, 22
	bg := color.RGBA{R: 15, G: 23, B: 42, A: 225}
	fg := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	draw.Draw(dst, image.Rect(x, y, x+badgeW, y+badgeH), &image.Uniform{C: bg}, image.Point{}, draw.Over)

	glyphs := map[int][7]string{
		1: {"..#..", ".##..", "..#..", "..#..", "..#..", "..#..", ".###."},
		2: {".###.", "#...#", "....#", "..##.", ".#...", "#....", "#####"},
		3: {"####.", "....#", "....#", ".###.", "....#", "....#", "####."},
		4: {"...#.", "..##.", ".#.#.", "#..#.", "#####", "...#.", "...#."},
		5: {"#####", "#....", "####.", "....#", "....#", "#...#", ".###."},
		6: {".###.", "#....", "####.", "#...#", "#...#", "#...#", ".###."},
		7: {"#####", "....#", "...#.", "..#..", ".#...", ".#...", ".#..."},
		8: {".###.", "#...#", "#...#", ".###.", "#...#", "#...#", ".###."},
		9: {".###.", "#...#", "#...#", ".####", "....#", "....#", ".###."},
	}
	rows, ok := glyphs[index]
	if !ok {
		return
	}
	ox := x + 6
	oy := y + 4
	for ry, row := range rows {
		for rx, ch := range row {
			if ch == '#' {
				draw.Draw(dst, image.Rect(ox+rx*2, oy+ry*2, ox+rx*2+2, oy+ry*2+2), &image.Uniform{C: fg}, image.Point{}, draw.Src)
			}
		}
	}
}
