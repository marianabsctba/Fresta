package optico

import (
	"math"
	"math/rand/v2"
)

// Modelo da câmera (cada parte é uma suposição a validar com vídeo real):
//   - a tela ocupa na imagem f·L·cos(θ)/d por f·A/d pixels (f = distância focal em pixels);
//   - a luminância da tela cai com o ângulo (IPS) e muito mais com filtro de privacidade;
//   - a luz ambiente refletida na tela soma um véu que reduz o contraste;
//   - a exposição integra os quadros de atualização que caem dentro dela;
//   - o ganho automático compensa tela escura, mas multiplica o ruído;
//   - ruído de disparo e de leitura no sensor, curva gama e 8 bits na saída;
//   - compressão de vídeo modelada como zona morta temporal: variação menor que o limiar
//     em relação ao quadro anterior não é gravada.
// A imagem simulada tem no máximo a resolução da tela simulada; quando a câmera teria mais
// pixels, o ruído é reduzido na proporção (média de vários pixels reais).

// Tela física de referência: monitor de 24 polegadas, 250 cd/m² no branco.
const (
	LarguraTelaM = 0.53
	AlturaTelaM  = 0.30
	BrancoCd     = 250.0
	refletancia  = 0.02 // tela fosca
)

// Camera do receptor.
type Camera struct {
	Nome         string
	FocalPx      float64 // distância focal em pixels
	FPS          float64
	Exposicao    float64 // segundos
	GanhoShot    float64 // unidades de 10 bits por elétron, inverso
	RuidoLeitura float64 // em unidades de 10 bits
	GanhoMax     float64
	Desfoque     float64 // sigma em pixels da câmera
}

var (
	Celular    = Camera{Nome: "celular", FocalPx: 1500, FPS: 30, Exposicao: 1.0 / 60, GanhoShot: 20, RuidoLeitura: 1.5, GanhoMax: 16, Desfoque: 0.7}
	Vigilancia = Camera{Nome: "câmera de segurança", FocalPx: 1100, FPS: 25, Exposicao: 1.0 / 50, GanhoShot: 10, RuidoLeitura: 3, GanhoMax: 32, Desfoque: 1.0}
)

// Cena de uma rodada.
type Cena struct {
	Camera     Camera
	Conteudo   string
	Distancia  float64 // metros
	Angulo     float64 // graus, horizontal, em relação à perpendicular da tela
	Lux        float64 // iluminação ambiente na tela
	PPM        float64 // diferença de relógio da câmera
	Semente    uint64
	Inicio     float64 // segundos de gravação antes do sinal
	Sobra      float64 // segundos depois
	Compressao float64 // zona morta temporal em níveis de 8 bits (0 = vídeo sem perda)

	// Controles de defesa.
	FiltroPrivacidade bool
}

// CenaPadrao: celular de frente a 1 m, escritório (300 lux), área de trabalho parada.
func CenaPadrao() Cena {
	return Cena{Camera: Celular, Conteudo: "estatico", Distancia: 1, Lux: 300, Semente: 1, Inicio: 0.5, Sobra: 0.5}
}

// Transmissividade da tela no ângulo dado.
func Transmissividade(angulo float64, filtro bool) float64 {
	a := math.Abs(angulo)
	t := 1 - 0.3*math.Pow(a/60, 2) // IPS: perde cerca de 30% a 60 graus
	if filtro {
		// Película de privacidade (microlâminas): perde 30% de frente e quase tudo além de 30 graus.
		t *= 0.7 * math.Max(0.003, 1-math.Pow(a/32, 2))
	}
	return math.Max(0, t)
}

// QuadroCamera é uma imagem da câmera, recortada na tela (registro geométrico perfeito).
type QuadroCamera struct {
	Pix  []float32 // 0 a 255
	L, A int
	T    float64 // início da exposição, no relógio da câmera
}

// Renderizador produz os quadros da tela (conteúdo + transmissão), com cache curto.
type Renderizador struct {
	cont  Conteudo
	tx    Transmissao
	n0    int
	cache map[int][]float32
}

func NovoRenderizador(tx Transmissao, conteudo string, semente uint64, inicio float64) *Renderizador {
	return &Renderizador{NovoConteudo(conteudo, semente), tx, int(math.Round(inicio * Atualizacao)), map[int][]float32{}}
}

// Quadro devolve o quadro de atualização m (contado do início da gravação).
func (r *Renderizador) Quadro(m int) []float32 {
	if q, ok := r.cache[m]; ok {
		return q
	}
	for k := range r.cache {
		if k < m-4 {
			delete(r.cache, k)
		}
	}
	q := make([]float32, PixelsTela)
	r.cont.Quadro(m, q)
	if r.tx != nil {
		r.tx.Aplicar(m-r.n0, q)
	}
	QuantizarMonitor(q)
	r.cache[m] = q
	return q
}

