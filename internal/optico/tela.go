// Package optico é a sonda do canal pela tela: o monitor transmite e uma câmera (celular,
// câmera de segurança, webcam) recebe. Três modos, do mais visível ao quase imperceptível:
//
//   - grade: quadros com células de 4 níveis de cinza, trocando 10 vezes por segundo;
//   - sutil: a mesma grade com contraste de poucos por cento, em pares complementares
//     (+δ e depois -δ), que se cancelam para o olho e para o conteúdo parado;
//   - brilho: a tela inteira varia o brilho em poucos por cento (codificação Manchester).
//
// A tela é simulada com 192 x 108 "pixels" (cada um representa um bloco de pixels reais) em
// luminância linear relativa, de 0 a 1, atualizada a 60 Hz.
package optico

import (
	"math"
	"math/rand/v2"
)

const (
	LarguraTela = 192
	AlturaTela  = 108
	Atualizacao = 60.0 // Hz
	PixelsTela  = LarguraTela * AlturaTela
)

// Conteudo é o que a tela mostra quando não há transmissão.
type Conteudo interface {
	// Quadro escreve em dst a imagem do quadro de atualização n.
	Quadro(n int, dst []float32)
}

// Conteudos na ordem dos relatórios.
var Conteudos = []struct{ ID, Nome string }{
	{"estatico", "área de trabalho parada"},
	{"digitacao", "digitação com cursor piscando"},
	{"rolagem", "leitura com rolagem de página"},
	{"video", "vídeo com cortes e transições"},
}

// NovoConteudo cria o conteúdo pedido, reprodutível pela semente.
func NovoConteudo(id string, semente uint64) Conteudo {
	r := rand.New(rand.NewPCG(semente, 0xc0))
	switch id {
	case "digitacao":
		return novaDigitacao(r)
	case "rolagem":
		return novaRolagem(r)
	case "video":
		return novoVideo(r)
	}
	return estatico{desktop(r)}
}

// desktop: fundo, janelas claras e linhas de texto.
func desktop(r *rand.Rand) []float32 {
	img := make([]float32, PixelsTela)
	fundo := float32(0.25 + 0.2*r.Float64())
	for i := range img {
		img[i] = fundo
	}
	for j := 0; j < 3; j++ {
		x0, y0 := r.IntN(LarguraTela/2), r.IntN(AlturaTela/2)
		w, h := 60+r.IntN(90), 40+r.IntN(50)
		for y := y0; y < min(AlturaTela, y0+h); y++ {
			for x := x0; x < min(LarguraTela, x0+w); x++ {
				img[y*LarguraTela+x] = 0.92
			}
		}
		texto(img, r, x0+3, y0+6, min(LarguraTela, x0+w)-3, min(AlturaTela, y0+h)-2)
	}
	return img
}

// texto desenha linhas de "palavras" escuras de 2 pixels de altura.
func texto(img []float32, r *rand.Rand, x0, y0, x1, y1 int) {
	for y := y0; y+2 <= y1; y += 5 {
		for x := x0; x < x1; {
			p := 2 + r.IntN(8)
			for xx := x; xx < min(x1, x+p); xx++ {
				img[y*LarguraTela+xx] = 0.15
				img[(y+1)*LarguraTela+xx] = 0.15
			}
			x += p + 2
		}
	}
}

type estatico struct{ img []float32 }

func (e estatico) Quadro(n int, dst []float32) { copy(dst, e.img) }

// digitacao: uma janela de texto onde aparecem cerca de 5 caracteres por segundo, com cursor
// piscando a cada 0,53 s.
type digitacao struct {
	base []float32
	x0   int
	y0   int
}

func novaDigitacao(r *rand.Rand) *digitacao {
	base := desktop(r)
	for y := 60; y < 104; y++ {
		for x := 20; x < 172; x++ {
			base[y*LarguraTela+x] = 0.95
		}
	}
	return &digitacao{base, 24, 64}
}

func (d *digitacao) posicao(i int) (int, int) {
	porLinha := (168 - d.x0) / 3
	return d.x0 + 3*(i%porLinha), d.y0 + 6*((i/porLinha)%6)
}

