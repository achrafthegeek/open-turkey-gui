package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"
)

// Icons are drawn in code (no binary files in the repo): a colored circle with
// a "no entry" sign, or a padlock when locked.

type iconState int

const (
	iconIdle iconState = iota
	iconActive
	iconLocked
	iconOffline
)

var (
	iconCache   = map[iconState][]byte{}
	iconCacheMu sync.Mutex
)

func trayIconPNG(s iconState) []byte {
	iconCacheMu.Lock()
	defer iconCacheMu.Unlock()
	if b, ok := iconCache[s]; ok {
		return b
	}
	var bg color.NRGBA
	switch s {
	case iconActive:
		bg = color.NRGBA{0xe8, 0x59, 0x0c, 0xff} // orange
	case iconLocked:
		bg = color.NRGBA{0xc9, 0x2a, 0x2a, 0xff} // red
	case iconOffline:
		bg = color.NRGBA{0x55, 0x58, 0x5f, 0xff}
	default:
		bg = color.NRGBA{0x86, 0x8e, 0x96, 0xff} // gray
	}
	b := renderIcon(64, bg, s == iconLocked)
	iconCache[s] = b
	return b
}

// appIconPNG is the window/application icon.
func appIconPNG() []byte {
	return renderIcon(256, color.NRGBA{0xe8, 0x59, 0x0c, 0xff}, false)
}

// renderIcon draws the icon, antialiased by 4x4 supersampling.
func renderIcon(size int, bg color.NRGBA, locked bool) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const ss = 4
	white := color.NRGBA{0xff, 0xff, 0xff, 0xff}

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					// Normalized coordinates in [-1, 1].
					u := (float64(x)+(float64(sx)+0.5)/ss)/float64(size)*2 - 1
					v := (float64(y)+(float64(sy)+0.5)/ss)/float64(size)*2 - 1
					c, ok := samplePixel(u, v, bg, white, locked)
					if !ok {
						continue
					}
					r += float64(c.R)
					g += float64(c.G)
					b += float64(c.B)
					a += 255
				}
			}
			n := float64(ss * ss)
			if a == 0 {
				continue
			}
			cov := a / 255
			img.SetNRGBA(x, y, color.NRGBA{
				uint8(r / cov), uint8(g / cov), uint8(b / cov), uint8(a / n),
			})
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

// samplePixel picks the color of point (u, v) ∈ [-1,1]². ok=false means transparent.
func samplePixel(u, v float64, bg, fg color.NRGBA, locked bool) (color.NRGBA, bool) {
	d := math.Hypot(u, v)
	if d > 0.96 {
		return color.NRGBA{}, false
	}
	if locked {
		// Padlock: rectangular body + arched shackle.
		if u > -0.42 && u < 0.42 && v > -0.05 && v < 0.55 {
			return fg, true
		}
		ad := math.Hypot(u, v+0.05)
		if v < -0.05 && ad > 0.2 && ad < 0.34 {
			return fg, true
		}
		return bg, true
	}
	// "No entry" sign: ring + diagonal bar.
	if d > 0.5 && d < 0.68 {
		return fg, true
	}
	if d < 0.6 && math.Abs(u-v)/math.Sqrt2 < 0.09 {
		return fg, true
	}
	return bg, true
}
