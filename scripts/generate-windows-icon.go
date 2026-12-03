//go:build ignore

// Converts the owner supplied PNG mark to the Windows icon container consumed
// by rsrc. This is a packaging transform, not a redraw of the brand asset.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"os"

	"golang.org/x/image/draw"
)

func main() {
	if len(os.Args) != 3 {
		panic("usage: go run generate-windows-icon.go source.png output.ico")
	}
	input, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer input.Close()
	source, err := png.Decode(input)
	if err != nil {
		panic(err)
	}
	sizes := []int{16, 32, 48, 256}
	images := make([][]byte, len(sizes))
	for i, size := range sizes {
		canvas := image.NewRGBA(image.Rect(0, 0, size, size))
		// The source mark includes its black tile; preserve its proportions.
		innerWidth := size * source.Bounds().Dx() / max(source.Bounds().Dx(), source.Bounds().Dy())
		bounds := image.Rect((size-innerWidth)/2, 0, (size+innerWidth)/2, size)
		draw.CatmullRom.Scale(canvas, bounds, source, source.Bounds(), draw.Src, nil)
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, canvas); err != nil {
			panic(err)
		}
		images[i] = encoded.Bytes()
	}
	var ico bytes.Buffer
	_ = binary.Write(&ico, binary.LittleEndian, uint16(0))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(len(sizes)))
	offset := uint32(6 + 16*len(sizes))
	for i, size := range sizes {
		width := byte(size)
		height := byte(size) // 0 represents 256 in ICO.
		ico.Write([]byte{width, height, 0, 0})
		_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
		_ = binary.Write(&ico, binary.LittleEndian, uint16(32))
		_ = binary.Write(&ico, binary.LittleEndian, uint32(len(images[i])))
		_ = binary.Write(&ico, binary.LittleEndian, offset)
		offset += uint32(len(images[i]))
	}
	for _, data := range images {
		ico.Write(data)
	}
	if err := os.WriteFile(os.Args[2], ico.Bytes(), 0644); err != nil {
		panic(err)
	}
	fmt.Printf("wrote %s (%d bytes)\n", os.Args[2], ico.Len())
}
