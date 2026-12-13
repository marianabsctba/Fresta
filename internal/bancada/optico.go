package bancada

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"runtime"
	"sync"
	"sync/atomic"

	"fresta/internal/defesa"
	"fresta/internal/enlace"
	"fresta/internal/optico"
)

// CargaOptica: 64 bytes, o tamanho de uma chave privada ou de um punhado de senhas.
const CargaOptica = 64

// EnsaioOptico é uma transmissão pela tela.
type EnsaioOptico struct {
	Exp    string
	Modo   optico.Modo
	Linha  string // rótulo da condição (vira linha da tabela)
	Numero float64
	Cena   optico.Cena
}

// MedidaOptica é o resultado de um ensaio óptico.
type MedidaOptica struct {
	EnsaioOptico
	Sucesso  bool
	Etapa    string
	ErroByte float64 // fração de bytes errados entre os que a câmera viu, antes da correção
	Goodput  float64
	Duracao  float64
}

// ExperimentosOpticos na ordem do relatório.
var ExperimentosOpticos = []Experimento{
	{"opt_linha_de_base", "Linha de base", "Até onde cada modo chega com um celular de frente para a tela?"},
	{"opt_angulo", "Ângulo e filtro de privacidade", "Uma película de privacidade impede a leitura por uma câmera de lado (2 m)?"},
	{"opt_vigilancia", "Câmera de segurança", "Uma câmera de vigilância no teto, a 30 graus, consegue ler a tela?"},
	{"opt_conteudo", "Conteúdo da tela", "O que está na tela durante a transmissão atrapalha o canal (1 m)?"},
	{"opt_compressao", "Compressão do vídeo da câmera", "A compressão do vídeo gravado apaga a modulação (1 m)?"},
	{"opt_luz", "Luz ambiente", "Reflexo de luz forte na tela reduz o canal (2 m)?"},
	{"opt_contraste", "Contraste x perceptibilidade", "Quanto contraste os modos discretos precisam, e uma pessoa olhando a tela perceberia (2 m, vídeo com compressão leve)?"},
}

// MontarOptico gera os ensaios ópticos pedidos.
func MontarOptico(n int, pedidos map[string]bool) []EnsaioOptico {
	var lista []EnsaioOptico
	quer := func(id string) bool { return len(pedidos) == 0 || pedidos[id] }
	add := func(exp string, m optico.Modo, linha string, num float64, par string, ajustar func(*optico.Cena)) {
		for i := 0; i < n; i++ {
			c := optico.CenaPadrao()
			// A semente não leva o controle: com e sem controle, mesma cena e mesmo ruído.
			c.Semente = semente("optico", m.ID, par, i)
			r := rand.New(rand.NewPCG(c.Semente, 5))
			c.PPM = -80 + 160*r.Float64()
			if ajustar != nil {
				ajustar(&c)
			}
			lista = append(lista, EnsaioOptico{exp, m, linha, num, c})
		}
	}
	for _, id := range optico.OrdemModos {
		m := optico.Modos[id]
		if quer("opt_linha_de_base") {
			for _, d := range []float64{1, 2, 4, 8, 16, 32} {
				add("opt_linha_de_base", m, fmt.Sprintf("%s m", num(d, 0)), d, fmt.Sprint("d", d), func(c *optico.Cena) { c.Distancia = d })
			}
		}
		if quer("opt_angulo") {
			for _, a := range []float64{0, 30, 45, 60} {
				for _, f := range []bool{false, true} {
					rot := fmt.Sprintf("%s°, sem filtro", num(a, 0))
					if f {
						rot = fmt.Sprintf("%s°, filtro de privacidade", num(a, 0))
					}
					add("opt_angulo", m, rot, a, fmt.Sprint("a", a), func(c *optico.Cena) {
						c.Distancia, c.Angulo, c.FiltroPrivacidade = 2, a, f
					})
				}
			}
		}
		if quer("opt_vigilancia") {
			for _, d := range []float64{3, 6, 10} {
				for _, f := range []bool{false, true} {
					rot := fmt.Sprintf("%s m, sem filtro", num(d, 0))
					if f {
						rot = fmt.Sprintf("%s m, filtro de privacidade", num(d, 0))
					}
					add("opt_vigilancia", m, rot, d, fmt.Sprint("v", d), func(c *optico.Cena) {
						c.Camera, c.Distancia, c.Angulo, c.FiltroPrivacidade = optico.Vigilancia, d, 30, f
					})
				}
			}
		}
		if quer("opt_conteudo") {
			for _, ct := range optico.Conteudos {
				add("opt_conteudo", m, ct.Nome, 0, "conteudo", func(c *optico.Cena) { c.Conteudo = ct.ID })
			}
		}
		if quer("opt_compressao") {
			for _, z := range []struct {
				nome string
				v    float64
			}{{"sem perda", 0}, {"leve (1 nível)", 1}, {"média (2 níveis)", 2}, {"forte (4 níveis)", 4}} {
				add("opt_compressao", m, z.nome, z.v, "compressao", func(c *optico.Cena) { c.Compressao = z.v })
			}
		}
		if quer("opt_luz") {
			for _, l := range []struct {
				nome string
				v    float64
			}{{"50 lux (sala escura)", 50}, {"300 lux (escritório)", 300}, {"1000 lux (escritório claro)", 1000}, {"5000 lux (sol perto da janela)", 5000}} {
				add("opt_luz", m, l.nome, l.v, "luz", func(c *optico.Cena) { c.Lux, c.Distancia = l.v, 2 })
			}
		}
		if quer("opt_contraste") && id != "grade" {
			for _, dl := range []float64{0.001, 0.0025, 0.005, 0.01, 0.02, 0.04} {
				mm := m
				mm.Delta = dl
				add("opt_contraste", mm, fmt.Sprintf("δ = %s%%", num(100*dl, 2)), dl, "contraste", func(c *optico.Cena) { c.Distancia, c.Compressao = 2, 1 })
			}
		}
	}
	return lista
}

