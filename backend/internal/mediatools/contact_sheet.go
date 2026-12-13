package mediatools

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"

	_ "golang.org/x/image/webp"
	_ "image/gif"
	_ "image/jpeg"
)

const (
	ContactSheetMaxSlots  = 36
	contactSheetMaxBytes  = 32 << 20
	contactSheetMaxPixels = 32 << 20
)

type ContactSheetLayout struct {
	Columns int
	Rows    int
}

// ResolveContactSheetLayout computes omitted axes from the requested count.
func ResolveContactSheetLayout(count, columns, rows int) (ContactSheetLayout, error) {
	if count < 2 || count > ContactSheetMaxSlots {
		return ContactSheetLayout{}, fmt.Errorf("请选择 2–%d 张图片拼接", ContactSheetMaxSlots)
	}
	if columns < 0 || rows < 0 || columns > ContactSheetMaxSlots || rows > ContactSheetMaxSlots {
		return ContactSheetLayout{}, fmt.Errorf("宫格行列数超出范围")
	}
	if columns == 0 && rows == 0 {
		columns = int(math.Ceil(math.Sqrt(float64(count))))
	}
	if columns == 0 {
		columns = (count + rows - 1) / rows
	}
	if rows == 0 {
		rows = (count + columns - 1) / columns
	}
	capacity := columns * rows
	if capacity < count {
		return ContactSheetLayout{}, fmt.Errorf("%d 列 × %d 行装不下 %d 张图片", columns, rows, count)
	}
	if capacity > ContactSheetMaxSlots {
		return ContactSheetLayout{}, fmt.Errorf("宫格最多 %d 格", ContactSheetMaxSlots)
	}
	return ContactSheetLayout{Columns: columns, Rows: rows}, nil
}

// ComposeContactSheet copies source pixels at native size in row-major order.
// Smaller images are centered with transparent padding. The PNG retains the
// decoded color precision; there is no stretching, cropping or JPEG recompression.
func ComposeContactSheet(ctx context.Context, count int, layout ContactSheetLayout, open func(int) (io.ReadCloser, error)) (data []byte, width, height int, err error) {
	layout, err = ResolveContactSheetLayout(count, layout.Columns, layout.Rows)
	if err != nil {
		return nil, 0, 0, err
	}
	var cell image.Point
	deepColor := false
	for i := range count {
		if err := ctx.Err(); err != nil {
			return nil, 0, 0, err
		}
		cfg, err := contactSheetImageConfig(ctx, open, i)
		if err != nil {
			return nil, 0, 0, fmt.Errorf("第 %d 格：%w", i+1, err)
		}
		cell.X, cell.Y = max(cell.X, cfg.Width), max(cell.Y, cfg.Height)
		switch cfg.ColorModel {
		case color.RGBA64Model, color.NRGBA64Model, color.Gray16Model:
			deepColor = true
		}
	}
	bounds := image.Rectangle{Max: image.Pt(cell.X*layout.Columns, cell.Y*layout.Rows)}
	if !contactSheetPixelSizeOK(bounds.Dx(), bounds.Dy()) {
		return nil, 0, 0, fmt.Errorf("按原尺寸拼图会得到 %d×%d，超过本地拼图像素上限；未自动缩放或裁切", bounds.Dx(), bounds.Dy())
	}
	var sheet draw.Image
	if deepColor {
		sheet = image.NewNRGBA64(bounds)
	} else {
		sheet = image.NewNRGBA(bounds)
	}
	for i := range count {
		if err := ctx.Err(); err != nil {
			return nil, 0, 0, err
		}
		src, err := readContactSheetTile(ctx, open, i)
		if err != nil {
			return nil, 0, 0, fmt.Errorf("第 %d 格：%w", i+1, err)
		}
		w, h := src.Bounds().Dx(), src.Bounds().Dy()
		if w > cell.X || h > cell.Y {
			return nil, 0, 0, fmt.Errorf("第 %d 格的图片已变化，请重新拼接", i+1)
		}
		x := i%layout.Columns*cell.X + (cell.X-w)/2
		y := i/layout.Columns*cell.Y + (cell.Y-h)/2
		draw.Draw(sheet, image.Rect(x, y, x+w, y+h), src, src.Bounds().Min, draw.Src)
	}
	var out bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&out, sheet); err != nil {
		return nil, 0, 0, err
	}
	return out.Bytes(), bounds.Dx(), bounds.Dy(), nil
}

func contactSheetPixelSizeOK(w, h int) bool {
	return w > 0 && h > 0 && w <= contactSheetMaxPixels/h
}

type contactSheetReader struct {
	context.Context
	io.Reader
}

func (r contactSheetReader) Read(p []byte) (int, error) {
	if err := r.Context.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

func contactSheetImageConfig(ctx context.Context, open func(int) (io.ReadCloser, error), i int) (image.Config, error) {
	r, err := open(i)
	if err != nil {
		return image.Config{}, err
	}
	defer r.Close()
	cfg, _, err := image.DecodeConfig(io.LimitReader(contactSheetReader{ctx, r}, contactSheetMaxBytes))
	if err != nil || !contactSheetPixelSizeOK(cfg.Width, cfg.Height) {
		return image.Config{}, fmt.Errorf("图片无法解码或像素过大，请换成尺寸适中的 JPG、PNG 或 WebP")
	}
	return cfg, nil
}

func readContactSheetTile(ctx context.Context, open func(int) (io.ReadCloser, error), i int) (image.Image, error) {
	r, err := open(i)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(contactSheetReader{ctx, r}, contactSheetMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("图片读取失败")
	}
	if len(data) > contactSheetMaxBytes {
		return nil, fmt.Errorf("单张图片不能超过 32 MB")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || !contactSheetPixelSizeOK(cfg.Width, cfg.Height) {
		return nil, fmt.Errorf("图片无法解码或像素过大")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("图片内容无法解码")
	}
	return img, nil
}
