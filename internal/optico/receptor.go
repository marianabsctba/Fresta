package optico

import (
	"math"
	"sort"

	"fresta/internal/enlace"
)

// Resultado de uma recepção pela câmera.
type Resultado struct {
	Etapa      string // ok, sem_sincronia, cabecalho ou corpo
	Carga      []byte
	Brutos     []byte // fluxo lido, antes da correção
	Lidos      []bool // quais bytes do fluxo a câmera chegou a ver
	Corrigidos int
}

// Receber decodifica a gravação no modo pedido. A câmera é suposta já apontada e recortada
// na tela (o registro geométrico é um problema resolvido, ver o Panthera Sussurro).
func Receber(m Modo, qs []QuadroCamera, exposicao float64) Resultado {
	if len(qs) == 0 {
		return Resultado{Etapa: "sem_sincronia"}
	}
	switch m.ID {
	case "grade":
		return receberGrade(qs)
	case "sutil":
		return receberSutil(m, qs, exposicao)
	case "brilho":
		return receberBrilho(m, qs, exposicao)
	}
	return Resultado{Etapa: "sem_sincronia"}
}

// leitor devolve os primeiros n bytes do fluxo, a confiança de cada um e se foi visto.
type leitor func(n int) ([]byte, []float64, []bool)

func finalizar(ler leitor) Resultado {
	b, c, v := ler(enlace.CabNoAr)
	cab, err := enlace.LerCabecalho(b, c)
	if err != nil {
		return Resultado{Etapa: "cabecalho", Brutos: b, Lidos: v}
	}
	total := enlace.TotalNoAr(cab.Tamanho)
	b, c, v = ler(total)
	r := Resultado{Brutos: b, Lidos: v}
	carga, corr, err := enlace.LerCorpo(b[enlace.CabNoAr:], c[enlace.CabNoAr:], cab)
	r.Corrigidos = corr
	if err != nil {
		r.Etapa = "corpo"
		return r
	}
	r.Etapa = "ok"
	r.Carga = carga
	return r
}

// amostra faz interpolação bilinear com centros de pixel em i+0,5.
func amostra(q QuadroCamera, x, y float64) float64 {
	x = math.Max(0, math.Min(float64(q.L)-1, x-0.5))
	y = math.Max(0, math.Min(float64(q.A)-1, y-0.5))
	x0, y0 := int(x), int(y)
	x1, y1 := min(q.L-1, x0+1), min(q.A-1, y0+1)
	fx, fy := x-float64(x0), y-float64(y0)
	a := float64(q.Pix[y0*q.L+x0])*(1-fx) + float64(q.Pix[y0*q.L+x1])*fx
	b := float64(q.Pix[y1*q.L+x0])*(1-fx) + float64(q.Pix[y1*q.L+x1])*fx
	return a*(1-fy) + b*fy
}

// celulas mede o valor médio do miolo de cada célula da grade.
func celulas(q QuadroCamera) []float64 {
	sx := float64(q.L) / LarguraTela
	sy := float64(q.A) / AlturaTela
	v := make([]float64, Linhas*Colunas)
	for r := 0; r < Linhas; r++ {
		for c := 0; c < Colunas; c++ {
			x0 := (float64(c*Celula) + 2) * sx
			x1 := (float64((c+1)*Celula) - 2) * sx
			y0 := (float64(TopoGrade+r*Celula) + 2) * sy
			y1 := (float64(TopoGrade+(r+1)*Celula) - 2) * sy
			s := 0.0
			for i := 0; i < 3; i++ {
				for j := 0; j < 3; j++ {
					s += amostra(q, x0+(x1-x0)*(float64(i)+0.5)/3, y0+(y1-y0)*(float64(j)+0.5)/3)
				}
			}
			v[r*Colunas+c] = s / 9
		}
	}
	return v
}

// ----- grade visível -----

type leituraGrade struct {
	residuo float64
	niv     [4]float64
	vals    []float64
}

