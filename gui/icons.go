package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"
)

// Os ícones são desenhados em código (sem arquivos binários no repositório):
// um círculo colorido com um "sinal de proibido" — e um cadeado quando travado.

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
		bg = color.NRGBA{0xe8, 0x59, 0x0c, 0xff} // laranja
	case iconLocked:
		bg = color.NRGBA{0xc9, 0x2a, 0x2a, 0xff} // vermelho
	case iconOffline:
		bg = color.NRGBA{0x55, 0x58, 0x5f, 0xff}
	default:
		bg = color.NRGBA{0x86, 0x8e, 0x96, 0xff} // cinza
	}
	b := renderIcon(64, bg, s == iconLocked)
	iconCache[s] = b
	return b
}

// appIconPNG é o ícone da janela/aplicativo.
func appIconPNG() []byte {
	return renderIcon(256, color.NRGBA{0xe8, 0x59, 0x0c, 0xff}, false)
}

// renderIcon desenha o ícone com antialiasing por supersampling (4x4).
func renderIcon(size int, bg color.NRGBA, locked bool) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const ss = 4
	white := color.NRGBA{0xff, 0xff, 0xff, 0xff}

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					// Coordenadas normalizadas em [-1, 1].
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

// samplePixel decide a cor de um ponto (u, v) ∈ [-1,1]². ok=false = transparente.
func samplePixel(u, v float64, bg, fg color.NRGBA, locked bool) (color.NRGBA, bool) {
	d := math.Hypot(u, v)
	if d > 0.96 {
		return color.NRGBA{}, false
	}
	if locked {
		// Cadeado: corpo retangular + alça em arco.
		if u > -0.42 && u < 0.42 && v > -0.05 && v < 0.55 {
			return fg, true
		}
		ad := math.Hypot(u, v+0.05)
		if v < -0.05 && ad > 0.2 && ad < 0.34 {
			return fg, true
		}
		return bg, true
	}
	// Sinal de "proibido": anel + barra diagonal.
	if d > 0.5 && d < 0.68 {
		return fg, true
	}
	if d < 0.6 && math.Abs(u-v)/math.Sqrt2 < 0.09 {
		return fg, true
	}
	return bg, true
}
