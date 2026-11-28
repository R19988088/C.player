// 生成 Windows 图标：把一张 1024/1536 的方形 PNG 裁到实际图形边界，
// 再缩放成多尺寸写进 .ico（PNG 压缩条目，Vista 以后都认）。
//
// 用法：go run ./_dev/icon <源 PNG> <输出 .ico>

package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"

	xdraw "golang.org/x/image/draw"
)

var sizes = []int{256, 128, 64, 48, 32, 16}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "用法: icon <源 PNG> <输出 .ico>")
		os.Exit(2)
	}
	src, err := loadPNG(os.Args[1])
	if err != nil {
		fail(err)
	}
	box := alphaBounds(src)
	// 裁成正方形（以图形中心为准），再留一点边
	side := box.Dx()
	if box.Dy() > side {
		side = box.Dy()
	}
	cx, cy := box.Min.X+box.Dx()/2, box.Min.Y+box.Dy()/2
	pad := side / 40
	crop := image.Rect(cx-side/2-pad, cy-side/2-pad, cx+side/2+pad, cy+side/2+pad)

	var entries []entry
	for _, s := range sizes {
		img := image.NewRGBA(image.Rect(0, 0, s, s))
		xdraw.CatmullRom.Scale(img, img.Bounds(), src, crop, draw.Src, nil)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			fail(err)
		}
		entries = append(entries, entry{size: s, data: buf.Bytes()})
	}
	if err := writeICO(os.Args[2], entries); err != nil {
		fail(err)
	}
	fmt.Printf("已写出 %s（%d 个尺寸，裁切 %v）\n", os.Args[2], len(entries), crop)
}

type entry struct {
	size int
	data []byte
}

func loadPNG(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	rgba := image.NewRGBA(img.Bounds())
	draw.Draw(rgba, rgba.Bounds(), img, img.Bounds().Min, draw.Src)
	return rgba, nil
}

func alphaBounds(img image.Image) image.Rectangle {
	b := img.Bounds()
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a > 24 {
				if x < minX {
					minX = x
				}
				if y < minY {
					minY = y
				}
				if x >= maxX {
					maxX = x + 1
				}
				if y >= maxY {
					maxY = y + 1
				}
			}
		}
	}
	if maxX <= minX || maxY <= minY {
		return b
	}
	return image.Rect(minX, minY, maxX, maxY)
}

func writeICO(path string, es []entry) error {
	var out bytes.Buffer
	binary.Write(&out, binary.LittleEndian, uint16(0)) // reserved
	binary.Write(&out, binary.LittleEndian, uint16(1)) // type: icon
	binary.Write(&out, binary.LittleEndian, uint16(len(es)))

	offset := 6 + 16*len(es)
	for _, e := range es {
		w := byte(e.size)
		if e.size >= 256 {
			w = 0
		}
		out.WriteByte(w)
		out.WriteByte(w)
		out.WriteByte(0) // 调色板数
		out.WriteByte(0) // 保留
		binary.Write(&out, binary.LittleEndian, uint16(1))  // planes
		binary.Write(&out, binary.LittleEndian, uint16(32)) // bpp
		binary.Write(&out, binary.LittleEndian, uint32(len(e.data)))
		binary.Write(&out, binary.LittleEndian, uint32(offset))
		offset += len(e.data)
	}
	for _, e := range es {
		out.Write(e.data)
	}
	return os.WriteFile(path, out.Bytes(), 0o644)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "错误:", err)
	os.Exit(1)
}