func receberGrade(qs []QuadroCamera) Resultado {
	melhor := map[int]*leituraGrade{}
	for _, q := range qs {
		vals := celulas(q)
		// Calibração pela linha 0. A paridade do quadro sai da ordem dos níveis: crescente nos
		// quadros pares, decrescente nos ímpares.
		var soma [4]float64
		for c := 0; c < Colunas; c++ {
			soma[c%4] += vals[c]
		}
		par := 0
		if soma[0] > soma[3] {
			par = 1
		}
		nivel := func(c int) int {
			if par == 1 {
				return 3 - c%4
			}
			return c % 4
		}
		var niv [4]float64
		for c := 0; c < 4; c++ {
			niv[nivel(c)] = soma[c] / (Colunas / 4)
		}
		res := 0.0
		for c := 0; c < Colunas; c++ {
			d := vals[c] - niv[nivel(c)]
			res += d * d
		}
		lg := &leituraGrade{res, niv, vals}
		passo := (lg.niv[3] - lg.niv[0]) / 3
		if passo < 2 || lg.niv[1] <= lg.niv[0] || lg.niv[2] <= lg.niv[1] || lg.niv[3] <= lg.niv[2] {
			continue
		}
		if math.Sqrt(lg.residuo/Colunas) > 0.2*passo {
			continue // quadro de transição: a câmera pegou dois quadros misturados
		}
		// Número do quadro: média das 4 repetições de cada símbolo.
		idx := 0
		confiavel := true
		for k := 0; k < 6; k++ {
			s := 0.0
			for rep := 0; rep < 4; rep++ {
				s += vals[Colunas+k+6*rep]
			}
			sim, conf := classificar(s/4, lg.niv)
			if conf < 0.3 {
				confiavel = false
			}
			idx = idx<<2 | sim
		}
		if !confiavel || idx%2 != par {
			continue
		}
		lg.residuo = lg.residuo / (passo * passo)
		if a := melhor[idx]; a == nil || lg.residuo < a.residuo {
			melhor[idx] = lg
		}
	}
	if melhor[0] == nil {
		return Resultado{Etapa: "sem_sincronia"}
	}
	return finalizar(func(n int) ([]byte, []float64, []bool) {
		b := make([]byte, n)
		c := make([]float64, n)
		v := make([]bool, n)
		for i := 0; i < n; i++ {
			lg := melhor[i/BytesPorQuadroGrade]
			if lg == nil {
				continue
			}
			o := 2*Colunas + 4*(i%BytesPorQuadroGrade)
			conf := math.Inf(1)
			for s := 0; s < 4; s++ {
				sim, cf := classificar(lg.vals[o+s], lg.niv)
				b[i] = b[i]<<2 | byte(sim)
				conf = math.Min(conf, cf)
			}
			c[i] = conf
			v[i] = true
		}
		return b, c, v
	})
}

// classificar devolve o nível mais próximo e a margem para o segundo mais próximo, em passos.
func classificar(x float64, niv [4]float64) (int, float64) {
	d := make([]float64, 4)
	melhor := 0
	for i := range niv {
		d[i] = math.Abs(x - niv[i])
		if d[i] < d[melhor] {
			melhor = i
		}
	}
	seg := math.Inf(1)
	for i := range d {
		if i != melhor {
			seg = math.Min(seg, d[i])
		}
	}
	passo := math.Max(1e-9, (niv[3]-niv[0])/3)
	return melhor, (seg - d[melhor]) / passo
}

// ----- utilidades de tempo (sutil e brilho) -----

// janelas acha rápido os quadros cuja exposição cabe inteira num intervalo de tempo.
type janelas struct {
	t   []float64
	exp float64
}

// media devolve a média de f(j) ponderada pela parte de cada exposição que cai em [a, b).
// Quadros que pegam só um pedaço do intervalo entram com peso menor; exige pelo menos meio
// quadro de exposição dentro do intervalo.
func (w janelas) media(a, b float64, f func(j int) float64) (float64, bool) {
	i := sort.SearchFloat64s(w.t, a-w.exp)
	s, peso := 0.0, 0.0
	for ; i < len(w.t) && w.t[i] < b; i++ {
		ov := math.Min(b, w.t[i]+w.exp) - math.Max(a, w.t[i])
		if ov <= 0 {
			continue
		}
		p := ov / w.exp
		s += p * f(i)
		peso += p
	}
	if peso < 0.5 {
		return 0, false
	}
	return s / peso, true
}

// bitsParaLeitor monta o leitor de bytes a partir de uma função que mede o bit k
// (valor suave: sinal = bit, módulo = confiança; ok = falso se não houve quadro para medir).
func bitsParaLeitor(bit func(k int) (float64, bool)) leitor {
	return func(n int) ([]byte, []float64, []bool) {
		b := make([]byte, n)
		c := make([]float64, n)
		v := make([]bool, n)
		for i := 0; i < n; i++ {
			conf := math.Inf(1)
			visto := true
			for k := 0; k < 8; k++ {
				s, ok := bit(8*i + k)
				if !ok {
					visto = false
					s = 0
				}
				b[i] <<= 1
				if s > 0 {
					b[i] |= 1
				}
				conf = math.Min(conf, math.Abs(s))
			}
			c[i] = conf
			v[i] = visto
		}
		return b, c, v
	}
}