// Filmar grava a tela durante a transmissão inteira.
func Filmar(tx Transmissao, c Cena) []QuadroCamera {
	rnd := rand.New(rand.NewPCG(c.Semente, 0xca))
	rruido := rand.New(rand.NewPCG(c.Semente, 0xcb))
	ren := NovoRenderizador(tx, c.Conteudo, c.Semente, c.Inicio)
	cam := c.Camera
	d := math.Max(0.1, c.Distancia)

	// Geometria.
	wc := cam.FocalPx * LarguraTelaM * math.Cos(c.Angulo*math.Pi/180) / d
	hc := cam.FocalPx * AlturaTelaM / d
	wi := int(math.Max(1, math.Min(LarguraTela, math.Round(wc))))
	hi := int(math.Max(1, math.Min(AlturaTela, math.Round(hc))))
	k := math.Max(1, wc/float64(wi)*hc/float64(hi)) // pixels reais por pixel simulado
	sigma := cam.Desfoque * float64(wi) / math.Max(wc, 1)

	// Fotometria.
	T := Transmissividade(c.Angulo, c.FiltroPrivacidade)
	refl := refletancia * c.Lux / math.Pi
	G := math.Max(0.25, math.Min(cam.GanhoMax, 250/(BrancoCd*T+refl)))
	escala := G * 0.8 / 250

	dur := c.Inicio + c.Sobra
	if tx != nil {
		dur += tx.Duracao()
	}
	fase := rnd.Float64()
	nq := int(dur*cam.FPS) - 1
	saida := make([]QuadroCamera, 0, nq)
	acum := make([]float32, PixelsTela)
	var anterior []float32
	for j := 0; j < nq; j++ {
		t0 := (float64(j) + fase) / cam.FPS * (1 + c.PPM/1e6)
		t1 := t0 + cam.Exposicao
		for i := range acum {
			acum[i] = 0
		}
		for m := int(t0 * Atualizacao); float64(m)/Atualizacao < t1; m++ {
			a := math.Max(t0, float64(m)/Atualizacao)
			b := math.Min(t1, float64(m+1)/Atualizacao)
			if b <= a {
				continue
			}
			w := float32((b - a) / cam.Exposicao)
			for i, v := range ren.Quadro(m) {
				acum[i] += w * v
			}
		}
		img := caixa(acum, LarguraTela, AlturaTela, wi, hi)
		if sigma > 0.3 {
			img = desfocar(img, wi, hi, sigma)
		}
		for i, v := range img {
			e := math.Min(1, (float64(v)*BrancoCd*T+refl)*escala)
			s := 1023 * e
			varianca := G*s/cam.GanhoShot + G*G*cam.RuidoLeitura*cam.RuidoLeitura
			s += rruido.NormFloat64() * math.Sqrt(varianca/k)
			s = math.Max(0, math.Min(1023, s))
			o := 255 * math.Pow(s/1023, 1/2.2)
			if k < 1.5 {
				o = math.Round(o)
			} else {
				o += rruido.NormFloat64() * math.Sqrt(1/12.0/k)
			}
			img[i] = float32(o)
		}
		if c.Compressao > 0 && anterior != nil {
			for i := range img {
				if math.Abs(float64(img[i]-anterior[i])) < c.Compressao {
					img[i] = anterior[i]
				}
			}
		}
		anterior = img
		saida = append(saida, QuadroCamera{Pix: img, L: wi, A: hi, T: float64(j) / cam.FPS})
	}
	return saida
}

// caixa reduz a imagem pela média das áreas (dw <= sw, dh <= sh).
func caixa(src []float32, sw, sh, dw, dh int) []float32 {
	if dw == sw && dh == sh {
		return append([]float32(nil), src...)
	}
	h := make([]float32, dw*sh)
	reduzir(sw, dw, func(o int, i int, w float64) {
		for y := 0; y < sh; y++ {
			h[y*dw+o] += float32(w) * src[y*sw+i]
		}
	})
	out := make([]float32, dw*dh)
	reduzir(sh, dh, func(o int, i int, w float64) {
		for x := 0; x < dw; x++ {
			out[o*dw+x] += float32(w) * h[i*dw+x]
		}
	})
	return out
}

// reduzir chama f(saida, entrada, peso) com os pesos da média por área de n para m amostras.
func reduzir(n, m int, f func(o, i int, w float64)) {
	s := float64(n) / float64(m)
	for o := 0; o < m; o++ {
		a, b := float64(o)*s, float64(o+1)*s
		for i := int(a); i < n && float64(i) < b; i++ {
			w := math.Min(b, float64(i+1)) - math.Max(a, float64(i))
			if w > 0 {
				f(o, i, w/s)
			}
		}
	}
}

func desfocar(img []float32, w, h int, sigma float64) []float32 {
	raio := int(math.Ceil(3 * sigma))
	ker := make([]float64, 2*raio+1)
	soma := 0.0
	for i := range ker {
		x := float64(i - raio)
		ker[i] = math.Exp(-x * x / (2 * sigma * sigma))
		soma += ker[i]
	}
	for i := range ker {
		ker[i] /= soma
	}
	tmp := make([]float32, len(img))
	out := make([]float32, len(img))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			s := 0.0
			for k, kv := range ker {
				xx := min(w-1, max(0, x+k-raio))
				s += kv * float64(img[y*w+xx])
			}
			tmp[y*w+x] = float32(s)
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			s := 0.0
			for k, kv := range ker {
				yy := min(h-1, max(0, y+k-raio))
				s += kv * float64(tmp[yy*w+x])
			}
			out[y*w+x] = float32(s)
		}
	}
	return out
}
