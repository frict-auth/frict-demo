// Command crop keeps pixel rows TOP to BOTTOM (exclusive) of the PNG FILE, in place.
//
// Usage: crop FILE TOP BOTTOM
package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"strconv"
)

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: crop FILE TOP BOTTOM")
		os.Exit(2)
	}
	if err := crop(os.Args[1], os.Args[2], os.Args[3]); err != nil {
		fmt.Fprintln(os.Stderr, "crop:", err)
		os.Exit(1)
	}
}

func crop(file, top, bottom string) error {
	y0, err := strconv.Atoi(top)
	if err != nil {
		return err
	}
	y1, err := strconv.Atoi(bottom)
	if err != nil {
		return err
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil {
		return err
	}
	b := img.Bounds()
	if y0 < 0 || y0 >= y1 || y1 > b.Dy() {
		return fmt.Errorf("rows %d to %d outside the image's %d rows", y0, y1, b.Dy())
	}
	sub := img.(interface {
		SubImage(image.Rectangle) image.Image
	}).SubImage(image.Rect(b.Min.X, b.Min.Y+y0, b.Max.X, b.Min.Y+y1))
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, sub); err != nil {
		return err
	}
	return os.WriteFile(file, out.Bytes(), 0o644)
}
