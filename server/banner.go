package main

import (
	"errors"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

func renderBanner(source, output string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	config, _, err := image.DecodeConfig(input)
	if err != nil {
		return err
	}
	if config.Width < 1 || config.Height < 1 {
		return errors.New("invalid image size")
	}
	scale := min(2, 1920/float64(config.Width), 1600/float64(config.Height))
	if scale < 1.15 {
		return errors.New("using original image size")
	}
	if _, err := input.Seek(0, io.SeekStart); err != nil {
		return err
	}
	original, _, err := image.Decode(input)
	if err != nil {
		return err
	}
	banner := image.NewRGBA(image.Rect(0, 0, int(float64(config.Width)*scale), int(float64(config.Height)*scale)))
	draw.CatmullRom.Scale(banner, banner.Bounds(), original, original.Bounds(), draw.Src, nil)
	temp, err := os.CreateTemp(filepath.Dir(output), "mirai-banner-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	err = jpeg.Encode(temp, banner, &jpeg.Options{Quality: 91})
	closeErr := temp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(temp.Name(), output)
}
