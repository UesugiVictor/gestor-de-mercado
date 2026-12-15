// gerar-icone desenha o ícone do app em PNG puro Go (recursos/appicon.png).
// O build.sh converte para .icns com sips/iconutil.
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

const tamanho = 1024
const super = 2 // supersampling para bordas suaves

func main() {
	img := image.NewRGBA(image.Rect(0, 0, tamanho, tamanho))
	for y := 0; y < tamanho; y++ {
		for x := 0; x < tamanho; x++ {
			var r, g, b, a float64
			for sy := 0; sy < super; sy++ {
				for sx := 0; sx < super; sx++ {
					fx := (float64(x) + (float64(sx)+0.5)/super) / tamanho
					fy := (float64(y) + (float64(sy)+0.5)/super) / tamanho
					cr, cg, cb, ca := pixel(fx, fy)
					r += cr
					g += cg
					b += cb
					a += ca
				}
			}
			n := float64(super * super)
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(r / n), G: uint8(g / n), B: uint8(b / n), A: uint8(a / n),
			})
		}
	}
	caminho := filepath.Join("recursos", "appicon.png")
	if err := os.MkdirAll("recursos", 0755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	arq, err := os.Create(caminho)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer arq.Close()
	if err := png.Encode(arq, img); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("ícone gerado:", caminho)
}

// pixel devolve a cor em coordenadas normalizadas [0,1].
func pixel(x, y float64) (r, g, b, a float64) {
	// fundo: quadrado arredondado com gradiente azul (mesma família do Orby)
	if dentroDoQuadradoArredondado(x, y, 0.04, 0.96, 0.20) {
		t := y
		r = mix(59, 29, t)
		g = mix(130, 78, t)
		b = mix(246, 216, t)
		a = 255
	} else {
		return 0, 0, 0, 0
	}
	// carrinho de compras branco
	if coberturaCarrinho(x, y) > 0.5 {
		return 255, 255, 255, a
	}
	return r, g, b, a
}

func mix(a, b, t float64) float64 { return a + (b-a)*t }

func dentroDoQuadradoArredondado(x, y, min, max, raio float64) bool {
	if x < min || x > max || y < min || y > max {
		return false
	}
	cx := math.Max(min+raio, math.Min(x, max-raio))
	cy := math.Max(min+raio, math.Min(y, max-raio))
	dx, dy := x-cx, y-cy
	return dx*dx+dy*dy <= raio*raio || (x >= min+raio && x <= max-raio) || (y >= min+raio && y <= max-raio)
}

func coberturaCarrinho(x, y float64) float64 {
	const traço = 0.036
	cob := 0.0
	// cabo: (0.20,0.28) → (0.30,0.28) → (0.34,0.40)
	cob = math.Max(cob, 1-distSegmento(x, y, 0.20, 0.28, 0.30, 0.28)/traço)
	cob = math.Max(cob, 1-distSegmento(x, y, 0.30, 0.28, 0.34, 0.40)/traço)
	// cesto: trapézio (0.34,0.40)-(0.82,0.40)-(0.76,0.64)-(0.40,0.64)
	cob = math.Max(cob, 1-distSegmento(x, y, 0.34, 0.40, 0.82, 0.40)/traço)
	cob = math.Max(cob, 1-distSegmento(x, y, 0.82, 0.40, 0.76, 0.64)/traço)
	cob = math.Max(cob, 1-distSegmento(x, y, 0.76, 0.64, 0.40, 0.64)/traço)
	cob = math.Max(cob, 1-distSegmento(x, y, 0.40, 0.64, 0.34, 0.40)/traço)
	// rodas
	if d := math.Hypot(x-0.46, y-0.74); d < 0.05 {
		cob = math.Max(cob, 1)
	} else if d < 0.05+traço*0.4 {
		cob = math.Max(cob, 0.5)
	}
	if d := math.Hypot(x-0.70, y-0.74); d < 0.05 {
		cob = math.Max(cob, 1)
	} else if d < 0.05+traço*0.4 {
		cob = math.Max(cob, 0.5)
	}
	return math.Max(0, math.Min(1, cob))
}

func distSegmento(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	t := ((px-ax)*dx + (py-ay)*dy) / (dx*dx + dy*dy)
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
}
