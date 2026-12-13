package painel

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"sync"

	"fresta/internal/bancada"
	"fresta/internal/optico"
	"fresta/internal/sala"
)

// Condicao física de uma rodada, informada no painel.
type Condicao struct {
	Distancia float64 `json:"distancia"` // metros
	Nota      string  `json:"nota"`

	// Som.
	Ambiente string  `json:"ambiente,omitempty"`
	NivelDB  float64 `json:"nivelDB,omitempty"` // nível medido a 1 m, dB SPL
	Alto     string  `json:"alto,omitempty"`

	// Tela.
	Angulo     float64 `json:"angulo,omitempty"`
	Lux        float64 `json:"lux,omitempty"`
	Filtro     bool    `json:"filtro,omitempty"`
	Compressao float64 `json:"compressao,omitempty"`
	Polegadas  float64 `json:"polegadas,omitempty"`  // diagonal do monitor
	FracaoTela float64 `json:"fracaoTela,omitempty"` // largura da área de transmissão / largura da tela
}

// Previsao da simulação para a mesma condição.
type Previsao struct {
	N           int     `json:"n"`
	TaxaSucesso float64 `json:"taxaSucesso"`
	Erro        float64 `json:"erro"` // média do erro antes da correção
}

// RepeticoesPrevisao por condição.
const RepeticoesPrevisao = 10

type previsor struct {
	mu    sync.Mutex
	cache map[string]*entradaPrevisao
}

type entradaPrevisao struct {
	pronto chan struct{}
	p      Previsao
}

func chave(canal, modo string, c Condicao) string {
	c.Nota = ""
	return fmt.Sprintf("%s|%s|%+v", canal, modo, c)
}

// prever devolve a previsão, calculando uma vez por condição (chamadas simultâneas esperam).
func (pv *previsor) prever(canal, modo string, c Condicao) Previsao {
	k := chave(canal, modo, c)
	pv.mu.Lock()
	e, ok := pv.cache[k]
	if !ok {
		e = &entradaPrevisao{pronto: make(chan struct{})}
		pv.cache[k] = e
	}
	pv.mu.Unlock()
	if !ok {
		if canal == "som" {
			e.p = preverSom(modo, c)
		} else {
			e.p = preverTela(modo, c)
		}
		close(e.pronto)
	}
	<-e.pronto
	return e.p
}

func sementeDe(partes ...any) uint64 {
	h := fnv.New64a()
	fmt.Fprint(h, partes...)
	return h.Sum64()
}

func ambiente(nome string) sala.Ambiente {
	for _, a := range sala.Ambientes {
		if a.Nome == nome {
			return a
		}
	}
	return sala.Escritorio
}

func paralelo(n int, f func(i int)) {
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); f(i) }()
	}
	wg.Wait()
}

func preverSom(modo string, c Condicao) Previsao {
	ms := make([]bancada.Medida, RepeticoesPrevisao)
	paralelo(len(ms), func(i int) {
		cen := sala.Padrao()
		cen.Ambiente = ambiente(c.Ambiente)
		cen.Distancia = c.Distancia
		if c.NivelDB > 0 {
			cen.NivelDB = c.NivelDB
		}
		if c.Alto == "monitor" {
			cen.Alto = sala.AltoMonitor
		}
		cen.Semente = sementeDe("painel", modo, i)
		cen.PPM = -80 + 160*rand.New(rand.NewPCG(cen.Semente, 3)).Float64()
		ms[i] = bancada.Executar(bancada.Ensaio{Modo: modo, Ambiente: cen.Ambiente.Nome, Distancia: c.Distancia, Cenario: cen})
	})
	p := Previsao{N: len(ms)}
	for _, m := range ms {
		if m.Sucesso {
			p.TaxaSucesso++
		}
		p.Erro += m.SER
	}
	p.TaxaSucesso /= float64(p.N)
	p.Erro /= float64(p.N)
	return p
}

// DistanciaEquivalente converte a distância real para a da simulação, que supõe a área de
// transmissão do tamanho de um monitor de 24 polegadas: o que importa é o tamanho aparente.
func DistanciaEquivalente(c Condicao) float64 {
	pol := c.Polegadas
	if pol <= 0 {
		pol = 24
	}
	fr := c.FracaoTela
	if fr <= 0 || fr > 1 {
		fr = 1
	}
	largura := pol * 0.0254 * 16 / math.Sqrt(16*16+9*9) * fr
	return c.Distancia * optico.LarguraTelaM / largura
}

func preverTela(modo string, c Condicao) Previsao {
	ms := make([]bancada.MedidaOptica, RepeticoesPrevisao)
	paralelo(len(ms), func(i int) {
		cena := optico.CenaPadrao()
		cena.Distancia = DistanciaEquivalente(c)
		cena.Angulo = c.Angulo
		if c.Lux > 0 {
			cena.Lux = c.Lux
		}
		cena.FiltroPrivacidade = c.Filtro
		cena.Compressao = c.Compressao
		cena.Semente = sementeDe("painel", modo, i)
		cena.PPM = -80 + 160*rand.New(rand.NewPCG(cena.Semente, 5)).Float64()
		ms[i] = bancada.ExecutarOptico(bancada.EnsaioOptico{Modo: optico.Modos[modo], Cena: cena})
	})
	p := Previsao{N: len(ms)}
	for _, m := range ms {
		if m.Sucesso {
			p.TaxaSucesso++
		}
		p.Erro += m.ErroByte
	}
	p.TaxaSucesso /= float64(p.N)
	p.Erro /= float64(p.N)
	return p
}