// ----- grade sutil -----

func receberSutil(m Modo, qs []QuadroCamera, exp float64) Resultado {
	w := janelas{exp: exp}
	vals := make([][]float64, len(qs))
	ref := make([]float64, len(qs))
	for j, q := range qs {
		w.t = append(w.t, q.T)
		vals[j] = celulas(q)
		for c := 0; c < Colunas; c++ {
			ref[j] += vals[j][c] / Colunas
		}
	}
	P := float64(m.Periodo) / Atualizacao
	meio := P / 2
	dif := func(tau float64, p int, f func(j int) float64) (float64, bool) {
		a, ok1 := w.media(tau+float64(p)*P, tau+float64(p)*P+meio, f)
		b, ok2 := w.media(tau+float64(p)*P+meio, tau+float64(p+1)*P, f)
		return a - b, ok1 && ok2
	}
	// Sincronismo: a linha de referência sobe na primeira metade e desce na segunda.
	melhorTau, melhorS := 0.0, 0.0
	fim := math.Min(3, w.t[len(w.t)-1])
	for tau := 0.0; tau < fim; tau += 1.0 / 240 {
		s := 0.0
		for p := 0; p < 4; p++ {
			if d, ok := dif(tau, p, func(j int) float64 { return ref[j] }); ok {
				s += d
			}
		}
		if s > melhorS {
			melhorTau, melhorS = tau, s
		}
	}
	if melhorS <= 0 {
		return Resultado{Etapa: "sem_sincronia"}
	}
	amp := map[int]float64{}
	return finalizar(bitsParaLeitor(func(k int) (float64, bool) {
		p := k / BitsPorPeriodoSutil
		cel := Colunas + k%BitsPorPeriodoSutil
		if _, ok := amp[p]; !ok {
			d, ok := dif(melhorTau, p, func(j int) float64 { return ref[j] })
			if !ok || d <= 0 {
				d = math.NaN()
			}
			amp[p] = d
		}
		if math.IsNaN(amp[p]) {
			return 0, false
		}
		d, ok := dif(melhorTau, p, func(j int) float64 { return vals[j][cel] })
		return d / amp[p], ok
	}))
}

// ----- brilho da tela -----

func receberBrilho(m Modo, qs []QuadroCamera, exp float64) Resultado {
	w := janelas{exp: exp}
	g := make([]float64, len(qs))
	for j, q := range qs {
		w.t = append(w.t, q.T)
		// Média do miolo da imagem (80%).
		s, n := 0.0, 0
		for y := q.A / 10; y < q.A-q.A/10 || (n == 0 && y < q.A); y++ {
			for x := q.L / 10; x < q.L-q.L/10 || (x < q.L && q.L < 3); x++ {
				s += float64(q.Pix[y*q.L+x])
				n++
			}
		}
		g[j] = s / float64(max(1, n))
	}
	// Remove a variação lenta do conteúdo com uma média móvel de 1 s.
	fps := float64(len(qs)) / math.Max(1e-9, w.t[len(w.t)-1]+1/30.0)
	raio := max(1, int(fps/2))
	rel := make([]float64, len(g))
	for j := range g {
		a, b := max(0, j-raio), min(len(g), j+raio+1)
		s := 0.0
		for _, v := range g[a:b] {
			s += v
		}
		mm := s / float64(b-a)
		rel[j] = g[j]/math.Max(mm, 1e-9) - 1
	}
	Tb := float64(m.Periodo) / Atualizacao
	meio := Tb / 2
	f := func(j int) float64 { return rel[j] }
	suave := func(tau float64, k int) (float64, bool) {
		a, ok1 := w.media(tau+float64(k)*Tb, tau+float64(k)*Tb+meio, f)
		b, ok2 := w.media(tau+float64(k)*Tb+meio, tau+float64(k+1)*Tb, f)
		return a - b, ok1 && ok2
	}
	melhorTau, melhorS := 0.0, 0.0
	fim := math.Min(3, w.t[len(w.t)-1])
	for tau := 0.0; tau < fim; tau += 1.0 / 240 {
		s := 0.0
		for k, b := range Barker {
			if d, ok := suave(tau, k); ok {
				s += float64(b) * d
			}
		}
		if s > melhorS {
			melhorTau, melhorS = tau, s
		}
	}
	ref := melhorS / float64(len(Barker))
	if ref <= 0 {
		return Resultado{Etapa: "sem_sincronia"}
	}
	return finalizar(bitsParaLeitor(func(k int) (float64, bool) {
		d, ok := suave(melhorTau, len(Barker)+k)
		return d / ref, ok
	}))
}