// ExecutarOptico roda um ensaio.
func ExecutarOptico(e EnsaioOptico) MedidaOptica {
	r := rand.New(rand.NewPCG(e.Cena.Semente, 8))
	carga := make([]byte, CargaOptica)
	for i := range carga {
		carga[i] = byte(r.IntN(256))
	}
	m := MedidaOptica{EnsaioOptico: e, ErroByte: 1}
	tx, err := optico.NovaTransmissao(e.Modo, carga)
	if err != nil {
		m.Etapa = "erro"
		return m
	}
	m.Duracao = tx.Duracao()
	res := optico.Receber(e.Modo, optico.Filmar(tx, e.Cena), e.Cena.Camera.Exposicao)
	m.Etapa = res.Etapa
	if ar, _ := enlace.BytesNoAr(carga, 0); len(res.Brutos) > 0 {
		vistos, erros := 0, 0
		for i := 0; i < min(len(ar), len(res.Brutos)); i++ {
			if res.Lidos[i] {
				vistos++
				if res.Brutos[i] != ar[i] {
					erros++
				}
			}
		}
		if vistos > 0 {
			m.ErroByte = float64(erros) / float64(vistos)
		}
	}
	m.Sucesso = res.Etapa == "ok" && bytes.Equal(res.Carga, carga)
	if m.Sucesso {
		m.Goodput = CargaOptica / m.Duracao
	}
	return m
}

// RodarOptico executa em paralelo, mantendo a ordem.
func RodarOptico(lista []EnsaioOptico, progresso func(int, int)) []MedidaOptica {
	saida := make([]MedidaOptica, len(lista))
	paralelo(len(lista), progresso, func(i int) { saida[i] = ExecutarOptico(lista[i]) })
	return saida
}

func paralelo(n int, progresso func(int, int), f func(i int)) {
	var prox, feitos atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < runtime.NumCPU(); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(prox.Add(1) - 1)
				if i >= n {
					return
				}
				f(i)
				if fe := int(feitos.Add(1)); progresso != nil {
					progresso(fe, n)
				}
			}
		}()
	}
	wg.Wait()
}

// DeteccaoTela é a pontuação do detector de saída de vídeo para uma fonte.
type DeteccaoTela struct {
	Fonte     string
	Malicioso bool
	defesa.PontuacaoTela
}

// RodarDeteccaoTela mede o detector com n amostras de cada modo (sobre a tela com digitação)
// e de cada conteúdo legítimo, 10 s de saída de vídeo cada (ou a transmissão inteira, se menor).
func RodarDeteccaoTela(n int, progresso func(int, int)) []DeteccaoTela {
	type tarefa struct {
		fonte     string
		malicioso bool
		i         int
	}
	var ts []tarefa
	for _, id := range optico.OrdemModos {
		for i := 0; i < n; i++ {
			ts = append(ts, tarefa{id, true, i})
		}
	}
	for _, c := range optico.Conteudos {
		for i := 0; i < n; i++ {
			ts = append(ts, tarefa{c.ID, false, i})
		}
	}
	saida := make([]DeteccaoTela, len(ts))
	paralelo(len(ts), progresso, func(k int) {
		t := ts[k]
		sem := semente("deteccao-tela", t.fonte, t.i)
		var tx optico.Transmissao
		conteudo := t.fonte
		if t.malicioso {
			r := rand.New(rand.NewPCG(sem, 4))
			carga := make([]byte, CargaOptica)
			for i := range carga {
				carga[i] = byte(r.IntN(256))
			}
			tx, _ = optico.NovaTransmissao(optico.Modos[t.fonte], carga)
			conteudo = "digitacao"
		}
		ren := optico.NovoRenderizador(tx, conteudo, sem, 0.5)
		dur := 10.0
		if tx != nil {
			dur = min(dur, tx.Duracao()+1)
		}
		qs := make([][]float32, int(dur*optico.Atualizacao))
		for i := range qs {
			qs[i] = append([]float32(nil), ren.Quadro(i)...)
		}
		saida[k] = DeteccaoTela{t.fonte, t.malicioso, defesa.AnalisarTela(qs)}
	})
	return saida
}