func (d *digitacao) Quadro(n int, dst []float32) {
	copy(dst, d.base)
	chars := n / 12
	ini := max(0, chars-6*((168-d.x0)/3)) // a área rola quando enche
	for i := ini; i < chars; i++ {
		if i%7 == 6 {
			continue // espaço
		}
		x, y := d.posicao(i - ini)
		for yy := y; yy < y+3; yy++ {
			dst[yy*LarguraTela+x] = 0.1
			dst[yy*LarguraTela+x+1] = 0.1
		}
	}
	if (n/32)%2 == 0 {
		x, y := d.posicao(chars - ini)
		for yy := y; yy < y+4; yy++ {
			dst[yy*LarguraTela+x] = 0.05
		}
	}
}

// rolagem: uma página longa de texto que rola 30 linhas de pixel em 0,4 s a cada 2 a 4 s.
type rolagem struct {
	pagina []float32
	altura int
	inicio []int // quadro de início de cada rolagem
}

func novaRolagem(r *rand.Rand) *rolagem {
	h := AlturaTela * 12
	pg := make([]float32, LarguraTela*h)
	for i := range pg {
		pg[i] = 0.95
	}
	for y := 4; y+2 < h; y += 5 {
		for x := 10; x < LarguraTela-10; {
			p := 2 + r.IntN(8)
			for xx := x; xx < min(LarguraTela-10, x+p); xx++ {
				pg[y*LarguraTela+xx] = 0.15
				pg[(y+1)*LarguraTela+xx] = 0.15
			}
			x += p + 2
		}
	}
	var ini []int
	for n := 60; n < 60*600; n += 120 + r.IntN(120) {
		ini = append(ini, n)
	}
	return &rolagem{pg, h, ini}
}

func (s *rolagem) Quadro(n int, dst []float32) {
	desloc := 0.0
	for _, i := range s.inicio {
		if n < i {
			break
		}
		desloc += 30 * math.Min(1, float64(n-i)/24)
	}
	off := int(desloc) % (s.altura - AlturaTela)
	copy(dst, s.pagina[off*LarguraTela:(off+AlturaTela)*LarguraTela])
}

// video: cenas com padrões que se movem, cortes secos e algumas transições com escurecimento.
type cena struct {
	inicio           int
	kx, ky, w, fase  [3]float64
	media, amplitude float64
	escurecerNaSaida bool
}

type video struct{ cenas []cena }

func novoVideo(r *rand.Rand) *video {
	var cs []cena
	for n := 0; n < 60*600; n += 150 + r.IntN(210) {
		c := cena{inicio: n, media: 0.3 + 0.3*r.Float64(), amplitude: 0.1 + 0.15*r.Float64(), escurecerNaSaida: r.IntN(3) == 0}
		for k := 0; k < 3; k++ {
			c.kx[k] = (r.Float64() - 0.5) * 0.2
			c.ky[k] = (r.Float64() - 0.5) * 0.2
			c.w[k] = (r.Float64() - 0.5) * 3
			c.fase[k] = r.Float64() * 2 * math.Pi
		}
		cs = append(cs, c)
	}
	return &video{cs}
}

func (v *video) Quadro(n int, dst []float32) {
	i := 0
	for i+1 < len(v.cenas) && v.cenas[i+1].inicio <= n {
		i++
	}
	c := v.cenas[i]
	ganho := 1.0
	if i+1 < len(v.cenas) && c.escurecerNaSaida {
		if falta := v.cenas[i+1].inicio - n; falta < 30 {
			ganho = float64(falta) / 30
		}
	}
	if i > 0 && v.cenas[i-1].escurecerNaSaida {
		if passou := n - c.inicio; passou < 30 {
			ganho = float64(passou) / 30
		}
	}
	t := float64(n) / Atualizacao
	for y := 0; y < AlturaTela; y++ {
		for x := 0; x < LarguraTela; x++ {
			s := 0.0
			for k := 0; k < 3; k++ {
				s += math.Sin(c.kx[k]*float64(x) + c.ky[k]*float64(y) + c.w[k]*t + c.fase[k])
			}
			l := (c.media + c.amplitude*s/1.5) * ganho
			dst[y*LarguraTela+x] = float32(math.Max(0.01, math.Min(0.98, l)))
		}
	}
}
