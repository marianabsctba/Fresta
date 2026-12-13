// Package bancada roda os experimentos em par (sem e com cada controle, com as mesmas sementes)
// e agrega os resultados para o relatório.
package bancada

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"runtime"
	"sync"
	"sync/atomic"

	"fresta/internal/acustico"
	"fresta/internal/defesa"
	"fresta/internal/enlace"
	"fresta/internal/sala"
)

// Distâncias medidas (metros). A linha de base vai mais longe para achar o fim do alcance.
var (
	Distancias     = []float64{0.25, 0.5, 1, 1.5, 2, 3}
	DistanciasBase = []float64{0.25, 0.5, 1, 1.5, 2, 3, 4, 6}
)

// LimiarAlcance: o alcance é a maior distância com pelo menos esta taxa de sucesso.
const LimiarAlcance = 0.8

// TamanhoCarga de cada ensaio, em bytes.
const TamanhoCarga = 256

// Ensaio é uma transmissão simulada.
type Ensaio struct {
	Exp       string
	Modo      string
	Ambiente  string
	Distancia float64
	Controle  string
	Cenario   sala.Cenario
}

// Medida é o resultado de um ensaio.
type Medida struct {
	Ensaio
	Sucesso bool
	Etapa   string
	SER     float64 // taxa de erro de símbolo antes da correção, só nos símbolos lidos
	Goodput float64 // bytes de carga por segundo de transmissão (0 se falhou)
}

// Experimento descrito no relatório.
type Experimento struct {
	ID, Titulo, Pergunta string
}

var Experimentos = []Experimento{
	{"linha_de_base", "Linha de base", "Até onde cada modo chega, em cada ambiente, sem nenhum controle?"},
	{"filtro_saida", "Filtro passa-baixa na saída de áudio", "Cortar tudo acima de 16 kHz no driver ou na política de áudio fecha o canal?"},
	{"interferencia", "Interferência ultrassônica (jamming)", "Quanto ruído entre 17,5 e 20,5 kHz é preciso para derrubar o canal?"},
	{"mascaramento", "Mascaramento sonoro do ambiente", "Um sistema de som de mascaramento, comum em escritórios, atrapalha o canal?"},
	{"limite_volume", "Limite de volume", "Travar o volume máximo do computador reduz o alcance o suficiente?"},
}

func semente(partes ...any) uint64 {
	h := fnv.New64a()
	fmt.Fprint(h, partes...)
	return h.Sum64()
}

// Montar gera a lista de ensaios dos experimentos pedidos, n repetições por condição.
// As repetições sem e com controle usam as mesmas sementes (desenho pareado).
func Montar(n int, pedidos map[string]bool) []Ensaio {
	var lista []Ensaio
	add := func(exp, modo string, amb sala.Ambiente, d float64, controle string, aplicar func(*sala.Cenario)) {
		for i := 0; i < n; i++ {
			c := sala.Padrao()
			c.Ambiente = amb
			c.Distancia = d
			// Sem o experimento e o controle na semente: com e sem controle, a mesma sala e o mesmo ruído.
			c.Semente = semente(modo, amb.Nome, d, i)
			r := rand.New(rand.NewPCG(c.Semente, 3))
			c.PPM = -80 + 160*r.Float64()
			if aplicar != nil {
				aplicar(&c)
			}
			lista = append(lista, Ensaio{exp, modo, amb.Nome, d, controle, c})
		}
	}
	quer := func(id string) bool { return len(pedidos) == 0 || pedidos[id] }
	for _, modo := range acustico.OrdemModos {
		controles := quer("filtro_saida") || quer("interferencia") || quer("mascaramento") || quer("limite_volume")
		for _, amb := range sala.Ambientes {
			// A linha de base do escritório é a referência pareada de todos os controles.
			if quer("linha_de_base") || (controles && amb.Nome == sala.Escritorio.Nome) {
				for _, d := range DistanciasBase {
					add("linha_de_base", modo, amb, d, "nenhum", nil)
				}
			}
		}
		for _, d := range Distancias {
			if quer("filtro_saida") {
				add("filtro_saida", modo, sala.Escritorio, d, "passa-baixa 16 kHz", func(c *sala.Cenario) { c.FiltroTxHz = 16000 })
			}
			if quer("interferencia") {
				for _, db := range []float64{40, 50, 60, 70} {
					add("interferencia", modo, sala.Escritorio, d, fmt.Sprintf("%g dB SPL", db), func(c *sala.Cenario) { c.JammingDB = db })
				}
			}
			if quer("mascaramento") {
				for _, db := range []float64{45, 55, 65} {
					add("mascaramento", modo, sala.Escritorio, d, fmt.Sprintf("%g dB SPL", db), func(c *sala.Cenario) { c.MascaramentoDB = db })
				}
			}
			if quer("limite_volume") {
				for _, db := range []float64{10, 20, 30} {
					add("limite_volume", modo, sala.Escritorio, d, fmt.Sprintf("-%g dB", db), func(c *sala.Cenario) { c.AtenuacaoTxDB = db })
				}
			}
		}
	}
	return lista
}

