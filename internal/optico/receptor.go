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
	nivCol  [][4]float64 // níveis locais de cada coluna (do grupo de 4 da linha 0); nil = usar niv
}

// nivelDe devolve os níveis que valem para a célula i.
func (lg *leituraGrade) nivelDe(i int) [4]float64 {
	if lg.nivCol == nil {
		return lg.niv
	}
	return lg.nivCol[i%Colunas]
}

func receberGrade(qs []QuadroCamera) Resultado {
	vistos := map[int][]*leituraGrade{}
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
		// Níveis locais: cada grupo de 4 colunas da linha 0 tem os 4 níveis; cada coluna usa o
		// seu grupo e metade dos vizinhos (reflexo e cantos escuros variam ao longo da tela).
		grupos := Colunas / 4
		porGrupo := make([][4]float64, grupos)
		for c := 0; c < Colunas; c++ {
			porGrupo[c/4][nivel(c)] = vals[c]
		}
		nivCol := make([][4]float64, Colunas)
		for g := 0; g < grupos; g++ {
			var s [4]float64
			p := 0.0
			for d := -1; d <= 1; d++ {
				if g+d < 0 || g+d >= grupos {
					continue
				}
				w := 1.0
				if d != 0 {
					w = 0.5
				}
				for k := 0; k < 4; k++ {
					s[k] += w * porGrupo[g+d][k]
				}
				p += w
			}
			for k := 0; k < 4; k++ {
				s[k] /= p
			}
			for c := 4 * g; c < 4*g+4; c++ {
				nivCol[c] = s
			}
		}
		// Resíduo: cada célula da linha 0 contra os grupos vizinhos (sem o próprio). Quadro
		// misturado pela câmera não bate com os vizinhos.
		res := 0.0
		for c := 0; c < Colunas; c++ {
			g, s, p := c/4, 0.0, 0.0
			for _, h := range []int{g - 1, g + 1} {
				if h >= 0 && h < grupos {
					s += porGrupo[h][nivel(c)]
					p++
				}
			}
			d := vals[c] - s/p
			res += d * d
		}
		lg := &leituraGrade{res, niv, vals, nivCol}
		localOk := true
		for _, n := range nivCol {
			if n[1] <= n[0] || n[2] <= n[1] || n[3] <= n[2] {
				localOk = false
			}
		}
		if !localOk {
			lg.nivCol = nil
		}
		passo := (lg.niv[3] - lg.niv[0]) / 3
		if passo < 2 || lg.niv[1] <= lg.niv[0] || lg.niv[2] <= lg.niv[1] || lg.niv[3] <= lg.niv[2] {
			continue
		}
		if math.Sqrt(lg.residuo/Colunas) > 0.5*passo {
			continue // quadro de transição: a câmera pegou dois quadros misturados
		}
		// Número do quadro: média das 4 repetições de cada símbolo, cada uma na escala dos
		// níveis da sua coluna.
		var u [6]float64
		for k := 0; k < 6; k++ {
			for rep := 0; rep < 4; rep++ {
				i := Colunas + k + 6*rep
				u[k] += escalaNiveis(vals[i], lg.nivelDe(i)) / 4
			}
		}
		idx, confiavel := numeroQuadro(u, par)
		if !confiavel || idx%2 != par {
			continue
		}
		lg.residuo = lg.residuo / (passo * passo)
		vistos[idx] = append(vistos[idx], lg)
	}
	if vistos[0] == nil {
		return Resultado{Etapa: "sem_sincronia"}
	}
	// Treino: como a câmera vê cada célula em cada nível, na escala 0 a 3 da linha de calibração.
	var treino [][QuadrosTreino]float64
	for L := 0; L < QuadrosTreino; L++ {
		l := vistos[NumeroTreino(L)]
		if l == nil {
			treino = nil
			break
		}
		u := medianaGrade(l)
		if treino == nil {
			treino = make([][QuadrosTreino]float64, len(u))
		}
		for i, v := range u {
			treino[i][L] = v
		}
	}
	melhor := map[int]*leituraGrade{}
	for idx, l := range vistos {
		if idx < NumeroTreino(QuadrosTreino-1) {
			melhor[idx] = combinarGrade(l, treino)
		}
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

// combinarGrade junta as leituras de um mesmo quadro de dados (mediana por célula) e lê cada
// célula contra os níveis que ela mostrou nos quadros de treino. Sem treino, corrige a
// iluminação desigual a partir dos próprios dados (superfície suave e correção local).
func combinarGrade(l []*leituraGrade, treino [][QuadrosTreino]float64) *leituraGrade {
	u := medianaGrade(l)
	if treino != nil {
		// Cada célula é lida contra os seus próprios níveis de treino.
		for i := range u {
			t := treino[i]
			if t[1]-t[0] > 0.15 && t[2]-t[1] > 0.15 && t[3]-t[2] > 0.15 {
				u[i] = escalaNiveis(u[i], t)
			}
		}
	} else {
		corrigirIluminacao(u)
		corrigirLocal(u)
	}
	return &leituraGrade{residuo: l[0].residuo, niv: [4]float64{0, 1, 2, 3}, vals: u}
}

// escalaNiveis leva x para a escala 0 a 3, por interpolação entre os níveis medidos.
func escalaNiveis(x float64, niv [4]float64) float64 {
	k := 0
	for k < 2 && x > niv[k+1] {
		k++
	}
	return float64(k) + (x-niv[k])/math.Max(1e-9, niv[k+1]-niv[k])
}

// corrigirIluminacao ajusta a + b·x + c·y + d·x·y + e·x² + f·y² ao erro de classificação das
// células (x, y entre -1 e 1) e o subtrai, três vezes.
func corrigirIluminacao(u []float64) {
	base := func(i int) [6]float64 {
		x := 2*(float64(i%Colunas)+0.5)/Colunas - 1
		y := 2*(float64(i/Colunas)+0.5)/Linhas - 1
		return [6]float64{1, x, y, x * y, x * x, y * y}
	}
	for it := 0; it < 3; it++ {
		var A [6][7]float64
		for i, v := range u {
			s := math.Max(0, math.Min(3, math.Round(v)))
			e := v - s
			if math.Abs(e) > 0.45 {
				continue // muito ambíguo para ensinar alguma coisa
			}
			f := base(i)
			for r := 0; r < 6; r++ {
				for c := 0; c < 6; c++ {
					A[r][c] += f[r] * f[c]
				}
				A[r][6] += f[r] * e
			}
		}
		for r := 0; r < 6; r++ {
			A[r][r] += 1e-3 // regularização leve
		}
		coef, ok := resolver6(A)
		if !ok {
			return
		}
		for i := range u {
			f := base(i)
			for k := 0; k < 6; k++ {
				u[i] -= coef[k] * f[k]
			}
		}
	}
}

func resolver6(A [6][7]float64) ([6]float64, bool) {
	var x [6]float64
	for c := 0; c < 6; c++ {
		p := c
		for r := c + 1; r < 6; r++ {
			if math.Abs(A[r][c]) > math.Abs(A[p][c]) {
				p = r
			}
		}
		if math.Abs(A[p][c]) < 1e-12 {
			return x, false
		}
		A[c], A[p] = A[p], A[c]
		for r := 0; r < 6; r++ {
			if r != c {
				f := A[r][c] / A[c][c]
				for k := c; k < 7; k++ {
					A[r][k] -= f * A[c][k]
				}
			}
		}
	}
	for i := range x {
		x[i] = A[i][6] / A[i][i]
	}
	return x, true
}

// corrigirLocal tira o que sobra de iluminação desigual numa escala menor (um reflexo de
// lâmpada na tela): o erro de cada célula é estimado pela média do erro das vizinhas, com
// peso gaussiano de raio de duas células, só com as vizinhas que já estão bem classificadas.
func corrigirLocal(u []float64) {
	e := make([]float64, len(u))
	for it := 0; it < 3; it++ {
		for i, v := range u {
			e[i] = v - math.Max(0, math.Min(3, math.Round(v)))
		}
		corr := make([]float64, len(u))
		for i := range u {
			x, y := i%Colunas, i/Colunas
			s, p := 0.0, 0.0
			for dy := -3; dy <= 3; dy++ {
				for dx := -3; dx <= 3; dx++ {
					xx, yy := x+dx, y+dy
					if (dx == 0 && dy == 0) || xx < 0 || yy < 0 || xx >= Colunas || yy >= Linhas {
						continue
					}
					ev := e[yy*Colunas+xx]
					if math.Abs(ev) > 0.35 {
						continue
					}
					w := math.Exp(-float64(dx*dx+dy*dy) / 8)
					s += w * ev
					p += w
				}
			}
			if p > 1.5 {
				corr[i] = s / p
			}
		}
		for i := range u {
			u[i] -= corr[i]
		}
	}
}

// medianaGrade leva cada leitura para a escala dos níveis (0 a 3) pela própria linha de
// calibração e tira a mediana por célula entre as melhores leituras: descarta quadros em que a
// câmera pegou duas imagens misturadas (o sensor lê linha a linha).
func medianaGrade(l []*leituraGrade) []float64 {
	sort.Slice(l, func(i, j int) bool { return l[i].residuo < l[j].residuo })
	usar := l[:1]
	for _, lg := range l[1:] {
		if lg.residuo <= 3*l[0].residuo+0.01 && len(usar) < 7 {
			usar = append(usar, lg)
		}
	}
	n := len(l[0].vals)
	u := make([]float64, n)
	col := make([]float64, len(usar))
	for i := 0; i < n; i++ {
		for k, lg := range usar {
			col[k] = escalaNiveis(lg.vals[i], lg.nivelDe(i))
		}
		sort.Float64s(col)
		m := len(col)
		if m%2 == 1 {
			u[i] = col[m/2]
		} else {
			u[i] = (col[m/2-1] + col[m/2]) / 2
		}
	}
	return u
}

// numeroQuadro escolhe, entre os números possíveis com a paridade da linha 0 (dados de 0 a 255
// e os de treino), o mais perto dos 6 símbolos lidos. A paridade vem da linha de calibração,
// que é bem mais confiável que um símbolo isolado sob reflexo.
func numeroQuadro(u [6]float64, par int) (int, bool) {
	melhor, d1, d2 := -1, math.Inf(1), math.Inf(1)
	tenta := func(n int) {
		if n%2 != par {
			return
		}
		d := 0.0
		for k := 0; k < 6; k++ {
			e := u[k] - float64((n>>(2*(5-k)))&3)
			d += e * e
		}
		if d < d1 {
			melhor, d1, d2 = n, d, d1
		} else if d < d2 {
			d2 = d
		}
	}
	for n := 0; n < 256; n++ {
		tenta(n)
	}
	for L := 0; L < QuadrosTreino; L++ {
		tenta(NumeroTreino(L))
	}
	// Aceita se cada símbolo está, em média, a menos de meio nível e o segundo candidato fica
	// claramente mais longe.
	return melhor, d1 < 6*0.25 && d2-d1 > 0.5
}