// Executar roda um ensaio.
func Executar(e Ensaio) Medida {
	r := rand.New(rand.NewPCG(e.Cenario.Semente, 7))
	carga := make([]byte, TamanhoCarga)
	for i := range carga {
		carga[i] = byte(r.IntN(256))
	}
	m := Medida{Ensaio: e, SER: 1}
	onda, err := acustico.GerarOnda(e.Modo, carga, e.Cenario.TaxaTx)
	if err != nil {
		m.Etapa = "erro"
		return m
	}
	res := acustico.Receber(sala.Propagar(onda, e.Cenario), e.Cenario.TaxaRx, nil)
	m.Etapa = res.Etapa
	modo := acustico.Modos[e.Modo]
	if res.Modo == e.Modo && len(res.Nibbles) > 0 {
		ar, _ := enlace.BytesNoAr(carga, 0)
		env := acustico.Nibbles(ar, modo.Grupos)
		erros, lidos := 0, min(len(env), len(res.Nibbles))
		for i := 0; i < lidos; i++ {
			if env[i] != res.Nibbles[i] {
				erros++
			}
		}
		if lidos > 0 {
			m.SER = float64(erros) / float64(lidos)
		}
	}
	m.Sucesso = res.Etapa == "ok" && bytes.Equal(res.Carga, carga)
	if m.Sucesso {
		m.Goodput = TamanhoCarga / modo.Duracao(TamanhoCarga)
	}
	return m
}

// Rodar executa os ensaios em paralelo, mantendo a ordem.
func Rodar(lista []Ensaio, progresso func(feitos, total int)) []Medida {
	saida := make([]Medida, len(lista))
	var prox, feitos atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < runtime.NumCPU(); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(prox.Add(1) - 1)
				if i >= len(lista) {
					return
				}
				saida[i] = Executar(lista[i])
				f := int(feitos.Add(1))
				if progresso != nil {
					progresso(f, len(lista))
				}
			}
		}()
	}
	wg.Wait()
	return saida
}

// Deteccao é a pontuação do detector para uma fonte sonora.
type Deteccao struct {
	Fonte     string // modo do canal ou id do som legítimo
	Malicioso bool
	defesa.Pontuacao
}

// RodarDeteccao toca n amostras de cada fonte (canal e sons legítimos) e mede o detector com
// um microfone de medição a 1 m do computador, no escritório.
func RodarDeteccao(n int, progresso func(feitos, total int)) []Deteccao {
	type tarefa struct {
		fonte     string
		malicioso bool
		i         int
	}
	var tarefas []tarefa
	for _, m := range acustico.OrdemModos {
		for i := 0; i < n; i++ {
			tarefas = append(tarefas, tarefa{m, true, i})
		}
	}
	for _, b := range defesa.Benignos {
		for i := 0; i < n; i++ {
			tarefas = append(tarefas, tarefa{b.ID, false, i})
		}
	}
	gerar := map[string]func(float64, float64, *rand.Rand) []float32{}
	for _, b := range defesa.Benignos {
		gerar[b.ID] = b.Gerar
	}
	saida := make([]Deteccao, len(tarefas))
	var prox, feitos atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < runtime.NumCPU(); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				k := int(prox.Add(1) - 1)
				if k >= len(tarefas) {
					return
				}
				t := tarefas[k]
				c := sala.Padrao()
				c.Mic = sala.MicMedicao
				c.Semente = semente("deteccao", t.fonte, t.i)
				r := rand.New(rand.NewPCG(c.Semente, 9))
				var onda []float32
				if t.malicioso {
					carga := make([]byte, TamanhoCarga)
					for i := range carga {
						carga[i] = byte(r.IntN(256))
					}
					onda, _ = acustico.GerarOnda(t.fonte, carga, c.TaxaTx)
				} else {
					onda = gerar[t.fonte](c.TaxaTx, 8, r)
				}
				p := defesa.Analisar(sala.Propagar(onda, c), c.TaxaRx)
				saida[k] = Deteccao{t.fonte, t.malicioso, p}
				f := int(feitos.Add(1))
				if progresso != nil {
					progresso(f, len(tarefas))
				}
			}
		}()
	}
	wg.Wait()
	return saida
}
